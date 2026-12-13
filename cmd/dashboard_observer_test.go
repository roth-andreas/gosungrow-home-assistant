package cmd

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestDashboardObserverUsesSeparateSnapshotConnectionAndCancelsIdleRead(t *testing.T) {
	target := haDashboardTarget{PsID: "100", PsKey: "100_55_1_1"}
	state := haState{EntityID: "sensor.renamed_plant_pv_2", State: "0", LastUpdated: time.Now().UTC().Format(time.RFC3339Nano), Attributes: map[string]any{"unit_of_measurement": "kW"}}
	upgrader := websocket.Upgrader{}
	events := make(chan map[string]any, 4)
	subscribed := make(chan struct{}, 1)
	var connections, snapshotConnection, subscriptionConnection int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		conn, err := upgrader.Upgrade(w, request, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		connectionID := atomic.AddInt32(&connections, 1)
		if err := conn.WriteJSON(map[string]any{"type": "auth_required"}); err != nil {
			return
		}
		var auth map[string]any
		if conn.ReadJSON(&auth) != nil {
			return
		}
		if err := conn.WriteJSON(map[string]any{"type": "auth_ok"}); err != nil {
			return
		}
		for {
			var command map[string]any
			if conn.ReadJSON(&command) != nil {
				return
			}
			response := map[string]any{"id": command["id"], "type": "result", "success": true}
			switch command["type"] {
			case "subscribe_events":
				atomic.StoreInt32(&subscriptionConnection, connectionID)
				if conn.WriteJSON(response) != nil {
					return
				}
				subscribed <- struct{}{}
				closed := make(chan struct{})
				go func() { defer close(closed); _, _, _ = conn.ReadMessage() }()
				for {
					select {
					case <-closed:
						return
					case event := <-events:
						if conn.WriteJSON(map[string]any{"id": command["id"], "type": "event", "event": event}) != nil {
							return
						}
					}
				}
			case "get_states":
				atomic.StoreInt32(&snapshotConnection, connectionID)
				response["result"] = []haState{state}
			case "config/entity_registry/list":
				response["result"] = []haEntityRegistryEntry{{EntityID: state.EntityID, UniqueID: dashboardPlantPVUniqueID(target), Platform: "mqtt"}}
			case "lovelace/config":
				response["result"] = map[string]any{}
			default:
				t.Errorf("observer sent an unexpected operation: %v", command["type"])
				return
			}
			if conn.WriteJSON(response) != nil {
				return
			}
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &dashboardCoordinator{evaluated: make(chan struct{}, 1), observerTimer: func(d time.Duration) dashboardRuntimeTimer {
		if d == 5*time.Second {
			d = time.Millisecond
		}
		return newDashboardRuntimeTimer(d)
	}, targets: []haDashboardTarget{target}, changes: make(chan struct{}, 1), updates: make(chan struct{}, 1)}
	opts := haDashboardInstallOptions{HomeAssistantWSURL: "ws" + strings.TrimPrefix(server.URL, "http"), SupervisorToken: "synthetic-test-token"}
	ready, done := make(chan struct{}, 1), make(chan error, 1)
	var previous *dashboardEligibilityView
	go func() { done <- c.observeConnection(ctx, opts, &previous, func() { ready <- struct{}{} }) }()
	dashboardTestReceive(t, subscribed)
	dashboardTestReceive(t, ready)
	if atomic.LoadInt32(&subscriptionConnection) == atomic.LoadInt32(&snapshotConnection) {
		t.Fatal("snapshot and subscription shared a websocket reader")
	}
	// The all-events subscription must ignore unrelated data shapes safely.
	events <- map[string]any{"event_type": "unrelated", "data": map[string]any{"new_state": "not a state object"}}
	unavailable := state
	unavailable.State = "unavailable"
	events <- map[string]any{"event_type": "state_changed", "data": map[string]any{"entity_id": state.EntityID, "new_state": unavailable}}
	dashboardTestReceive(t, c.evaluated)
	cancel()
	if err := dashboardTestReceive(t, done); err != context.Canceled {
		t.Fatalf("observer cancellation: %v", err)
	}
}

func observerUpdate(s haState) dashboardObserverEvent {
	var event dashboardObserverEvent
	event.Event.EventType = "state_changed"
	event.Event.Data.EntityID = s.EntityID
	event.Event.Data.NewState = &s
	return event
}

func observerFixture(n, plants int) dashboardObservation {
	o := dashboardObservation{}
	for i := 0; i < plants; i++ {
		id := fmt.Sprint(100 + i)
		o.targets = append(o.targets, haDashboardTarget{PsID: id, PsKey: id + "_14_1_1"})
		if plants > 2 {
			o.targets = append(o.targets, haDashboardTarget{PsID: id, PsKey: id + "_14_2_1"})
		}
	}
	states := make([]haState, n)
	for i := range states {
		states[i] = dashboardTestState(fmt.Sprintf("sensor.gosungrow_%s_power_p%d", o.targets[i%len(o.targets)].PsKey, 10000+i), "1", "kW")
	}
	o.replace(states, nil)
	return o
}

func TestObserverIndexedWindows(t *testing.T) {
	o := observerFixture(450, 2)
	now := time.Now()
	v := dashboardEligibilityViewAt(o.targets, o.states, now)
	previous := &v
	flush := func(w *dashboardWindow, eval int, changed bool) {
		t.Helper()
		if err := o.evaluate(w, &previous, nil, now); err != nil {
			t.Fatal(err)
		}
		full := dashboardEligibilityViewAt(o.targets, o.states, now)
		if !reflect.DeepEqual(*previous, full) || w.evaluations != eval || w.requested != changed {
			t.Fatalf("full evaluation disagreement: evaluations=%d requested=%t", w.evaluations, w.requested)
		}
	}
	w := dashboardWindow{}
	for i := 0; i < 5000; i++ {
		if o.apply(observerUpdate(haState{EntityID: "sensor.other"}), &w, now) {
			t.Fatal("unrelated event")
		}
	}
	for _, s := range o.states {
		s.State = "-2"
		s.RegistryUniqueID = ""
		o.apply(observerUpdate(s), &w, now)
	}
	if w.relevant != 450 || len(w.affected) != 450 || w.refresh {
		t.Fatal("incorrect window counts")
	}
	flush(&w, 0, false)
	for _, value := range []string{"0", "1", "unknown", "2"} {
		w = dashboardWindow{}
		s := o.states[0]
		s.State = value
		o.apply(observerUpdate(s), &w, now)
		if value == "unknown" || value == "2" {
			flush(&w, 1, true)
		} else {
			flush(&w, 0, false)
		}
	}
	w = dashboardWindow{}
	for _, s := range o.states {
		s.State = "unavailable"
		o.apply(observerUpdate(s), &w, now)
	}
	flush(&w, 1, true)
	w = dashboardWindow{}
	a, b := o.states[0], o.states[1]
	a.LastUpdated = now.Format(time.RFC3339Nano)
	a.State = "3"
	o.apply(observerUpdate(a), &w, now)
	a.LastUpdated = now.Add(-time.Hour).Format(time.RFC3339Nano)
	a.State = "1"
	o.apply(observerUpdate(a), &w, now)
	if o.states[0].State != "3" {
		t.Fatal("older update replaced current reading")
	}
	lateRemoval := observerUpdate(a)
	lateRemoval.Event.Data.NewState = nil
	lateRemoval.Event.TimeFired = a.LastUpdated
	if o.apply(lateRemoval, &w, now) {
		t.Fatal("queued removal displaced a newer reading")
	}
	remove := observerUpdate(b)
	remove.Event.Data.NewState = nil
	o.apply(remove, &w, now)
	if _, found := o.index[b.EntityID]; found {
		t.Fatal("removed entity still indexed")
	}
	for i, state := range o.states {
		if o.index[state.EntityID] != i {
			t.Fatal("index stale after deletion")
		}
	}
	flush(&w, 1, true)
}

func TestObserverSnapshotAndEquivalence(t *testing.T) {
	o := observerFixture(1, 1)
	now := time.Now()
	soc := dashboardTestState("sensor.soc", "50", "%")
	soc.RegistryUniqueID = plantDetailIdentity(o.targets[0], "p13141")
	o.replace([]haState{soc}, nil)
	v := dashboardEligibilityViewAt(o.targets, o.states, now)
	previous := &v
	w := dashboardWindow{}
	soc.State = "51"
	o.apply(observerUpdate(soc), &w, now)
	if w.dirty {
		t.Fatal("valid SOC changed eligibility")
	}
	soc.State = "105"
	o.apply(observerUpdate(soc), &w, now)
	if err := o.evaluate(&w, &previous, nil, now); err != nil || !w.requested {
		t.Fatal("missed invalid SOC")
	}
	w = dashboardWindow{}
	soc.State = "72"
	soc.LastUpdated = now.Format(time.RFC3339Nano)
	o.apply(observerUpdate(soc), &w, now)
	var registry dashboardObserverEvent
	registry.Event.EventType = "entity_registry_updated"
	for i := 0; i < 100; i++ {
		o.apply(registry, &w, now)
	}
	duplicate := soc
	duplicate.EntityID += "_2"
	load := func([]haDashboardTarget) ([]haState, map[string]bool, error) {
		older := soc
		older.State = "1"
		older.LastUpdated = now.Add(-time.Minute).Format(time.RFC3339Nano)
		return []haState{older, duplicate}, nil, nil
	}
	if err := o.evaluate(&w, &previous, load, now); err != nil || w.refreshes != 1 || w.evaluations != 1 || o.states[0].State != "72" {
		t.Fatal("snapshot overwrote recent event")
	}
	w = dashboardWindow{}
	duplicate.State = "73"
	o.apply(observerUpdate(duplicate), &w, now)
	if err := o.evaluate(&w, &previous, nil, now); err != nil || !w.requested {
		t.Fatal("missed duplicate conflict")
	}
	w = dashboardWindow{}
	duplicate.State = "72"
	o.apply(observerUpdate(duplicate), &w, now)
	if err := o.evaluate(&w, &previous, nil, now); err != nil || !w.requested || !reflect.DeepEqual(*previous, dashboardEligibilityViewAt(o.targets, o.states, now)) {
		t.Fatal("duplicate equivalence did not recover")
	}
}

func TestObserverFixedWindows(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	timers := make(chan dashboardTestDeadline, 32)
	after := func(d time.Duration) dashboardRuntimeTimer {
		fire := make(chan time.Time, 1)
		timers <- dashboardTestDeadline{delay: d, fire: fire}
		return dashboardRuntimeTimer{channel: fire}
	}
	summaries := make(chan string, 8)
	o := observerFixture(1, 1)
	c := &dashboardCoordinator{targets: o.targets, evaluated: make(chan struct{}, 1), debug: func(f string, a ...any) { summaries <- fmt.Sprintf(f, a...) }}
	events := make(chan dashboardObserverEvent)
	done := make(chan error, 1)
	var previous *dashboardEligibilityView
	go func() {
		done <- c.observeEvents(ctx, events, nil, &previous, func() {}, after, func([]haDashboardTarget) ([]haState, map[string]bool, error) {
			return append([]haState(nil), o.states...), nil, nil
		})
	}()
	dashboardTestReceive(t, timers)
	for i := 0; i < 6; i++ {
		s := o.states[0]
		if i%2 == 0 {
			s.State = "unavailable"
		}
		for j := 0; j < 20; j++ {
			events <- observerUpdate(s)
		}
		timer := dashboardTestReceive(t, timers)
		if timer.delay != 5*time.Second || len(timers) > 0 {
			t.Fatal("window deadline moved")
		}
		timer.fire <- time.Now()
		dashboardTestReceive(t, c.evaluated)
		dashboardTestReceive(t, timers)
		line := dashboardTestReceive(t, summaries)
		if strings.Contains(line, s.EntityID) || !strings.Contains(line, "events_received=20 relevant_events=20 distinct_entities=1 eligibility_evaluations=1 snapshot_refreshes=0 reconciliation_requested=true processing_time=") {
			t.Fatal(line)
		}
	}
	events <- observerUpdate(o.states[0])
	dashboardTestReceive(t, timers)
	cancel()
	if err := dashboardTestReceive(t, done); err != context.Canceled {
		t.Fatal(err)
	}
}

func BenchmarkDashboardObserver(b *testing.B)         { benchmarkObserver(b, false) }
func BenchmarkDashboardObserverBaseline(b *testing.B) { benchmarkObserver(b, true) }

// Both paths use identical decoded events and in-memory snapshots. The baseline
// reproduces the previous linear lookup and per-event rescoring and deadline scan.
func benchmarkObserver(b *testing.B, baseline bool) {
	for _, tc := range []struct {
		name             string
		n, count, plants int
	}{
		{"numeric100", 100, 100, 1}, {"numeric500", 500, 500, 1}, {"numeric1000", 1000, 1000, 1}, {"numeric5000", 5000, 5000, 1},
		{"repeated", 500, 1000, 1}, {"registry", 1000, 500, 1}, {"irrelevant", 5000, 5000, 1}, {"multi", 5000, 2000, 3},
	} {
		b.Run(tc.name, func(b *testing.B) {
			o := observerFixture(tc.n, tc.plants)
			now := time.Now()
			snapshot := append([]haState(nil), o.states...)
			load := func([]haDashboardTarget) ([]haState, map[string]bool, error) {
				return append([]haState(nil), snapshot...), nil, nil
			}
			v := dashboardEligibilityViewAt(o.targets, o.states, now)
			prev := &v
			events := make([]dashboardObserverEvent, tc.count)
			for i := range events {
				s := o.states[i%tc.n]
				if tc.name == "repeated" {
					s = o.states[0]
				}
				if tc.name == "irrelevant" {
					s = haState{EntityID: "sensor.other"}
				}
				events[i] = observerUpdate(s)
				if tc.name == "registry" {
					events[i].Event.EventType = "entity_registry_updated"
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				w := dashboardWindow{}
				for j := range events {
					events[j].Event.Data.NewState.State = []string{"2", "1"}[i%2]
					if !baseline {
						o.apply(events[j], &w, now)
						continue
					}
					if tc.name == "registry" {
						o.states, _, _ = load(o.targets)
						w.refreshes++
					} else {
						data := events[j].Event.Data
						found := false
						for k := range o.states {
							if o.states[k].EntityID == data.EntityID {
								o.states[k] = preserveRegistry(*data.NewState, o.states[k])
								found = dashboardObserverRelevant(o.states[k], o.targets)
								break
							}
						}
						if !found {
							continue
						}
					}
					view := dashboardEligibilityViewAt(o.targets, o.states, now)
					_ = reflect.DeepEqual(*prev, view)
					prev = &view
					w.evaluations++
					dashboardNextEligibilityExpiry(o.states, o.targets, now)
				}
				if err := o.evaluate(&w, &prev, load, now); err != nil {
					b.Fatal(err)
				}
				if w.relevant > 0 {
					dashboardNextEligibilityExpiry(o.states, o.targets, now)
				}
				if tc.name == "irrelevant" && (w.relevant != 0 || w.evaluations != 0 || w.refreshes != 0) {
					b.Fatal("irrelevant traffic triggered work")
				}
				if !baseline && (w.evaluations > 1 || w.refreshes > 1) {
					b.Fatal("unbounded work")
				}
				b.ReportMetric(float64(w.evaluations), "evaluations/op")
				b.ReportMetric(float64(w.refreshes), "refreshes/op")
			}
		})
	}
}

func TestObserverWindowTriggersIdleCoordinatorImmediately(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &dashboardCoordinator{evaluated: make(chan struct{}, 1), debug: func(string, ...any) { panic("sink failed") }}
	c.logObserverWindow(dashboardWindow{})
	done := make(chan struct{})
	result := make(chan bool, 1)
	go func() {
		defer close(done)
		c.run(ctx, nil, func(time.Duration) dashboardRuntimeTimer {
			t.Error("unexpected second debounce")
			return dashboardRuntimeTimer{}
		}, func(availability bool) error { result <- availability; return nil }, func(error) {})
	}()
	c.evaluated <- struct{}{}
	if !dashboardTestReceive(t, result) {
		t.Fatal("missing availability request")
	}
	cancel()
	dashboardTestReceive(t, done)
}

func TestObserverFreshnessTransitions(t *testing.T) {
	o := observerFixture(1, 1)
	now := time.Now()
	s := o.states[0]
	s.LastUpdated = now.Add(6 * time.Minute).Format(time.RFC3339Nano)
	o.states[0] = s
	v := dashboardEligibilityViewAt(o.targets, o.states, now)
	previous := &v
	for _, want := range []time.Duration{time.Minute, 35*time.Minute - time.Millisecond, 35*time.Hour + 30*time.Minute - time.Millisecond} {
		delay := dashboardNextEligibilityExpiry(o.states, o.targets, now)
		if delay != want+time.Millisecond {
			t.Fatalf("next transition %v, want %v", delay, want+time.Millisecond)
		}
		now = now.Add(delay)
		w := dashboardWindow{dirty: true}
		if err := o.evaluate(&w, &previous, nil, now); err != nil || !w.requested {
			t.Fatal("missed freshness transition")
		}
	}
	now = time.Now()
	s.LastUpdated = now.Add(-29 * time.Minute).Format(time.RFC3339Nano)
	o.states[0] = s
	v = dashboardEligibilityViewAt(o.targets, o.states, now)
	previous = &v
	s.LastUpdated = now.Format(time.RFC3339Nano)
	w := dashboardWindow{}
	o.apply(observerUpdate(s), &w, now)
	w.dirty = true
	if err := o.evaluate(&w, &previous, nil, now.Add(2*time.Minute)); err != nil || w.requested {
		t.Fatal("expired superseded reading")
	}
}

func TestObserverUpdatesDuringRefresh(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	o := observerFixture(1, 1)
	c := &dashboardCoordinator{targets: o.targets, evaluated: make(chan struct{}, 1)}
	timers := make(chan dashboardTestDeadline, 10)
	after := func(delay time.Duration) dashboardRuntimeTimer {
		d := dashboardTestDeadline{delay: delay, fire: make(chan time.Time, 1)}
		timers <- d
		return dashboardRuntimeTimer{channel: d.fire}
	}
	events := make(chan dashboardObserverEvent, 8)
	done := make(chan error, 1)
	var previous *dashboardEligibilityView
	calls := 0
	old := o.states[0]
	renamed := old
	renamed.EntityID = "sensor.renamed"
	renamed.ObservedSelection = true
	now := time.Now()
	renamed.LastUpdated = now.Format(time.RFC3339Nano)
	load := func([]haDashboardTarget) ([]haState, map[string]bool, error) {
		calls++
		if calls == 1 {
			return []haState{old}, nil, nil
		}
		stale := renamed
		stale.LastUpdated = now.Add(-time.Minute).Format(time.RFC3339Nano)
		stale.State = "unavailable"
		events <- observerUpdate(stale)
		next := renamed
		next.LastUpdated = now.Add(time.Second).Format(time.RFC3339Nano)
		next.State = "unknown"
		events <- observerUpdate(next)
		return []haState{renamed}, map[string]bool{renamed.EntityID: true}, nil
	}
	go func() { done <- c.observeEvents(ctx, events, nil, &previous, func() {}, after, load) }()
	dashboardTestReceive(t, timers)
	remove := observerUpdate(old)
	remove.Event.Data.NewState = nil
	events <- remove
	events <- observerUpdate(renamed)
	for _, kind := range []string{"entity_registry_updated", "lovelace_updated"} {
		var event dashboardObserverEvent
		event.Event.EventType = kind
		events <- event
	}
	for i := 0; i < 2; i++ {
		timer := dashboardTestReceive(t, timers)
		if timer.delay != 5*time.Second {
			t.Fatal(timer.delay)
		}
		timer.fire <- time.Now()
		dashboardTestReceive(t, c.evaluated)
		dashboardTestReceive(t, timers)
	}
	cancel()
	if err := dashboardTestReceive(t, done); err != context.Canceled {
		t.Fatal(err)
	}
	if calls != 2 || len(previous.Entities) != 1 || previous.Entities[0].Entity != renamed.EntityID || previous.Entities[0].Numeric {
		t.Fatalf("inconsistent observation, loads=%d", calls)
	}
}
