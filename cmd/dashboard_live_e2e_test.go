package cmd

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/roth-andreas/gosungrow-home-assistant/cmdHassio"
	cloud "github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud"
)

// Exercise the same HA websocket operations as the managed card on the
// isolated fixture, without an external cloud account.
func smokeDashboardChannel(t *testing.T, ws *haWSClient, app *cmdHassio.Mqtt, broker mqtt.Client, restart func() *cmdHassio.Mqtt) {
	const prefix = "GoSungrow/live/v1/source-90f6e5f6d7d2/"
	const viewerID = "0123456789abcdef0123456789abcdef"
	const active = `{"schema":1,"action":"active","viewer":"` + viewerID + `"}`
	const status = `{"schema":1,"status":"standard"}`
	demand := make(chan bool, 1)
	const id = "source-90f6e5f6d7d2"
	if !<-app.LiveListen(id, func(viewer string) { demand <- viewer == viewerID }) {
		t.Fatal("missing local subscription")
	}

	const denied = "GoSungrow/live/v1/source-ffffffffffff/data"
	other := make(chan bool, 1)
	waitSelectMQTT(t, broker.Subscribe(denied, 0, func(mqtt.Client, mqtt.Message) { other <- true }))
	defer broker.Unsubscribe(denied)
	waitSelectMQTT(t, broker.Publish(denied, 0, false, "denied fixture"))
	if err := ws.call(map[string]any{"type": "mqtt/subscribe", "topic": prefix + "status", "qos": 0}, nil); err != nil {
		t.Fatal(err)
	}
	subscription := ws.nextID
	publishDemand := func() {
		if err := ws.call(map[string]any{"type": "call_service", "domain": "mqtt", "service": "publish", "service_data": map[string]any{"topic": prefix + "demand", "payload": active, "qos": 0, "retain": false}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	request := func() {
		publishDemand()
		select {
		case valid := <-demand:
			if !valid {
				t.Fatal("invalid demand")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("missing demand")
		}
	}
	request()
	// Core may batch broker subscriptions after acknowledging the WS call.
	done := make(chan struct{})

	go func(app *cmdHassio.Mqtt) {
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				app.LiveSend(id, "status", map[string]any{"schema": 1, "status": "standard"})
			}
		}
	}(app)
	var msg struct {
		ID    int64
		Event struct {
			Topic, Payload string
			Retain         bool
		}
	}
	err := ws.readJSON(&msg)
	close(done)
	if err != nil {
		t.Fatal(err)
	}
	if msg.ID != subscription || msg.Event.Retain || msg.Event.Topic != prefix+"status" || msg.Event.Payload != status {
		t.Fatal("unexpected dashboard response")
	}
	if err := ws.call(map[string]any{"type": "unsubscribe_events", "subscription": subscription}, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-other:
		t.Fatal("foreign target was not denied")
	default:
	}
	request() // heartbeat
	packets := make(chan float64, 101)
	waitSelectMQTT(t, broker.Subscribe(prefix+"data", 0, func(_ mqtt.Client, m mqtt.Message) {
		var payload struct{ Metrics map[string]float64 }
		if m.Retained() || json.Unmarshal(m.Payload(), &payload) != nil {
			packets <- -1
			return
		}
		packets <- payload.Metrics["pv_power"]
	}))
	defer broker.Unsubscribe(prefix + "data")
	session := liveSession{id: id, owner: &dashboardLive{broker: app}, binding: liveBinding{dc: true, plant: true}, blocked: map[string]bool{}}
	now := time.Now()
	session.demand(liveSignal{viewerID, now})
	for i := 1; i <= 100; i++ {
		at := now.Add(time.Duration(i) * time.Millisecond)
		session.accept(cloud.LiveSnapshot{Measured: at, Received: at, Points: map[int]float64{13003: float64(i), 13011: 0, 13149: 0, 13121: 0, 13150: 0, 13126: 0, 13141: 25}}, at)
		select {
		case n := <-packets:
			if n != float64(i)/1000 {
				t.Fatal("incorrect live packet", i)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("missing packet", i)
		}
	}
	session.expire(now.Add(90 * time.Second))
	if session.data != nil || len(session.viewers) != 0 {
		t.Fatal("expired demand still active")
	}
	app.LiveForget(id)
	// Restart the app MQTT client while HA and Recorder remain running.
	app = restart()
	target := haDashboardTarget{PsID: "plant_fixture", PsKey: "device_fixture", DeviceType: 14}
	if dashboardSourceMappingID(target) != id {
		t.Fatal("wrong fixture mapping")
	}
	replies := make(chan string, 4)
	waitSelectMQTT(t, broker.Subscribe(prefix+"status", 0, func(_ mqtt.Client, m mqtt.Message) { replies <- string(m.Payload()) }))
	defer broker.Unsubscribe(prefix + "status")
	command := CmdMqtt{Client: app, runContext: context.Background(), DashboardEnabled: true, LiveDataEnabled: true, dashboardRuntime: &dashboardCoordinator{targets: []haDashboardTarget{target}}}
	runtime, stop := command.startLive()
	defer stop()
	if runtime == nil {
		t.Fatal("live runtime did not restart")
	}
	// No cloud credentials in the fixture. The runtime can respond only with standard.
	runtime.Lock()
	runtime.registry.devices = map[string]liveBinding{id: {device: cloud.LiveDevice{Plant: target.PsID, Key: target.PsKey}}}
	runtime.Unlock()
	select {
	case <-replies:
		t.Fatal("replayed demand after restart")
	case <-time.After(3 * time.Second):
	}
	publishDemand()
	select {
	case reply := <-replies:
		if reply != status {
			t.Fatal("unexpected session after restart")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no reply to fresh demand")
	}
	t.Log("HA MQTT dashboard channel round trip, 100 live packets and ACL passed")
}
