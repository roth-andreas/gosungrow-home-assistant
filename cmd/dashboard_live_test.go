package cmd

import (
	"bytes"
	"context"
	"errors"
	"log"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"

	cloud "github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud"
)

func TestLiveSessions(t *testing.T) {
	start := time.Now()
	s := liveSession{blocked: map[string]bool{}}
	s.demand(liveSignal{"first", start})
	guard := s.activation
	s.demand(liveSignal{"second", start.Add(30 * time.Second)})
	if guard == nil || s.activation != guard {
		t.Fatal("viewers must share activation")
	}
	s.expire(start.Add(90 * time.Second))
	if len(s.viewers) != 1 || !s.limit.Equal(start.Add(30*time.Minute)) {
		t.Fatal("shared session")
	}
	called := false
	s.cancel = func() { called = true }
	s.expire(start.Add(120 * time.Second))
	if len(s.viewers) != 0 || !called {
		t.Fatal("setup not canceled")
	}
	for i := 0; i < 60; i++ {
		now := start.Add(time.Duration(i) * 30 * time.Second)
		s.demand(liveSignal{"wall", now})
		s.expire(now)
	}
	if s.activation == guard {
		t.Fatal("new demand must have a fresh activation guard")
	}
	s.expire(start.Add(30 * time.Minute))
	if !s.pause.Equal(start.Add(35 * time.Minute)) {
		t.Fatal("pause")
	}
	s.demand(liveSignal{"other", s.pause.Add(-time.Second)})
	s.demand(liveSignal{"wall", s.pause})
	if len(s.viewers) > 0 {
		t.Fatal("automatic restart")
	}
	s.demand(liveSignal{"new", s.pause})
	if len(s.viewers) != 1 {
		t.Fatal("explicit restart")
	}
	for _, seconds := range []int{15, 30, 60, 120, 300, 300} {
		s.backoff(start)
		if s.retry.Sub(start) != time.Duration(seconds)*time.Second {
			t.Fatal(seconds)
		}
	}
}
func TestLiveDiagram(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		pv, in, out, ch, dis, home float64
		routes                     map[string]float64
	}{
		{"export", 98, 0, 33, 0, 0, .065, map[string]float64{"pv_to_grid_power": .033, "pv_to_load_power": .065}},
		{"charging", 300, 0, 0, 130, 0, .17, map[string]float64{"pv_to_battery_power": .13, "pv_to_load_power": .17}},
		{"night", 0, 50, 0, 0, 110, .16, map[string]float64{"battery_to_load_power": .11, "grid_to_load_power": .05}},
		{"grid charging", 70, 3130, 0, 1010, 0, 2.19, map[string]float64{"grid_to_load_power": 2.19, "grid_to_battery_power": .94, "pv_to_battery_power": .07}},
		{"inverter demand", 0, 667, 0, 0, 0, .667, map[string]float64{"grid_to_load_power": .667, "pv_to_load_power": 0}},
		{"battery export", 0, 0, 5, 0, 1270, 1.265, map[string]float64{"pv_to_grid_power": 0, "battery_to_grid_power": .005, "battery_to_load_power": 1.265}},
		{"solar and battery export", 3000, 0, 6000, 0, 5000, 2, map[string]float64{"pv_to_grid_power": 3, "battery_to_grid_power": 3, "battery_to_load_power": 2, "pv_to_load_power": 0}},
		{"solar and battery", 200, 0, 0, 0, 110, .31, map[string]float64{"pv_to_load_power": .2, "battery_to_load_power": .11, "pv_to_grid_power": 0}},
		{"battery exports", 100, 0, 400, 0, 800, .5, map[string]float64{"pv_to_load_power": 0, "battery_to_load_power": .5}},
		{"solar charging with import", 300, 50, 0, 200, 0, .15, map[string]float64{"pv_to_load_power": .1, "pv_to_battery_power": .2, "grid_to_load_power": .05}},
		{"measurement tolerance", 0, 960, 0, 1000, 0, 0, map[string]float64{"grid_to_battery_power": .96, "grid_to_load_power": 0}},
		{"zero", 0, 0, 0, 0, 0, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := map[int]float64{13003: tc.pv, 13011: -74, 13149: tc.in, 13121: tc.out, 13126: tc.ch, 13150: tc.dis, 13141: 80}
			m := liveDiagram(p)
			if m == nil || m["load_power"] != tc.home || m["grid_power"] != (tc.in-tc.out)/1000 || m["battery_power"] != (tc.dis-tc.ch)/1000 {
				t.Fatal(m)
			}
			for k, want := range tc.routes {
				if got, ok := m[k]; !ok || got != want {
					t.Fatal(m)
				}
			}
			if tc.routes == nil {
				for k, v := range m {
					if strings.Contains(k, "_to_") && v != 0 {
						t.Fatal(m)
					}
				}
			}
		})
	}
	for _, p := range []map[int]float64{{13149: 1000, 13126: 1200}, {13121: 60}, {13149: 1, 13121: 1}, {13126: 1, 13150: 1}, {13003: -1}} {
		if liveDiagram(p) != nil {
			t.Fatal(p)
		}
	}
	random := rand.New(rand.NewSource(1))
	for i := 0; i < 2000; i++ {
		grid, battery := random.Intn(8001)-4000, random.Intn(6001)-3000
		p := map[int]float64{13003: float64(random.Intn(9001)), 13149: math.Max(0, float64(grid)), 13121: math.Max(0, float64(-grid)), 13150: math.Max(0, float64(battery)), 13126: math.Max(0, float64(-battery))}
		balance := (p[13003] + float64(grid+battery)) / 1000
		m := liveDiagram(p)
		if m == nil {
			if balance >= 0 {
				t.Fatal(p)
			}
			continue
		}
		into := m["pv_to_load_power"] + m["battery_to_load_power"] + m["grid_to_load_power"]
		if math.Abs(m["load_power"]-math.Max(0, balance)) > 1e-9 || math.Abs(into-m["load_power"]) > 1e-9 {
			t.Fatal(p, m)
		}
		for metric, value := range m {
			if strings.Contains(metric, "_to_") && value < 0 {
				t.Fatal(p, m)
			}
		}
	}
}
func TestDashboardLiveActivation(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		for _, managed := range []bool{false, true} {
			for _, ready := range []bool{false, true} {
				c := CmdMqtt{LiveDataEnabled: enabled, DashboardEnabled: managed, runContext: context.Background()}
				if ready {
					c.dashboardRuntime = &dashboardCoordinator{}
				}
				runtime, stop := c.startLive()
				stop()
				if (runtime != nil) != (enabled && managed && ready) {
					t.Fatalf("enabled=%t managed=%t ready=%t", enabled, managed, ready)
				}
				if runtime != nil && runtime.snapshot().client.Available() {
					t.Fatal("unexpected startup session")
				}
			}
		}
	}
}

