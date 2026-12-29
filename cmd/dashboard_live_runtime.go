package cmd

import (
	"context"
	"log"
	"strconv"
	"sync"
	"time"

	"github.com/roth-andreas/gosungrow-home-assistant/cmdHassio"
	cloud "github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud"
)

type liveBinding struct {
	device cloud.LiveDevice
	dc     bool
	plant  bool
	scope  liveScope
	proof  cloud.LiveInventoryProof
}
type liveRegistry struct {
	client    cloud.LiveClient
	devices   map[string]liveBinding
	discovery *dashboardDiscovery
}
type dashboardLive struct {
	sync.Mutex
	registry liveRegistry
	invalid  bool
	broker   *cmdHassio.Mqtt
	runtime  *dashboardCoordinator
	workers  sync.WaitGroup
}

func (c *CmdMqtt) startLive() (*dashboardLive, func()) {
	if !c.LiveDataEnabled || !c.DashboardEnabled || c.dashboardRuntime == nil {
		return nil, func() {}
	}
	l := &dashboardLive{broker: c.Client, runtime: c.dashboardRuntime}
	ctx, cancel := context.WithCancel(c.runContext)
	l.workers.Add(1)
	go l.run(ctx)
	return l, func() { cancel(); l.workers.Wait() }
}

func (l *dashboardLive) syncCycle(c *CmdMqtt) error {
	if l == nil {
		return c.Cron()
	}
	l.Lock()
	if l.invalid {
		cmds.Api.SunGrow.RequireAuthentication()
		l.invalid = false
	}
	l.Unlock()
	c.liveProof = make(map[string]cloud.LiveInventoryProof)
	err := c.Cron()
	defer func() { c.liveProof = nil }()
	reg := liveRegistry{client: cmds.Api.SunGrow.LiveClient((&cloudDenialLog{command: "mqtt run", operation: cloudLiveCollection}).report), devices: map[string]liveBinding{}, discovery: c.dashboardDiscovery}
	seen := map[string]bool{}
	for _, d := range c.Client.SungrowDevices {
		plant, key := d.PsId.String(), d.PsKey.String()
		id := dashboardSourceMappingID(haDashboardTarget{PsID: plant, PsKey: key})
		if seen[id] {
			delete(reg.devices, id)
			continue
		}
		seen[id] = true
		if plant == "" || key == "" || d.DeviceType.Value() != 14 || d.Sn.String() == "" || d.UUID.Value() <= 0 || d.DeviceCode.Value() <= 0 {
			continue
		}
		var proof cloud.LiveInventoryProof
		if c.treeDiscovery.Denied(plant) && !c.plantTopologies[plant].Complete {
			proof = c.liveProof[plant]
			if err != nil || c.liveProof == nil {
				proof = cloud.LiveInventoryProof{Reason: "sync_failed"}
			} else if proof.Reason == "" {
				proof.Reason = "query_unavailable"
			}
		}
		reg.devices[id] = liveBinding{proof: proof, device: cloud.LiveDevice{Plant: plant, Key: key, Serial: d.Sn.String(), UUID: strconv.FormatInt(d.UUID.Value(), 10), Code: d.DeviceCode.Value()}, plant: cloud.LivePlantCoverage(c.plantTopologies[plant], c.plantInventories[plant], key), dc: cloud.LivePlantDC(c.plantTopologies[plant], c.plantInventories[plant], key)}
	}
	l.Lock()
	if !l.registry.client.SameSession(reg.client) {
		l.invalid = false
	}
	l.registry = reg
	l.Unlock()
	return err
}
func (l *dashboardLive) snapshot() liveRegistry { l.Lock(); defer l.Unlock(); return l.registry }

type liveSignal struct {
	viewer string
	at     time.Time
}

func (l *dashboardLive) run(ctx context.Context) {
	defer l.workers.Done()
	sessions := map[string]*liveSession{}
	skipped := map[string]string{}
	defer func() {
		for _, s := range sessions {
			s.remove()
		}
	}()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		reg := l.snapshot()
		valid := map[string]liveBinding{}
		registered := map[string]bool{}
		l.runtime.mu.RLock()
		for _, target := range l.runtime.targets {
			id := dashboardSourceMappingID(target)
			b, ok := reg.devices[id]
			if ok && (target.DeviceType == 0 || target.DeviceType == 14) && !registered[id] && b.device.Plant == target.PsID && b.device.Key == target.PsKey {
				b.scope = l.runtime.liveScopes[id]
				valid[id] = b
			} else {
				delete(valid, id)
			}
			registered[id] = true
		}
		l.runtime.mu.RUnlock()
		for id := range skipped {
			if !registered[id] {
				delete(skipped, id)
			}
		}
		for id := range registered {
			if _, ok := valid[id]; ok {
				delete(skipped, id)
				continue
			}
			if gateway := reg.client.Gateway(); skipped[id] != gateway {
				log.Printf("Dashboard live target=%s gateway=%s stage=device reason=missing_or_ambiguous_type14_identity", id, gateway)
				skipped[id] = gateway
			}
		}
		for id, s := range sessions {
			if b, ok := valid[id]; !ok || b.device != s.binding.device {
				s.remove()
				delete(sessions, id)
			}
		}
		for id, b := range valid {
			s := sessions[id]
			if s == nil {
				s = &liveSession{id: id, owner: l, binding: b, signals: make(chan liveSignal, 128), blocked: map[string]bool{}, status: "standard"}
				sessions[id] = s
			}
			s.bind(reg, b)
			s.listen()
			s.advance(ctx, time.Now())
		}
	}
}
func (s *liveSession) listen() {
	gen := s.owner.broker.LiveGeneration()
	if s.listening != nil {
		select {
		case ok := <-s.listening:
			s.listening = nil
			if !ok {
				s.generation = 0
				s.listenAfter = time.Now().Add(15 * time.Second)
			}
		default:
			return
		}
	}
	if gen == s.generation || time.Now().Before(s.listenAfter) {
		return
	}
	s.generation = 0
	if gen == 0 {
		return
	}
	queue := s.signals
	s.generation = gen
	s.listening = s.owner.broker.LiveListen(s.id, func(v string) {
		if gen != s.owner.broker.LiveGeneration() {
			return
		}
		select {
		case queue <- liveSignal{v, time.Now()}:
		default:
		}
	})
}
func (s *liveSession) remove() { s.stop("standard"); s.owner.broker.LiveForget(s.id) }

// Replacing a session invalidates all cloud work but preserves the viewer
// deadlines and continuous-use limit. Only rediscovery resets capability.
func (s *liveSession) bind(reg liveRegistry, b liveBinding) {
	changed := !s.client.SameSession(reg.client)
	if !changed && s.binding == b && s.discovery == reg.discovery {
		return
	}
	s.stop("standard")
	if s.discovery != reg.discovery {
		s.unsupported = false
	}
	if changed {
		s.awaitLogin = false
		s.lastDiagnostic = ""
		s.retry = time.Time{}
	}
	s.client, s.binding, s.discovery = reg.client, b, reg.discovery
}
