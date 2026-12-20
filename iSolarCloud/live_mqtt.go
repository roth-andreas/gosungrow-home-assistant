package iSolarCloud

import (
	"context"
	"crypto/rand"

	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/api"
)

var dnsLabel = regexp.MustCompile("^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$")

func allowedLiveHost(host string) bool {
	if len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	for _, gateway := range api.GatewayHosts() {
		_, domain, _ := strings.Cut(gateway, ".")
		if strings.HasSuffix(strings.ToLower(host), "."+domain) {
			return true
		}
	}
	return false
}

func normalizeLiveBroker(addr string) string {
	u, err := url.Parse(addr)
	if err != nil || u.Scheme != "wss" || u.User != nil || strings.ContainsAny(addr, "?#") || !allowedLiveHost(u.Hostname()) {
		return ""
	}
	switch u.EscapedPath() {
	case "", "/", "/mqtt":
	default:
		return ""
	}
	port := 443
	if u.Port() != "" {
		port, err = strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return ""
		}
	}
	// Require a plain DNS authority, without brackets or an empty port.
	if u.Host != u.Hostname() && (u.Port() == "" || u.Host != u.Hostname()+":"+u.Port()) {
		return ""
	}
	return fmt.Sprintf("wss://%s:%d/mqtt", strings.ToLower(u.Hostname()), port)
}

func (c liveConfig) brokerURL() string {
	if selected := normalizeLiveBroker(c.URL); selected != "" {
		return selected
	}
	for _, entry := range c.URLs {
		if selected := normalizeLiveBroker(entry); selected != "" {
			return selected
		}
	}
	return ""
}

func liveTopic(t string) bool {
	return strings.TrimSpace(t) != "" && len(t) <= 65535 && utf8.ValidString(t) && !strings.ContainsAny(t, "+#\x00") && !strings.HasPrefix(t, "$share/")
}

type LiveStream struct {
	client  mqtt.Client
	source  *LiveSource
	packets chan livePacket
	lost    chan struct{}
}
type livePacket struct {
	topic   string
	at      time.Time
	payload []byte
}

func (s *LiveStream) Close()                     { s.client.Disconnect(250) }
func (s *LiveStream) Lost() <-chan struct{}      { return s.lost }
func (s *LiveStream) Packets() <-chan livePacket { return s.packets }
func (s *LiveStream) Decode(p livePacket, l LiveLease) (LiveSnapshot, error) {
	if p.topic != l.Topic || !p.at.Before(l.Expires) {
		return LiveSnapshot{}, liveFailure{"subscription", "obsolete_packet", errLive}
	}
	plain := unpackLive(p.payload, s.source.pub)
	if plain == nil {
		return LiveSnapshot{}, liveFailure{"decoding", "invalid_envelope", errLive}
	}
	return s.source.measurement(plain, l.zone, p.at)
}
func awaitLive(ctx context.Context, t mqtt.Token) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.Done():
		if t.Error() != nil {
			return errLive
		}
		return nil
	}
}
func (s *LiveStream) Switch(ctx context.Context, old, next string) error {
	if !liveTopic(next) {
		return errLive
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if old == next {
		return nil
	}
	t := s.client.Subscribe(next, 0, func(_ mqtt.Client, m mqtt.Message) {
		if m.Retained() || m.Topic() != next || len(m.Payload()) > 2<<20 {
			return
		}
		select {
		case s.packets <- livePacket{next, time.Now(), m.Payload()}:
		default:
		}
	})
	if err := awaitLive(ctx, t); err != nil {
		return err
	}
	if sub, ok := t.(*mqtt.SubscribeToken); ok {
		if qos, found := sub.Result()[next]; !found || qos != 0 {
			return errLive
		}
	}
	if old != "" {
		return awaitLive(ctx, s.client.Unsubscribe(old))
	}
	return nil
}
func (s *LiveSource) Connect(ctx context.Context, lease LiveLease) (*LiveStream, error) {
	if s.broker == "" || s.pub == nil || s.username == "" || s.password == "" {
		return nil, liveFailure{"broker_validation", "no_valid_wss_broker", errLive}
	}
	if ctx.Err() != nil || !time.Now().Before(lease.Expires) || !liveTopic(lease.Topic) {
		return nil, liveFailure{"connection", "inactive_lease", errLive}
	}
	id := make([]byte, 9)
	if _, err := rand.Read(id); err != nil {
		return nil, liveFailure{"connection", "client_id_failed", errLive}
	}

	stream := &LiveStream{source: s, packets: make(chan livePacket, 4), lost: make(chan struct{}, 1)}
	opts := mqtt.NewClientOptions().AddBroker(s.broker).SetClientID(fmt.Sprintf("gs%x", id)).
		SetUsername(s.username).SetPassword(s.password).SetProtocolVersion(4).SetCleanSession(true).
		SetAutoReconnect(false).SetConnectRetry(false).SetConnectTimeout(apiLiveTimeout).
		SetConnectionLostHandler(func(mqtt.Client, error) {
			select {
			case stream.lost <- struct{}{}:
			default:
			}
		})
	stream.client = mqtt.NewClient(opts)
	if err := awaitLive(ctx, stream.client.Connect()); err != nil {
		stream.Close()
		return nil, liveFailure{"connection", "connect_failed", err}
	}
	if err := stream.Switch(ctx, "", lease.Topic); err != nil {
		stream.Close()
		return nil, liveFailure{"subscription", "mqtt_subscribe_failed", err}
	}
	return stream, nil
}

const apiLiveTimeout = 30 * time.Second
