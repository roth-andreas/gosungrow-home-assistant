package cmd

import (
	"context"
	"errors"
	"log"
	"math"
	"time"

	cloud "github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud"
)

type liveResult struct {
	source *cloud.LiveSource
	stream *cloud.LiveStream
	lease  cloud.LiveLease
	err    error
}
type startupResult struct {
	snapshot cloud.LiveSnapshot
	expires  time.Time
	reason   string
}
type liveSession struct {
	startup                 <-chan startupResult
	cancelStartup           context.CancelFunc
	activation              *cloud.LiveActivation
	lastDiagnostic          string
	decisions               [5]string
	rejected                error
	id                      string
	owner                   *dashboardLive
	binding                 liveBinding
	client                  cloud.LiveClient
	discovery               *dashboardDiscovery
	generation              uint32
	listening               <-chan bool
	listenAfter             time.Time
	signals                 chan liveSignal
	viewers                 map[string]time.Time
	blocked                 map[string]bool
	operationDeadline       time.Time
	limit, pause, last      time.Time
	retry, watch, measured  time.Time
	attempts                int
	unsupported, awaitLogin bool
	status                  string
	data                    map[string]any
	current                 liveResult
	pending                 chan liveResult
	cancel                  context.CancelFunc
}

func (s *liveSession) publish() {
	if s.owner == nil {
		return
	}
	msg := map[string]any{"schema": 1, "status": s.status}
	if !s.pause.IsZero() {
		msg["paused_until"] = s.pause
	}
	s.owner.broker.LiveSend(s.id, "status", msg)
	if s.data != nil {
		s.owner.broker.LiveSend(s.id, "data", s.message(time.Now()))
	}
}

// message stamps each transmission so the card can derive the measurement age
// without comparing its clock with the app clock.
func (s *liveSession) message(sent time.Time) map[string]any {
	msg := map[string]any{"sent_at": sent}
	for key, value := range s.data {
		msg[key] = value
	}
	return msg
}
func (s *liveSession) transition(status string) {
	if status != s.status {
		s.note("session", status)
		s.status = status
		s.publish()
	}
}
func (s *liveSession) note(stage, reason string) {
	key := stage + "/" + reason
	if s.owner != nil && key != s.lastDiagnostic {
		log.Printf("Dashboard live target=%s gateway=%s stage=%s reason=%s", s.id, s.client.Gateway(), stage, reason)
		s.lastDiagnostic = key
	}
}
func (s *liveSession) stopStartup() {
	if s.cancelStartup != nil {
		s.cancelStartup()
		s.cancelStartup = nil
	}
	s.startup = nil
}

func (s *liveSession) consumeStartup(now time.Time) {
	select {
	case result := <-s.startup:
		s.stopStartup()
		if result.reason == "skipped" || result.reason == "cancelled" || !now.Before(result.expires) {
			return
		}
		snap := result.snapshot
		if snap.Measured.IsZero() {
			s.note("snapshot", result.reason)
			return
		}
		if !snap.Measured.After(s.measured) || snap.Measured.After(now) || now.Sub(snap.Measured) > 15*time.Second {
			return
		}
		s.accept(snap, now)
		if s.data != nil {
			s.note("snapshot", "accepted")
		}
	default:
	}
}

