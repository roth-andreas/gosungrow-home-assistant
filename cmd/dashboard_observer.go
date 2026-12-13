package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"time"
)

type dashboardEligibility struct {
	Entity, Identity, Unit, StateClass, DeviceClass string
	DeviceID, Platform                              string
	RegistryObserved                                bool
	Numeric, RecentPower, RecentEnergy, InvalidSOC  bool
}

type dashboardEligibilityMatch struct {
	Target, Metric, Entity string
	Confident, Ambiguous   bool
}

type dashboardEligibilityView struct {
	Entities []dashboardEligibility
	Matches  []dashboardEligibilityMatch
}

func dashboardObserverRelevant(state haState, targets []haDashboardTarget) bool {
	if state.ObservedSelection {
		return true
	}
	for _, target := range targets {
		identity, name := strings.ToLower(state.RegistryUniqueID), strings.ToLower(state.EntityID)
		if strings.Contains(identity, "gosungrow") && dashboardCanonicalTargetAffinity(identity, target, false) ||
			strings.Contains(name, "gosungrow") && dashboardCanonicalTargetAffinity(name, target, false) {
			return true
		}
	}
	return false
}

func dashboardNextEligibilityExpiry(states []haState, targets []haDashboardTarget, now time.Time) time.Duration {
	// No polling loop: wake only when a relevant source crosses a freshness
	// boundary (including becoming eligible after a future-dated timestamp).
	next := 36 * time.Hour
	for _, state := range states {
		if !dashboardObserverRelevant(state, targets) {
			continue
		}
		stamp := stateStamp(state)
		if stamp.IsZero() {
			continue
		}
		for _, deadline := range []time.Time{stamp.Add(-5 * time.Minute), stamp.Add(dashboardSourceFreshness("pv_power")), stamp.Add(dashboardSourceFreshness("p13199"))} {
			delay := deadline.Sub(now) + time.Millisecond
			if delay > 0 && delay < next {
				next = delay
			}
		}
	}
	return next
}

// Numeric values and update timestamps are intentionally absent from this
// comparison. They matter only when validity, freshness, or ambiguity changes.
func dashboardEligibilityViewAt(targets []haDashboardTarget, states []haState, now time.Time) dashboardEligibilityView {
	view := dashboardEligibilityView{}
	for _, state := range states {
		if dashboardObserverRelevant(state, targets) {
			view.Entities = append(view.Entities, dashboardEligibility{
				Entity: state.EntityID, Identity: state.RegistryUniqueID, Unit: dashboardStateUnit(state),
				StateClass:  stringValue(state.Attributes["state_class"]),
				DeviceClass: stringValue(state.Attributes["device_class"]),
				DeviceID:    state.RegistryDeviceID, Platform: state.RegistryPlatform, RegistryObserved: state.RegistryObserved,
				Numeric:      dashboardStateHasUsableNumericValue(state),
				InvalidSOC:   dashboardStateUnit(state) == "%" && !dashboardSOCValid("p13141", state),
				RecentPower:  dashboardSourceStateRecent(state, "pv_power", now),
				RecentEnergy: dashboardSourceStateRecent(state, "p13199", now),
			})
		}
	}
	sort.Slice(view.Entities, func(i, j int) bool { return view.Entities[i].Entity < view.Entities[j].Entity })
	for _, target := range targets {
		for _, metric := range dashboardSourceMetricDefinitions {
			match := dashboardSemanticRecommendationAt(target, metric.Metric, states, len(targets) == 1, now)
			view.Matches = append(view.Matches, dashboardEligibilityMatch{Target: target.PsKey, Metric: metric.Metric, Entity: match.Entity, Confident: match.Confident, Ambiguous: match.Ambiguous})
		}
	}
	return view
}

