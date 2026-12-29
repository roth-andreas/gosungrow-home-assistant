package cmd

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"
	"time"

	cloud "github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud"
)

func TestLiveSessions(t *testing.T) {
	start := time.Now()
	s := liveSession{blocked: map[string]bool{}}
	s.demand(liveSignal{"first", start})
	s.demand(liveSignal{"second", start.Add(30 * time.Second)})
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
func TestLiveTemporaryMetrics(t *testing.T) {
	now := time.Now()
	s := liveSession{binding: liveBinding{scope: liveScope{grid: true, battery: true, soc: true}}}
	snap := cloud.LiveSnapshot{Measured: now, Received: now, Points: map[int]float64{13003: 1000, 13149: 100, 13121: 600, 13126: 500, 13150: 0, 13141: 2.2, 13119: 33}}
	s.accept(snap, now)
	m := s.data["metrics"].(map[string]float64)
	if len(m) != 3 || m["grid_power"] != -.5 || m["battery_power"] != -.5 || m["battery_soc"] != 2.2 {
		t.Fatal(m)
	}
	snap.Points = map[int]float64{13003: 1000, 13149: 90}
	s.binding.dc = true
	s.accept(snap, now.Add(time.Second))
	if len(s.data["metrics"].(map[string]float64)) != 3 || s.watch.Sub(now) != 45*time.Second {
		t.Fatal("replay")
	}
	snap.Measured = now.Add(time.Second)
	snap.Received = snap.Measured
	s.accept(snap, snap.Measured)
	m = s.data["metrics"].(map[string]float64)
	if len(m) != 1 || m["pv_power"] != 1 {
		t.Fatal(m)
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
		limit := s.limit
		s.bind(liveRegistry{client: next}, s.binding)
		if ctx.Err() == nil || s.pending != nil || s.data != nil || s.current.lease.Topic != "" || s.limit != limit || !s.client.SameSession(next) {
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
	s := liveSession{binding: liveBinding{device: cloud.LiveDevice{Key: "private"}, proof: cloud.LiveInventoryProof{PV: true, Grid: true, Reason: "inventory_verified"}}}
	now := time.Now()
	points := map[int]float64{13003: 123456, 13141: 80, 13121: 1}
	for i := 0; i < 3; i++ {
		now = now.Add(time.Second)
		s.accept(cloud.LiveSnapshot{Measured: now, Points: points}, now)
		if len(s.data["metrics"].(map[string]float64)) != 1 || s.status != "partial" {
			t.Fatal(s.data)
		}
	}
	points[13149] = 0
	now = now.Add(time.Second)
	s.accept(cloud.LiveSnapshot{Measured: now, Points: points}, now)
	if s.data["metrics"].(map[string]float64)["grid_power"] != -0.001 || strings.Count(buf.String(), "metric=") != 5 || strings.Contains(buf.String(), "private") || strings.Contains(buf.String(), "123.456") || !strings.Contains(buf.String(), "missing_query_points") {
		t.Fatal(buf.String())
	}
	b := s.binding
	b.proof = cloud.LiveInventoryProof{Reason: "sync_failed"}
	s.bind(liveRegistry{}, b)
	if s.data != nil {
		t.Fatal("obsolete evidence")
	}
	now = now.Add(time.Second)
	s.accept(cloud.LiveSnapshot{Measured: now, Points: points}, now)
	if s.data != nil || !strings.Contains(buf.String(), "sync_failed") {
		t.Fatal(buf.String())
	}
	b.proof = cloud.LiveInventoryProof{}
	b.plant = true
	s.bind(liveRegistry{}, b)
	s.accept(cloud.LiveSnapshot{Measured: now, Points: points}, now)
	if s.data == nil || !strings.Contains(buf.String(), "topology_verified") {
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
