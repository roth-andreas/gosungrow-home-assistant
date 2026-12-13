package iSolarCloud

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/api"
)

func liveFixtureKey(t *testing.T) (*rsa.PrivateKey, string) {
	t.Helper()
	t.Setenv("GODEBUG", "rsa1024min=0")
	k, err := rsa.GenerateKey(rand.Reader, 512)
	if err != nil {
		t.Fatal(err)
	}
	return k, base64.RawURLEncoding.EncodeToString(x509.MarshalPKCS1PublicKey(&k.PublicKey))
}
func TestLiveEnvelope(t *testing.T) {
	key, encoded := liveFixtureKey(t)
	pub := livePublicKey(encoded)
	plain := `{"psId":"p_1","sn":"test","msgTime":"20261213140321","dataList":[{"devCode":17,"devType":"14","msgTime":"20261213140321","data":[{"id":"13141","val":"0.022"},{"id":13003,"val":0},{"id":13011,"val":-10},{"id":13150,"val":2},{"id":13150,"val":3}]}]}`
	plain += strings.Repeat(" ", 720-len(plain))
	var raw []byte
	for i := 0; i < len(plain); i += 53 {
		end := i + 53
		if end > len(plain) {
			end = len(plain)
		}
		b, err := rsa.SignPKCS1v15(rand.Reader, key, 0, []byte(plain[i:end]))
		if err != nil {
			t.Fatal(err)
		}
		raw = append(raw, b...)
	}
	if len(raw) != 896 {
		t.Fatal("unexpected block count")
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if string(unpackLive([]byte(enc.EncodeToString(raw)), pub)) != plain {
			t.Fatal("bad decode")
		}
	}
	raw[65] ^= 1
	for _, b := range [][]byte{raw, raw[1:], make([]byte, 129*64)} {
		if unpackLive([]byte(base64.StdEncoding.EncodeToString(b)), pub) != nil {
			t.Fatal("accepted corrupt packet")
		}
	}
	src := LiveSource{device: LiveDevice{Plant: "p_1", Serial: "test", Code: 17}, points: map[int]bool{13141: true, 13003: true, 13011: true, 13150: true}}
	now := time.Date(2026, 12, 13, 14, 3, 31, 0, time.UTC)
	snap, ok := src.measurement([]byte(plain), time.UTC, now)
	if !ok || len(snap.Points) != 3 || snap.Points[13011] != -10 || math.Abs(snap.Points[13141]-2.2) > 1e-8 {
		t.Fatal(snap)
	}
	for _, bad := range []string{"p_1", "test", "17", "14"} {
		if _, ok := src.measurement([]byte(strings.ReplaceAll(plain, bad, "99")), time.UTC, now); ok {
			t.Fatal("foreign device")
		}
	}
	if _, ok := src.measurement([]byte(plain), time.UTC, now.Add(35*time.Second)); ok {
		t.Fatal("expired")
	}
}

type liveTransport func(*http.Request) (*http.Response, error)

func (f liveTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestLiveProtocol(t *testing.T) {
	_, key := liveFixtureKey(t)
	responses := []string{
		`{"is_support_live_data":1,"is_support_second_level":"1","second_level_switch":1,"is_support_second_switch_set":0}`,
		`{"second_data_all_point_list":[{"point_id":13003,"point_name":"Total DC power","point_data_unit":"W","show_unit":"kW","coefficient":1}]}`,
		fmt.Sprintf(`{"code":1,"mqtt_url_list":["wss://api.isolarcloud.eu:18886"],"mqtt_username":"test","mqtt_password":"test","mqtt_rsa_public_key":"%s"}`, key),
		`{"code":1,"topic":"one","subscribe_effective_minute":10,"ps_time_zone":"GMT+1"}`,
		`{"code":"1","topic":"two","subscribe_effective_minute":"5"}`,
		`{"second_level_switch":0}`,
	}
	names := []string{"checkSnSecondLevel", "getSecondDataPoint", "getMqttConfigInfoByAppkey", "reqSecondDataSubscribe", "reqSecondDataSubscribe", "checkSnSecondLevel"}
	i := 0
	sg := NewSunGro("https://gateway.isolarcloud.eu", t.TempDir())
	web := sg.ApiRoot.WithTransport(liveTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.URL.Path != "/v1/commonService/"+names[i] || r.Header.Get("x-random-secret-key") == "" {
			t.Fatal("transport")
		}
		body := `{"result_code":"1","result_msg":"success","req_serial_num":"fixture","result_data":` + responses[i] + "}"
		i++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	}))
	c := LiveClient{web: web, auth: api.RequestCommon{Token: "test", Appkey: DefaultApiAppKey}}
	ctx := context.Background()
	d := LiveDevice{Plant: "p", Key: "d", Serial: "s", UUID: "1", Code: 2}
	src, err := c.Prepare(ctx, d)
	if err != nil {
		t.Fatal(i, err)
	}
	lease, err := src.Subscribe(ctx, nil)
	if err != nil || lease.Expires.Sub(lease.RenewAt) != time.Minute {
		t.Fatal(i, err)
	}
	next, err := src.Subscribe(ctx, &lease)
	if err != nil || next.Topic != "two" || next.Expires.Sub(next.RenewAt) != 30*time.Second {
		t.Fatal(i, err)
	}
	if _, err = c.Prepare(ctx, d); err != ErrLiveUnsupported {
		t.Fatal(err)
	}
	for _, url := range []string{"ws://api.isolarcloud.eu:18886", "wss://api.isolarcloud.eu/mqtt", liveBroker + "?a", liveBroker + "/other", "wss://other:18886"} {
		cfg := src.config
		cfg.URLs = []string{url}
		if cfg.valid() {
			t.Fatal(url)
		}
	}
	for _, topic := range []string{"", "a/+", "a/#", "$share/group/x", "x\x00"} {
		if liveTopic(topic) {
			t.Fatal(topic)
		}
	}
}
