package cmdHassio

import (
	"encoding/json"
	mqtt "github.com/eclipse/paho.mqtt.golang"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

var liveMapping = regexp.MustCompile("^source-[0-9a-f]{12}$")

func (m *Mqtt) liveConnected(mqtt.Client) { atomic.AddUint32(&m.liveGeneration, 1) }
func (m *Mqtt) LiveGeneration() uint32 {
	if m.client == nil || !m.client.IsConnectionOpen() {
		return 0
	}
	return atomic.LoadUint32(&m.liveGeneration)
}
func liveViewer(payload []byte) string {
	var fields map[string]json.RawMessage
	var viewer string
	if json.Unmarshal(payload, &fields) != nil || len(fields) != 3 || string(fields["schema"]) != "1" || string(fields["action"]) != `"active"` || json.Unmarshal(fields["viewer"], &viewer) != nil || strings.TrimSpace(viewer) == "" {
		return ""
	}
	return viewer
}
func livePath(id string) string { return "GoSungrow/live/v1/" + id + "/" }
func (m *Mqtt) LiveListen(id string, receive func(string)) <-chan bool {
	result := make(chan bool, 1)
	if !liveMapping.MatchString(id) || m.LiveGeneration() == 0 {
		result <- false
		return result
	}
	topic := livePath(id) + "demand"
	t := m.client.Subscribe(topic, 0, func(_ mqtt.Client, msg mqtt.Message) {
		if msg.Retained() || msg.Topic() != topic {
			return
		}
		if viewer := liveViewer(msg.Payload()); viewer != "" {
			receive(viewer)
		}
	})
	go func() {
		sub, ok := t.(*mqtt.SubscribeToken)
		if !ok || !t.WaitTimeout(5*time.Second) || t.Error() != nil {
			result <- false
			return
		}
		qos, ok := sub.Result()[topic]
		result <- ok && qos == 0
	}()
	return result
}
func (m *Mqtt) LiveForget(id string) {
	if liveMapping.MatchString(id) && m.LiveGeneration() != 0 {
		m.client.Unsubscribe(livePath(id) + "demand")
	}
}
func (m *Mqtt) LiveSend(id, kind string, v any) {
	if !liveMapping.MatchString(id) || m.LiveGeneration() == 0 || (kind != "data" && kind != "status") {
		return
	}
	if b, err := json.Marshal(v); err == nil {
		m.client.Publish(livePath(id)+kind, 0, false, b)
	}
}