func loadDashboardObserverSnapshot(ctx context.Context, opts haDashboardInstallOptions, targets []haDashboardTarget) ([]haState, map[string]bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	client, err := newHAWSClient(ctx, opts.HomeAssistantWSURL, opts.SupervisorToken)
	if err != nil {
		return nil, nil, err
	}
	defer client.Close()
	states, err := client.ListStates(ctx)
	if err != nil {
		return nil, nil, err
	}
	registry, err := client.ListEntityRegistry(ctx)
	if err != nil {
		return nil, nil, err
	}
	config, err := client.GetConfig(ctx, opts.DashboardURLPath)
	if err != nil {
		var wsErr *haWSCallError
		if !errors.As(err, &wsErr) || !wsErr.IsCode("config_not_found") {
			return nil, nil, err
		}
	}
	selected := make(map[string]bool)
	for _, choices := range []map[string]map[string]string{extractDashboardSourceDefaults(config), extractDashboardSourceOverrides(config)} {
		for _, target := range targets {
			for _, id := range []string{dashboardSourceMappingID(target), strings.ToLower(target.PsKey)} {
				for _, entity := range choices[id] {
					selected[strings.ToLower(entity)] = true
				}
			}
		}
	}
	states = enrichDashboardStatesWithRegistry(states, registry)
	for i := range states {
		states[i].ObservedSelection = selected[strings.ToLower(states[i].EntityID)]
	}
	return states, selected, nil
}

func (c *dashboardCoordinator) observe(ctx context.Context, opts haDashboardInstallOptions, report func(string, error)) {
	var previous *dashboardEligibilityView
	runDashboardObserver(ctx, newDashboardRuntimeTimer, func(ready func()) error {
		return c.observeConnection(ctx, opts, &previous, ready)
	}, func(err error) { report("observation", err) })
}

func runDashboardObserver(ctx context.Context, after func(time.Duration) dashboardRuntimeTimer, connect func(func()) error, report func(error)) {
	delays := []time.Duration{30 * time.Second, 90 * time.Second, 300 * time.Second}
	attempt := 0
	for ctx.Err() == nil {
		err := connect(func() { attempt = 0 })
		if ctx.Err() != nil {
			return
		}
		report(err)
		index := attempt
		if index >= len(delays) {
			index = len(delays) - 1
		}
		timer := after(delays[index])
		select {
		case <-ctx.Done():
			timer.clear()
			return
		case <-timer.channel:
		}
		timer.clear()
		attempt++
	}
}

type dashboardObserverEvent struct {
	Type  string `json:"type"`
	Event struct {
		EventType string `json:"event_type"`
		TimeFired string `json:"time_fired"`
		Data      struct {
			EntityID string   `json:"entity_id"`
			NewState *haState `json:"new_state"`
		} `json:"data"`
	} `json:"event"`
}

func (c *dashboardCoordinator) observeConnection(ctx context.Context, opts haDashboardInstallOptions, previous **dashboardEligibilityView, ready func()) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	client, err := newHAWSClient(ctx, opts.HomeAssistantWSURL, opts.SupervisorToken)
	if err != nil {
		return err
	}
	defer client.Close()
	// One event subscription and one reader own this dedicated connection.
	// Snapshot requests always use a separate request/response connection.
	if err := client.call(map[string]any{"type": "subscribe_events"}, nil); err != nil {
		return err
	}
	events := make(chan dashboardObserverEvent, 128)
	readErrors := make(chan error, 1)
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		_ = client.conn.SetReadDeadline(time.Time{})
		for {
			var raw json.RawMessage
			if err := client.conn.ReadJSON(&raw); err != nil {
				readErrors <- err
				return
			}
			var event dashboardObserverEvent
			var envelope struct {
				Type  string `json:"type"`
				Event struct {
					EventType string `json:"event_type"`
				} `json:"event"`
			}
			if err := json.Unmarshal(raw, &envelope); err != nil {
				readErrors <- err
				return
			}
			if envelope.Type != "event" || (envelope.Event.EventType != "state_changed" && envelope.Event.EventType != "entity_registry_updated" && envelope.Event.EventType != "lovelace_updated") {
				continue
			}
			if err := json.Unmarshal(raw, &event); err != nil {
				readErrors <- err
				return
			}
			select {
			case events <- event:
			case <-ctx.Done():
				return
			}
		}
	}()
	defer func() {
		cancel()
		_ = client.Close()
		<-readerDone
	}()
	after := c.observerTimer
	if after == nil {
		after = newDashboardRuntimeTimer
	}
	return c.observeEvents(ctx, events, readErrors, previous, ready, after, func(targets []haDashboardTarget) ([]haState, map[string]bool, error) {
		return loadDashboardObserverSnapshot(ctx, opts, targets)
	})
}

// Only the observer worker mutates this index. The bounded websocket channel
// applies backpressure while a joined snapshot is in flight.
type dashboardObservation struct {
	targets    []haDashboardTarget
	states     []haState
	selected   map[string]bool
	index      map[string]int
	duplicates map[string]int
}

