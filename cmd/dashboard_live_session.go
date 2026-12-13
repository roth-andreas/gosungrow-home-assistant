package cmd

import (
	"context"
	cloud "github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud"
	"log"
	"time"
)

type liveResult struct {
	source *cloud.LiveSource
	stream *cloud.LiveStream
	lease  cloud.LiveLease
	err    error
}
type liveSession struct {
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
		s.note(status)
		s.status = status
		s.publish()
	}
}
func (s *liveSession) note(event string) {
	if s.owner != nil {
		log.Printf("Dashboard live target=%s event=%s", s.id, event)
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
	s.data = nil
	s.watch = time.Time{}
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
	switch err {
	case cloud.ErrLiveUnsupported:
		s.note("unsupported")
		s.unsupported = true
		s.stop("standard")
	case cloud.ErrLiveSession:
		s.note("session_invalid")
		s.awaitLogin = true
		s.owner.Lock()
		if s.client.SameSession(s.owner.registry.client) {
			s.owner.invalid = true
		}
		s.owner.Unlock()
		s.stop("standard")
	default:
		s.note("retry_scheduled")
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
		r := old
		if old.stream == nil {
			r.source, r.err = client.Prepare(ctx, device)
			if r.err == nil && ctx.Err() == nil {
				r.lease, r.err = r.source.Subscribe(ctx, nil)
			}
			if r.err == nil && ctx.Err() == nil {
				r.stream, r.err = r.source.Connect(ctx, r.lease)
			}
		} else {
			r.lease, r.err = r.source.Subscribe(ctx, &old.lease)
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
	if ctx.Err() != nil || len(s.viewers) == 0 || !s.client.Available() || s.unsupported || s.awaitLogin {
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
				s.note("supported_connected_subscribed")
			} else {
				s.note("renewed")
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
			s.stop("stale")
			s.backoff(now)
			return
		default:
		}
		if !now.Before(s.current.lease.Expires) {
			s.stop("standard")
		} else {
			for n := len(stream.Packets()); n > 0; n-- {
				p := <-stream.Packets()
				if snap, ok := stream.Decode(p, s.current.lease); ok {
					s.accept(snap, now)
				}
			}
			if !now.Before(s.watch) {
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
	if v, ok := p[13003]; ok && (s.binding.dc || s.binding.scope.pv) {
		m["pv_power"] = v / 1000
	}
	if v, ok := p[13141]; ok && (s.binding.plant || s.binding.scope.soc) {
		m["battery_soc"] = v
	}
	for name, ids := range map[string][2]int{"grid_power": {13149, 13121}, "battery_power": {13150, 13126}} {
		a, aok := p[ids[0]]
		b, bok := p[ids[1]]
		if aok && bok && (s.binding.plant || name == "grid_power" && s.binding.scope.grid || name == "battery_power" && s.binding.scope.battery) {
			m[name] = a/1000 - b/1000
		}
	}
	if len(m) == 0 {
		return
	}
	s.attempts = 0
	s.watch = now.Add(45*time.Second - now.Sub(snap.Measured))
	s.measured = snap.Measured
	s.data = map[string]any{"schema": 1, "measured_at": snap.Measured, "received_at": snap.Received, "metrics": m}
	if s.data != nil && s.status != "partial" {
		s.note("receiving")
	}
	s.status = "partial"
	s.publish()
}