func TestManagedLiveConfiguration(t *testing.T) {
	card := map[string]any{"type": dashboardEnergyFlowCardType}
	native := map[string]any{"type": "entities"}
	for _, enabled := range []bool{false, true} {
		configureLiveCards(map[string]any{"views": []any{map[string]any{"cards": []any{card, native}}}}, enabled)
		if card["live_data"].(map[string]any)["enabled"] != enabled || native["live_data"] != nil {
			t.Fatal("feature scope")
		}
	}
}

func TestLiveReplacementPreservesDemand(t *testing.T) {
	now := time.Now()
	old := cloud.NewSunGro(cloud.DefaultHost, t.TempDir()).LiveClient(nil)
	next := cloud.NewSunGro("https://gateway.isolarcloud.in", t.TempDir()).LiveClient(nil)
	for _, active := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		s := liveSession{client: old, cancel: cancel, pending: make(chan liveResult), blocked: map[string]bool{}, data: map[string]any{"old": true}, current: liveResult{lease: cloud.LiveLease{Topic: "old"}}}
		if active {
			s.demand(liveSignal{"viewer", now})
		}
		guard := s.activation
		limit := s.limit
		s.bind(liveRegistry{client: next}, s.binding)
		if guard != s.activation || ctx.Err() == nil || s.pending != nil || s.data != nil || s.current.lease.Topic != "" || s.limit != limit || !s.client.SameSession(next) {
			t.Fatal("obsolete session retained or limit changed")
		}
		if (len(s.viewers) > 0) != active {
			t.Fatal("demand changed")
		}
		s.expire(now.Add(90 * time.Second))
		if len(s.viewers) > 0 {
			t.Fatal("viewer deadline extended")
		}
		cancel()
	}
}
func TestLiveSafeFallbackLog(t *testing.T) {
	var buf bytes.Buffer
	prior := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prior)
	s := liveSession{client: cloud.NewSunGro(cloud.DefaultHost, t.TempDir()).LiveClient(nil), owner: &dashboardLive{}, status: "standard"}
	now := time.Now()
	for i := 0; i < 100; i++ {
		s.note("session", "unavailable")
	}
	s.fail(now, errors.New("private-address-and-token"))
	out := buf.String()
	if strings.Contains(out, "private") || strings.Count(out, "stage=session reason=unavailable") != 1 || !strings.Contains(out, "gateway=augateway.isolarcloud.com stage=setup reason=failed") {
		t.Fatal("unexpected diagnostics")
	}
	if s.unsupported || s.owner.invalid || s.retry.Sub(now) != 15*time.Second {
		t.Fatal("transient failure suppressed the device or invalidated REST")
	}
}