func (s *liveSession) stop(status string) {
	s.stopStartup()
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.pending = nil
	if stream := s.current.stream; stream != nil {
		s.owner.workers.Add(1)
		go func() { defer s.owner.workers.Done(); stream.Close() }()
	}
	s.current = liveResult{}
	s.decisions = [5]string{}
	s.data = nil
	s.watch = time.Time{}
	s.rejected = nil
	s.transition(status)
}
func (s *liveSession) expire(now time.Time) {
	if len(s.viewers) == 0 {
		return
	}
	capped := !now.Before(s.limit)
	for v, end := range s.viewers {
		if capped {
			s.blocked[v] = true
		}
		if capped || !now.Before(end) {
			delete(s.viewers, v)
		}
	}
	if len(s.viewers) == 0 {
		if capped {
			s.pause = s.limit.Add(5 * time.Minute)
		}
		s.stop("standard")
		s.measured, s.last, s.retry = time.Time{}, time.Time{}, time.Time{}
		s.attempts = 0
		if capped {
			s.publish()
		}
	}
}
func (s *liveSession) demand(sig liveSignal) {
	if s.blocked[sig.viewer] || sig.at.Before(s.pause) {
		s.blocked[sig.viewer] = true
		return
	}
	if len(s.viewers) == 0 {
		s.pause = time.Time{}
		s.activation = new(cloud.LiveActivation)
		s.limit = sig.at.Add(30 * time.Minute)
		s.viewers = map[string]time.Time{}
	}
	s.viewers[sig.viewer] = sig.at.Add(90 * time.Second)
	s.last = sig.at
}
func (s *liveSession) backoff(now time.Time) {
	delays := []int{15, 30, 60, 120, 300}
	s.retry = now.Add(time.Duration(delays[s.attempts]) * time.Second)
	if s.attempts < len(delays)-1 {
		s.attempts++
	}
}
func (s *liveSession) fail(now time.Time, err error) {
	s.note(cloud.LiveFailureDetails(err))
	switch {
	case errors.Is(err, cloud.ErrLiveUnsupported):
		s.unsupported = true
		s.stop("standard")
	case errors.Is(err, cloud.ErrLiveSession):
		s.awaitLogin = true
		s.owner.Lock()
		if s.client.SameSession(s.owner.registry.client) {
			s.owner.invalid = true
		}
		s.owner.Unlock()
		s.stop("standard")
	default:
		s.backoff(now)
		if s.current.stream == nil {
			s.stop("standard")
		}
	}
}
func (s *liveSession) launch(parent context.Context, now time.Time) {
	old, client, device := s.current, s.client, s.binding.device
	activation := s.activation
	deadline := now.Add(time.Minute)
	if old.stream == nil {
		deadline = deadline.Add(3 * time.Minute)
	}
	if deadline.After(s.limit) {
		deadline = s.limit
	}
	if old.stream != nil && old.lease.Expires.Before(deadline) {
		deadline = old.lease.Expires
	}
	ctx, cancel := context.WithDeadline(parent, deadline)
	done := make(chan liveResult)
	s.cancel, s.pending = cancel, done
	var snapshotCtx context.Context
	var startup chan startupResult
	if old.stream == nil && s.measured.IsZero() {
		snapshotCtx, s.cancelStartup = context.WithCancel(parent)
		startup = make(chan startupResult, 1)
		s.startup = startup
	}
	if old.stream == nil {
		s.transition("connecting")
	}
	s.owner.workers.Add(1)
	go func() {
		defer s.owner.workers.Done()
		report := func(details string) {
			log.Printf("Dashboard live target=%s gateway=%s stage=subscription %s", s.id, client.Gateway(), details)
		}
		r := old
		if old.stream == nil {
			r.source, r.err = client.Prepare(ctx, device, func(live, second, sw string) {
				log.Printf("Dashboard live target=%s gateway=%s stage=support reason=flags is_support_live_data=%s is_support_second_level=%s second_level_switch=%s", s.id, client.Gateway(), live, second, sw)
			})
			if r.err == nil && ctx.Err() == nil {
				r.err = r.source.EnsureActive(ctx, activation, func(reason string) {
					log.Printf("Dashboard live target=%s gateway=%s stage=activation reason=%s", s.id, client.Gateway(), reason)
				})
			}
			if r.err == nil && ctx.Err() == nil {
				r.lease, r.err = r.source.Subscribe(ctx, nil, report)
			}
			if r.err == nil && ctx.Err() == nil {
				if startup != nil {
					s.owner.workers.Add(1)
					go func(source *cloud.LiveSource, lease cloud.LiveLease) {
						defer s.owner.workers.Done()
						snap, reason := source.Bootstrap(snapshotCtx, lease, activation, completeStartup)
						startup <- startupResult{snap, lease.Expires, reason}
					}(r.source, r.lease)
				}
				r.stream, r.err = r.source.Connect(ctx, r.lease)
			}
		} else {
			r.lease, r.err = r.source.Subscribe(ctx, &old.lease, report)
			if r.err == nil && ctx.Err() == nil {
				r.err = r.stream.Switch(ctx, old.lease.Topic, r.lease.Topic)
			}
		}
		select {
		case done <- r:
		case <-parent.Done():
			if old.stream == nil && r.stream != nil {
				r.stream.Close()
			}
		case <-ctx.Done():
			if old.stream == nil && r.stream != nil {
				r.stream.Close()
			}
		}
	}()
	s.operationDeadline = deadline
}

