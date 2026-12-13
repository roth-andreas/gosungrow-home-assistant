package iSolarCloud

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	mqtt "github.com/eclipse/paho.mqtt.golang"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

const liveBroker = "wss://api.isolarcloud.eu:18886/mqtt"

func (c liveConfig) valid() bool {
	if c.Code != "1" || strings.TrimSpace(c.Username) == "" || c.Password == "" || livePublicKey(c.Key) == nil {
		return false
	}
	for _, addr := range append(c.URLs, c.URL) {
		u, err := url.Parse(addr)
		if err == nil && u.Scheme == "wss" && strings.EqualFold(u.Host, "api.isolarcloud.eu:18886") && u.User == nil && u.RawQuery == "" && !u.ForceQuery && !strings.Contains(addr, "#") && (u.EscapedPath() == "" || u.EscapedPath() == "/" || u.EscapedPath() == "/mqtt") {
			return true
		}
	}
	return false
}
func liveTopic(t string) bool {
	return strings.TrimSpace(t) != "" && len(t) <= 65535 && utf8.ValidString(t) && !strings.ContainsAny(t, "+#\x00") && !strings.HasPrefix(t, "$share/")
}

type LiveStream struct {
	client  mqtt.Client
	source  *LiveSource
	pub     *rsa.PublicKey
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
func (s *LiveStream) Decode(p livePacket, l LiveLease) (LiveSnapshot, bool) {
	if p.topic != l.Topic || !p.at.Before(l.Expires) {
		return LiveSnapshot{}, false
	}
	return s.source.measurement(unpackLive(p.payload, s.pub), l.zone, p.at)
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
	if ctx.Err() != nil || !time.Now().Before(lease.Expires) || !liveTopic(lease.Topic) {
		return nil, errLive
	}
	id := make([]byte, 9)
	if _, err := rand.Read(id); err != nil {
		return nil, errLive
	}
	cfg := s.config
	stream := &LiveStream{source: s, pub: livePublicKey(cfg.Key), packets: make(chan livePacket, 4), lost: make(chan struct{}, 1)}
	opts := mqtt.NewClientOptions().AddBroker(liveBroker).SetClientID(fmt.Sprintf("gs%x", id)).
		SetUsername(cfg.Username).SetPassword(cfg.Password).SetProtocolVersion(4).SetCleanSession(true).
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
		return nil, err
	}
	if err := stream.Switch(ctx, "", lease.Topic); err != nil {
		stream.Close()
		return nil, err
	}
	return stream, nil
}

const apiLiveTimeout = 30 * time.Second