func dashboardDuplicateKey(id string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(id)), "_2")
}

func (o *dashboardObservation) replace(states []haState, selected map[string]bool) {
	o.states, o.selected = states, selected
	o.index = make(map[string]int, len(states))
	o.duplicates = make(map[string]int, len(states))
	for i, state := range states {
		o.index[state.EntityID] = i
		o.duplicates[dashboardDuplicateKey(state.EntityID)]++
	}
}

type dashboardWindow struct {
	received, relevant, evaluations, refreshes int
	affected                                   map[string]bool
	dirty, refresh, requested                  bool
	elapsed                                    time.Duration
	evaluatedAt                                time.Time
}

func stateStamp(s haState) time.Time {
	raw := strings.TrimSpace(s.LastUpdated)
	if raw == "" {
		raw = strings.TrimSpace(s.LastChanged)
	}
	stamp, _ := time.Parse(time.RFC3339Nano, raw)
	return stamp
}

func newerObservation(old, next haState) bool {
	a, b := stateStamp(old), stateStamp(next)
	return !a.IsZero() && !b.IsZero() && a.After(b)
}

func preserveRegistry(next, old haState) haState {
	next.RegistryUniqueID, next.RegistryDeviceID, next.RegistryPlatform, next.RegistryObserved = old.RegistryUniqueID, old.RegistryDeviceID, old.RegistryPlatform, old.RegistryObserved
	next.ObservedSelection = old.ObservedSelection
	return next
}

func (o *dashboardObservation) eligibilityMayChange(old, next haState, now time.Time) bool {
	if dashboardStateHasUsableNumericValue(old) != dashboardStateHasUsableNumericValue(next) ||
		dashboardSourceStateRecent(old, "pv_power", now) != dashboardSourceStateRecent(next, "pv_power", now) ||
		dashboardSourceStateRecent(old, "p13199", now) != dashboardSourceStateRecent(next, "p13199", now) ||
		!reflect.DeepEqual(old.Attributes, next.Attributes) {
		return true
	}
	// A timestamp change can move a boundary into the current window.
	if old.LastUpdated != next.LastUpdated || old.LastChanged != next.LastChanged {
		for _, metric := range []string{"pv_power", "p13199"} {
			if dashboardSourceStateRecent(next, metric, now) != dashboardSourceStateRecent(next, metric, now.Add(5*time.Second)) {
				return true
			}
		}
	}
	if old.State == next.State {
		return false
	}
	// Equal numeric validity alone cannot establish duplicate equivalence.
	return o.duplicates[dashboardDuplicateKey(next.EntityID)] > 1 ||
		(dashboardStateUnit(next) == "%" && dashboardSOCValid("p13141", old) != dashboardSOCValid("p13141", next))
}

func (o *dashboardObservation) apply(event dashboardObserverEvent, w *dashboardWindow, now time.Time) bool {
	w.received++
	data := event.Event.Data
	id := data.EntityID
	if event.Event.EventType != "state_changed" {
		w.refresh = true
	} else if i, found := o.index[id]; found {
		old := o.states[i]
		if data.NewState == nil {
			// A queued removal can predate a recreation already in the snapshot.
			if newerObservation(old, haState{LastUpdated: event.Event.TimeFired}) {
				return false
			}
			last := len(o.states) - 1
			o.states[i] = o.states[last]
			o.index[o.states[i].EntityID] = i
			o.states[last] = haState{}
			o.states = o.states[:last]
			delete(o.index, id)
			key := dashboardDuplicateKey(id)
			o.duplicates[key]--
			if o.duplicates[key] == 0 {
				delete(o.duplicates, key)
			}
			if !dashboardObserverRelevant(old, o.targets) {
				return false
			}
			w.dirty = true
		} else {
			next := preserveRegistry(*data.NewState, old)
			if newerObservation(old, next) {
				return false
			}
			o.states[i] = next
			if !dashboardObserverRelevant(next, o.targets) {
				return false
			}
			if !w.dirty && o.eligibilityMayChange(old, next, now) {
				w.dirty = true
			}
		}
	} else {
		if data.NewState == nil || (!o.selected[strings.ToLower(id)] && !dashboardObserverRelevant(*data.NewState, o.targets)) {
			return false
		}
		// Retain the newest creation event until its registry join.
		o.index[id] = len(o.states)
		o.states = append(o.states, *data.NewState)
		o.duplicates[dashboardDuplicateKey(id)]++
		w.refresh = true
	}
	w.relevant++
	if id != "" {
		if w.affected == nil {
			w.affected = make(map[string]bool)
		}
		w.affected[id] = true
	}
	return true
}

