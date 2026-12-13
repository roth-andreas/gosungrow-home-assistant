package cmd

import (
	"context"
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