func (s *liveSession) advance(ctx context.Context, now time.Time) {
	requested := false
	for n := len(s.signals); n > 0; n-- {
		sig := <-s.signals
		s.expire(sig.at)
		if sig.at.Add(90 * time.Second).After(now) {
			s.demand(sig)
			requested = true
		}
	}
	s.expire(now)
	if requested {
		defer s.publish()
	}
	if ctx.Err() != nil || len(s.viewers) == 0 || s.unsupported || s.awaitLogin {
		return
	}
	if !s.client.Available() {
		s.note("session", "unavailable")
		return
	}
	if s.pending != nil {
		select {
		case r := <-s.pending:
			s.cancel()
			s.cancel = nil
			s.pending = nil
			if r.err != nil {
				s.fail(now, r.err)
				return
			}
			if s.current.stream == nil {
				if s.watch.IsZero() {
					s.watch = now.Add(45 * time.Second)
				}
				s.note("connection", "subscribed")
			} else {
				s.note("subscription", "renewed")
			}
			s.current = r
		default:
			if !now.Before(s.operationDeadline) {
				s.cancel()
				s.cancel = nil
				s.pending = nil
				s.fail(now, context.DeadlineExceeded)
			}
		}
	}
	if s.current.stream == nil && s.pending != nil {
		s.consumeStartup(now)
		if s.data != nil && !now.Before(s.watch) {
			s.data = nil
			s.watch = time.Time{}
			s.transition("standard")
		}
	}
	if stream := s.current.stream; stream != nil {
		select {
		case <-stream.Lost():
			s.note("connection", "lost")
			s.stop("stale")
			s.backoff(now)
			return
		default:
		}
		if !now.Before(s.current.lease.Expires) {
			s.note("subscription", "expired")
			s.stop("standard")
		} else {
			for n := len(stream.Packets()); n > 0; n-- {
				p := <-stream.Packets()
				if snap, err := stream.Decode(p, s.current.lease); err != nil {
					s.rejected = err
				} else {
					s.accept(snap, now)
					if s.data != nil {
						s.stopStartup()
					}
				}
			}
			s.consumeStartup(now)
			if !now.Before(s.watch) {
				// Report one reason at fallback, even if every packet was rejected.
				if s.rejected != nil {
					s.note(cloud.LiveFailureDetails(s.rejected))
				} else {
					s.note("freshness", "no_new_reading")
				}
				s.stop("stale")
				s.backoff(now)
				return
			}
			if now.Before(s.current.lease.RenewAt) || now.Sub(s.last) > 30*time.Second {
				return
			}
		}
	}
	if s.pending == nil && !now.Before(s.retry) {
		s.launch(ctx, now)
	}
}
func (s *liveSession) accept(snap cloud.LiveSnapshot, now time.Time) {
	if !snap.Measured.After(s.measured) || now.Sub(snap.Measured) >= 45*time.Second || snap.Measured.After(now) {
		return
	}
	s.measured = snap.Measured
	p, b := snap.Points, s.binding
	complete := true
	for i, metric := range []struct {
		name                  string
		ids                   []int
		topology, alternative bool
	}{
		{"pv_power", []int{13003}, b.plant && b.dc, b.proof.PV},
		{"battery_soc", []int{13141}, b.plant, b.proof.SOC},
		{"grid_power", []int{13149, 13121}, b.plant, b.proof.Grid},
		{"battery_power", []int{13150, 13126}, b.plant, b.proof.Battery},
		{"load_power", []int{13003, 13149, 13121, 13150, 13126}, b.plant && b.dc, b.proof.PV && b.proof.Grid && b.proof.Battery},
	} {
		reason := b.proof.Reason
		ok := metric.topology || metric.alternative
		if metric.topology {
			reason = "topology_verified"
		} else if reason == "inventory_verified" && !ok {
			reason = "missing_query_points"
		} else if reason == "" {
			reason = "coverage_unverified"
		}
		for _, id := range metric.ids {
			if _, present := p[id]; !present {
				ok = false
				reason = "missing_live_inputs"
				break
			}
		}
		if reason != s.decisions[i] {
			log.Printf("Dashboard live target=%s gateway=%s stage=source metric=%s eligible=%t reason=%s", s.id, s.client.Gateway(), metric.name, ok, reason)
			s.decisions[i] = reason
		}
		complete = complete && ok
	}
	var m map[string]float64
	if complete {
		m = liveDiagram(p)
	}
	if m == nil {
		if complete {
			s.note("source", "inconsistent_power")
		} else {
			s.note("source", "incomplete_diagram")
		}
		if s.data != nil {
			s.data = nil
			s.transition("standard")
		}
		return
	}
	s.attempts = 0
	s.watch = now.Add(45*time.Second - now.Sub(snap.Measured))
	s.data = map[string]any{"schema": 2, "measured_at": snap.Measured, "received_at": snap.Received, "metrics": m}
	s.rejected = nil
	if s.status != "live" {
		s.note("measurements", "receiving")
	}
	s.status = "live"
	s.publish()
}