type dashboardSnapshotLoader func([]haDashboardTarget) ([]haState, map[string]bool, error)

func (o *dashboardObservation) evaluate(w *dashboardWindow, previous **dashboardEligibilityView, load dashboardSnapshotLoader, now time.Time) error {
	if w.refresh {
		states, selected, err := load(o.targets)
		if err != nil {
			return err
		}
		for i, s := range states {
			j, ok := o.index[s.EntityID]
			if !ok {
				continue
			}
			current := o.states[j]
			// Registry evidence belongs to this snapshot, even when the last
			// reading came from a previous window. Never cross a known identity change.
			sameIdentity := current.RegistryUniqueID == "" || current.RegistryUniqueID == s.RegistryUniqueID
			if sameIdentity && newerObservation(current, s) {
				states[i] = preserveRegistry(current, s)
			}
		}
		o.replace(states, selected)
		w.refreshes++
		w.dirty = true
	}
	if now.IsZero() {
		now = time.Now()
	}
	w.evaluatedAt = now
	if w.dirty {
		view := dashboardEligibilityViewAt(o.targets, o.states, now)
		w.evaluations++
		w.requested = *previous != nil && !reflect.DeepEqual(**previous, view)
		*previous = &view
	}
	return nil
}

func (c *dashboardCoordinator) observeEvents(ctx context.Context, events <-chan dashboardObserverEvent, readErrors <-chan error, previous **dashboardEligibilityView, ready func(), after func(time.Duration) dashboardRuntimeTimer, load dashboardSnapshotLoader) error {
	o := dashboardObservation{targets: c.snapshotTargets()}
	initial := dashboardWindow{refresh: true}
	if err := o.evaluate(&initial, previous, load, time.Time{}); err != nil {
		return err
	}
	if initial.requested {
		select {
		case c.changes <- struct{}{}:
		default:
		}
	}
	ready()
	var window dashboardRuntimeTimer
	defer window.clear()
	var due time.Time
	scheduleExpiry := func(now time.Time) dashboardRuntimeTimer {
		delay := dashboardNextEligibilityExpiry(o.states, o.targets, now)
		due = now.Add(delay)
		return after(time.Until(due))
	}
	expiry := scheduleExpiry(initial.evaluatedAt)
	defer expiry.clear()
	var w dashboardWindow
	open := func() {
		if window.channel == nil {
			window = after(5 * time.Second)
		}
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-readErrors:
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		case <-expiry.channel:
			expiry.clear()
			w.dirty = true
			open()
		case <-c.updates:
			w.refresh = true
			open()
		case event := <-events:
			start := time.Now()
			if o.apply(event, &w, start) {
				open()
			}
			w.elapsed += time.Since(start)
		case <-window.channel:
			window.clear()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			start := time.Now()
			// A ready deadline and a window close may race in select.
			if !start.Before(due) {
				w.dirty = true
			}
			if w.refresh {
				o.targets = c.snapshotTargets()
			}
			if err := o.evaluate(&w, previous, load, time.Time{}); err != nil {
				return err
			}
			if w.requested {
				select {
				case c.evaluated <- struct{}{}:
				default:
				}
			}
			expiry.clear()
			expiry = scheduleExpiry(w.evaluatedAt)
			if c.debug != nil {
				w.elapsed += time.Since(start)
				c.logObserverWindow(w)
			}
			w = dashboardWindow{}
		}
	}
}

func (c *dashboardCoordinator) logObserverWindow(w dashboardWindow) {
	// A failed diagnostic sink must not stop MQTT or observation.
	defer func() { _ = recover() }()
	c.debug("Dashboard observer: events_received=%d relevant_events=%d distinct_entities=%d eligibility_evaluations=%d snapshot_refreshes=%d reconciliation_requested=%t processing_time=%s\n", w.received, w.relevant, len(w.affected), w.evaluations, w.refreshes, w.requested, w.elapsed)
}
