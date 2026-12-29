package cmd

import (
	"context"
	"errors"
	"log"
	"time"

	cloud "github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud"
)

type liveResult struct {
	source *cloud.LiveSource
	stream *cloud.LiveStream
	lease  cloud.LiveLease
	err    error
}
type liveSession struct {
	lastDiagnostic          string
	decisions               [4]string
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
		s.owner.broker.LiveSend(s.id, "data", s.data)
	}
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
func (s *liveSession) stop(status string) {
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
	s.decisions = [4]string{}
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
	deadline := now.Add(60 * time.Second)
	if deadline.After(s.limit) {
		deadline = s.limit
	}
	if old.stream != nil && old.lease.Expires.Before(deadline) {
		deadline = old.lease.Expires
	}
	ctx, cancel := context.WithDeadline(parent, deadline)
	done := make(chan liveResult)
	s.cancel, s.pending = cancel, done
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
				r.lease, r.err = r.source.Subscribe(ctx, nil, report)
			}
			if r.err == nil && ctx.Err() == nil {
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
				s.watch = now.Add(45 * time.Second)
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
				}
			}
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
	p := snap.Points
	m := map[string]float64{}
	b := s.binding
	for i, metric := range []struct {
		name                          string
		positive, negative            int
		device, topology, alternative bool
	}{
		{"pv_power", 13003, 0, b.scope.pv, b.dc, b.proof.PV},
		{"battery_soc", 13141, 0, b.scope.soc, b.plant, b.proof.SOC},
		{"grid_power", 13149, 13121, b.scope.grid, b.plant, b.proof.Grid},
		{"battery_power", 13150, 13126, b.scope.battery, b.plant, b.proof.Battery},
	} {
		v, ok := p[metric.positive]
		if metric.negative != 0 {
			other, present := p[metric.negative]
			ok = ok && present
			v -= other
		}
		reason := b.proof.Reason
		eligible := metric.device || metric.topology || metric.alternative
		switch {
		case !ok:
			reason = "missing_live_inputs"
		case metric.device:
			reason = "device_scope"
		case metric.topology:
			reason = "topology_verified"
		case metric.alternative:
			reason = "inventory_verified"
		case reason == "inventory_verified":
			reason = "missing_query_points"
		case reason == "":
			reason = "coverage_unverified"
		}
		if s.decisions[i] != reason {
			log.Printf("Dashboard live target=%s gateway=%s stage=source metric=%s eligible=%t reason=%s", s.id, s.client.Gateway(), metric.name, ok && eligible, reason)
			s.decisions[i] = reason
		}
		if ok && eligible {
			if metric.name != "battery_soc" {
				v /= 1000
			}
			m[metric.name] = v
		}
	}
	if len(m) == 0 {
		s.note("source", "no_eligible_metrics")
		return
	}
	s.attempts = 0
	s.watch = now.Add(45*time.Second - now.Sub(snap.Measured))
	s.measured = snap.Measured
	s.data = map[string]any{"schema": 1, "measured_at": snap.Measured, "received_at": snap.Received, "metrics": m}
	s.rejected = nil
	if s.status != "partial" {
		s.note("measurements", "receiving")
	}
	s.status = "partial"
	s.publish()
}