func TestLiveProofDecisions(t *testing.T) {
	var buf bytes.Buffer
	prior := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prior)
	s := liveSession{binding: liveBinding{device: cloud.LiveDevice{Key: "private"}, proof: cloud.LiveInventoryProof{PV: true, Grid: true, SOC: true, Reason: "inventory_verified"}}}
	now := time.Now()
	points := map[int]float64{13003: 123456, 13141: 80, 13121: 1, 13149: 0, 13150: 0, 13126: 0}
	send := func() {
		now = now.Add(time.Second)
		s.accept(cloud.LiveSnapshot{Measured: now, Received: now, Points: points}, now)
	}
	send()
	send()
	if s.data != nil || strings.Count(buf.String(), "metric=") != 5 || !strings.Contains(buf.String(), "missing_query_points") {
		t.Fatal(buf.String())
	}
	s.binding.proof.Battery = true
	send()
	if s.status != "live" || s.data["schema"] != 2 || s.data["metrics"].(map[string]float64)["load_power"] != 123.455 {
		t.Fatal(s.data)
	}
	for id, v := range points {
		delete(points, id)
		send()
		if s.data != nil || s.status != "standard" {
			t.Fatal(id)
		}
		points[id] = v
		send()
		if s.data == nil {
			t.Fatal(id)
		}
	}
	b := s.binding
	b.proof = cloud.LiveInventoryProof{Reason: "sync_failed"}
	s.bind(liveRegistry{}, b)
	send()
	if s.data != nil || !strings.Contains(buf.String(), "sync_failed") {
		t.Fatal(buf.String())
	}
	b.proof = cloud.LiveInventoryProof{}
	b.plant = true
	b.dc = true
	s.bind(liveRegistry{}, b)
	send()
	if s.data == nil || !strings.Contains(buf.String(), "topology_verified") || strings.Contains(buf.String(), "private") || strings.Contains(buf.String(), "123.456") {
		t.Fatal(buf.String())
	}
}
func TestLiveRecoverableSyncDropsProof(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	f.dnsDown = true
	f.command.liveProof = map[string]cloud.LiveInventoryProof{"test": {PV: true}}
	if err := f.command.Cron(); err != nil || f.command.liveProof != nil {
		t.Fatalf("recoverable sync retained evidence: %v", err)
	}
}

func TestLiveStartupHandoff(t *testing.T) {
	now := time.Now()
	points := map[int]float64{13003: 0, 13149: 212, 13121: 0, 13150: 0, 13126: 0, 13141: 0}
	if !completeStartup(points) || completeStartup(map[int]float64{13003: 1}) {
		t.Fatal("completeness")
	}
	snap := cloud.LiveSnapshot{Measured: now.Add(-4 * time.Second), Received: now, Points: points}
	enqueue := func(s *liveSession, v cloud.LiveSnapshot) context.Context {
		ch := make(chan startupResult, 1)
		ch <- startupResult{v, now.Add(time.Minute), "received"}
		ctx, cancel := context.WithCancel(context.Background())
		s.startup, s.cancelStartup = ch, cancel
		return ctx
	}
	s := liveSession{binding: liveBinding{plant: true, dc: true}}
	ctx := enqueue(&s, snap)
	s.consumeStartup(now)
	if ctx.Err() == nil || s.status != "live" || s.data["metrics"].(map[string]float64)["load_power"] != .212 {
		t.Fatal("startup", s.data)
	}
	for _, sent := range []time.Time{now, now.Add(30 * time.Second)} {
		if msg := s.message(sent); msg["sent_at"] != sent || msg["measured_at"] != snap.Measured || msg["received_at"] != snap.Received {
			t.Fatal("transmission time", msg)
		}
	}
	if _, stored := s.data["sent_at"]; stored {
		t.Fatal("transmission changed the measurement")
	}
	watch := s.watch
	s.accept(snap, now.Add(time.Second))
	if !watch.Equal(s.watch) {
		t.Fatal("duplicate reset freshness")
	}
	newer := snap
	newer.Measured = now
	s.accept(newer, now)
	enqueue(&s, snap)
	s.consumeStartup(now)
	if !s.measured.Equal(now) {
		t.Fatal("late HTTP replaced MQTT")
	}
	s = liveSession{binding: liveBinding{plant: true, dc: true}}
	enqueue(&s, snap)
	s.consumeStartup(now.Add(12 * time.Second))
	if s.data != nil || !s.measured.IsZero() {
		t.Fatal("expired HTTP")
	}
	ctx = enqueue(&s, snap)
	s.stop("standard")
	s.consumeStartup(now)
	if ctx.Err() == nil || s.data != nil {
		t.Fatal("cancelled startup")
	}
}