func completeStartup(points map[int]float64) bool {
	for _, id := range []int{13003, 13149, 13121, 13126, 13150, 13141} {
		if _, ok := points[id]; !ok {
			return false
		}
	}
	return liveDiagram(points) != nil
}

// All inputs belong to one validated measurement. Home is the balance of solar,
// battery and grid, so it includes the inverter's own demand. The routes follow
// the standard view, where solar counts before the battery (REQ-DATA-031).
func liveDiagram(p map[int]float64) map[string]float64 {
	pv, in, out, ch, dis := p[13003], p[13149], p[13121], p[13126], p[13150]
	supply := pv + in + dis
	home := supply - out - ch
	if pv < 0 || in < 0 || out < 0 || ch < 0 || dis < 0 || home < -math.Max(50, supply*0.05) || math.IsInf(home, 0) || math.IsNaN(home) || (in > 0 && out > 0) || (ch > 0 && dis > 0) {
		return nil
	}
	home = math.Max(0, home)
	solarToGrid := math.Min(pv, out)
	solarToBattery := math.Min(ch, pv-solarToGrid)
	gridToBattery := math.Min(in, ch-solarToBattery)
	gridToHome := math.Min(home, in-gridToBattery)
	batteryToGrid := math.Min(dis, out-solarToGrid)
	solarToHome := math.Min(home-gridToHome, pv-solarToGrid-solarToBattery)
	m := map[string]float64{
		"pv_power": pv, "load_power": home, "grid_power": in - out, "battery_power": dis - ch,
		"pv_to_grid_power": solarToGrid, "pv_to_battery_power": solarToBattery, "pv_to_load_power": solarToHome,
		"grid_to_battery_power": gridToBattery, "grid_to_load_power": gridToHome,
		"battery_to_grid_power": batteryToGrid, "battery_to_load_power": home - gridToHome - solarToHome,
	}
	for metric, watts := range m {
		m[metric] = watts / 1000
	}
	m["battery_soc"] = p[13141]
	return m
}
