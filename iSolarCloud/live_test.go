package iSolarCloud

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/AppService/getDeviceList"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/AppService/queryDeviceList"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/api"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/api/GoStruct/valueTypes"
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
	snap, err := src.measurement([]byte(plain), time.UTC, now)
	if err != nil || len(snap.Points) != 3 || snap.Points[13011] != -10 || math.Abs(snap.Points[13141]-2.2) > 1e-8 {
		t.Fatal(snap)
	}
	for _, bad := range []string{"p_1", "test", "17", "14"} {
		if _, err := src.measurement([]byte(strings.ReplaceAll(plain, bad, "99")), time.UTC, now); err == nil {
			t.Fatal("foreign device")
		}
	}
	if _, err := src.measurement([]byte(plain), time.UTC, now.Add(35*time.Second)); err == nil {
		t.Fatal("expired")
	}
}

type liveTransport func(*http.Request) (*http.Response, error)

func (f liveTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestLiveLeaseDiagnostics(t *testing.T) {
	start := time.Now()
	for _, tc := range []struct{ body, reason, detail string }{
		{`{}`, "invalid_code", "code=missing"},
		{`{"code":"private\\nforged"}`, "invalid_code", "code=malformed"},
		{`{"code":1,"subscribe_effective_minute":0}`, "invalid_duration", "minute=number:0"},
		{`{"code":1,"subscribe_effective_minute":1234567890123456789}`, "invalid_duration", "minute=number:oversized"},
		{`{"code":1,"subscribe_effective_minute":"private"}`, "invalid_duration", "minute=malformed"},
		{`{"code":1,"subscribe_effective_minute":10}`, "invalid_topic", "topic=missing"},
		{`{"code":1,"subscribe_effective_minute":10,"topic":true}`, "invalid_topic", "topic=malformed"},
		{`{"code":1,"subscribe_effective_minute":10,"topic":"private/#"}`, "invalid_topic", "topic=invalid"},
		{`{"code":1,"subscribe_effective_minute":10,"topic":"private","ps_time_zone":"private"}`, "invalid_zone", "topic=valid"},
		{`{"code":1,"subscribe_effective_minute":1,"topic":"private"}`, "expired_lease", "topic=valid"},
	} {
		var r subscriptionResult
		if err := json.Unmarshal([]byte(tc.body), &r); err != nil {
			t.Fatal(err)
		}
		lease, info, reason := r.lease(start, start.Add(time.Minute), time.UTC)
		if reason != tc.reason || !strings.Contains(info, tc.detail) || strings.Contains(info, "private") || strings.ContainsAny(info, "\r\n") || !lease.Expires.IsZero() {
			t.Errorf("%s: %s %s", tc.reason, reason, info)
		}
	}
}

func TestLiveProtocol(t *testing.T) {
	for _, gateway := range api.GatewayHosts() {
		t.Run(gateway, func(t *testing.T) { testLiveGateway(t, gateway, `,"second_level_switch":1`, "1", false) })
	}
}
func TestLiveDiagnosticSwitch(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"0", "0"}, {`"0"`, "0"}, {"", "missing"}, {"null", "missing"}, {`{"private":true}`, "other"}, {`"private"`, "other"},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			field := ""
			if tc.raw != "" {
				field = `,"second_level_switch":` + tc.raw
			}
			testLiveGateway(t, "gateway.isolarcloud.eu", field, tc.want, false)
		})
	}
	t.Run("denied", func(t *testing.T) {
		testLiveGateway(t, "gateway.isolarcloud.eu", `,"second_level_switch":0`, "0", true)
	})
}

func testLiveGateway(t *testing.T, gateway, field, want string, denied bool) {
	_, key := liveFixtureKey(t)
	responses := []string{
		`{"is_support_live_data":1,"is_support_second_level":"1","is_support_second_switch_set":0` + field + "}",
		`{"second_data_all_point_list":[{"point_id":13003,"point_name":"Total DC power","point_data_unit":"W","show_unit":"kW","coefficient":1}]}`,
		fmt.Sprintf(`{"code":1,"mqtt_url_list":["wss://api.isolarcloud.eu:18886"],"mqtt_username":"test","mqtt_password":"test","mqtt_rsa_public_key":"%s"}`, key),
		`{"code":1,"topic":"one","subscribe_effective_minute":10,"ps_time_zone":"GMT+1"}`,
		`{"code":"1","topic":"two","subscribe_effective_minute":"5"}`,
	}
	names := []string{"checkSnSecondLevel", "getSecondDataPoint", "getMqttConfigInfoByAppkey", "reqSecondDataSubscribe", "reqSecondDataSubscribe"}
	i := 0
	sg := NewSunGro("https://"+gateway, t.TempDir())
	sg.ApiRoot = sg.ApiRoot.WithTransport(liveTransport(func(r *http.Request) (*http.Response, error) {
		if i >= len(names) || r.URL.Host != gateway || r.Method != "POST" || r.URL.Path != "/v1/commonService/"+names[i] || r.Header.Get("x-random-secret-key") == "" {
			t.Fatal("transport")
		}
		if denied && i == 3 {
			i++
			return &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		body := `{"result_code":"1","result_msg":"success","req_serial_num":"fixture","result_data":` + responses[i] + "}"
		i++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	}))
	sg.NeedLogin = false
	sg.Auth.Response.ResultData.Token = valueTypes.SetStringValue("test")
	sg.Auth.Request.RequestCommon.Appkey = "fixture-key"
	c := sg.LiveClient(nil)
	if c.Gateway() != gateway || c.auth.Token != "test" || c.auth.Appkey != "fixture-key" {
		t.Fatal("session mismatch")
	}
	ctx := context.Background()
	d := LiveDevice{Plant: "p", Key: "d", Serial: "s", UUID: "1", Code: 2}
	reports := 0
	src, err := c.Prepare(ctx, d, func(live, second, sw string) {
		reports++
		if live != "1" || second != "1" || sw != want {
			t.Fatalf("flags %q %q %q", live, second, sw)
		}
	})
	if reports != 1 {
		t.Fatal(reports)
	}
	if err != nil {
		t.Fatal(i, err)
	}
	if src.closed != (want == "0") {
		t.Fatal("wrong activation decision")
	}
	if src.broker != "wss://api.isolarcloud.eu:18886/mqtt" {
		t.Fatal("shared broker not selected")
	}
	var logs []string
	report := func(line string) { logs = append(logs, line) }
	lease, err := src.Subscribe(ctx, nil, report)
	if len(logs) != 1 || !strings.Contains(logs[0], "service=reqSecondDataSubscribe device_type=14 point_device_type=14 is_renew=0 sn=string uuid=string device_code=number") {
		t.Fatal(logs)
	}
	if denied {
		stage, reason := LiveFailureDetails(err)
		if !strings.Contains(logs[0], "code=unavailable") || i != 4 || !errors.Is(err, ErrLiveUnsupported) || stage != "subscription" || reason != "access_denied" {
			t.Fatal(i, err)
		}
		return
	}
	if err != nil || lease.Expires.Sub(lease.RenewAt) != time.Minute {
		t.Fatal(i, err)
	}
	if !strings.Contains(logs[0], "code=number:1 subscribe_effective_minute=number:10 topic=valid") {
		t.Fatal(logs)
	}
	next, err := src.Subscribe(ctx, &lease, report)
	if len(logs) != 2 || !strings.Contains(logs[1], "reason=accepted") || !strings.Contains(logs[1], "is_renew=1") || !strings.Contains(logs[1], "code=string:1 subscribe_effective_minute=string:5 topic=valid") {
		t.Fatal(logs)
	}
	if err != nil || next.Topic != "two" || next.Expires.Sub(next.RenewAt) != 30*time.Second {
		t.Fatal(i, err)
	}
	responses = append(responses, `{"code":0,"topic":"private","subscribe_effective_minute":10}`)
	names = append(names, "reqSecondDataSubscribe")
	before := next
	if _, err = src.Subscribe(ctx, &next, report); err == nil || next != before || len(logs) != 3 || !strings.Contains(logs[2], "reason=invalid_code") || strings.Contains(logs[2], "private") {
		t.Fatal(logs)
	}
	for _, tc := range []struct{ body, flags string }{
		{`{"is_support_live_data":1}`, "1 missing missing"},
		{`{"is_support_second_level":1}`, "missing 1 missing"},
		{`{"is_support_live_data":0,"is_support_second_level":1}`, "0 1 missing"},
		{`{"is_support_live_data":1,"is_support_second_level":"0"}`, "1 0 missing"},
	} {
		responses = append(responses, tc.body)
		names = append(names, "checkSnSecondLevel")
		var flags string
		_, err = c.Prepare(ctx, d, func(a, b, sw string) { flags = fmt.Sprint(a, " ", b, " ", sw) })
		if !errors.Is(err, ErrLiveUnsupported) || flags != tc.flags || i != len(names) {
			t.Fatal(flags, err, i)
		}
	}
	for _, topic := range []string{"", "a/+", "a/#", "$share/group/x", "x\x00"} {
		if liveTopic(topic) {
			t.Fatal(topic)
		}
	}
}

func TestLiveBrokerSelection(t *testing.T) {
	for raw, want := range map[string]string{
		"wss://API.ISOLARCLOUD.EU:18886":            "wss://api.isolarcloud.eu:18886/mqtt",
		"wss://mqtt.isolarcloud.in/":                "wss://mqtt.isolarcloud.in:443/mqtt",
		"wss://mqtt.isolarcloud.com.hk:1/mqtt":      "wss://mqtt.isolarcloud.com.hk:1/mqtt",
		"wss://region.iot.isolarcloud.com.cn:65535": "wss://region.iot.isolarcloud.com.cn:65535/mqtt",
		"wss://mqtt.isolarcloud.com:443":            "wss://mqtt.isolarcloud.com:443/mqtt",
	} {
		cfg := liveConfig{URL: raw, URLs: []string{"wss://fallback.isolarcloud.eu"}}
		if cfg.brokerURL() != want {
			t.Errorf("primary %q", raw)
		}
		cfg.URL = "wss://bad.example"
		cfg.URLs = append([]string{"tcp://mqtt.isolarcloud.com:18889", raw}, cfg.URLs...)
		if cfg.brokerURL() != want {
			t.Errorf("fallback %q", raw)
		}
	}
	for _, raw := range []string{"", "wss://isolarcloud.eu", "wss://.isolarcloud.eu", "wss://a..isolarcloud.eu", "wss://-a.isolarcloud.eu", "wss://badisolarcloud.eu", "wss://api.isolarcloud.eu.example.org", "wss://192.0.2.1", "ws://api.isolarcloud.eu", "wss://user@api.isolarcloud.eu", "wss://api.isolarcloud.eu?", "wss://api.isolarcloud.eu#", "wss://api.isolarcloud.eu/%6dqtt", "wss://api.isolarcloud.eu/private", "wss://api.isolarcloud.eu:", "wss://api.isolarcloud.eu:0", "wss://api.isolarcloud.eu:abc", "wss://api.isolarcloud.eu:65536", "wss://[api.isolarcloud.eu]"} {
		if normalizeLiveBroker(raw) != "" {
			t.Errorf("accepted %q", raw)
		}
	}
}
func TestLiveBrokerFailureIsNotDeviceDenial(t *testing.T) {
	_, key := liveFixtureKey(t)
	cfg := liveConfig{Code: "1", Username: "fixture", Password: "private-password", Key: key, URL: "wss://private.example"}
	var source LiveSource
	err := source.configureBroker(cfg)
	stage, reason := LiveFailureDetails(err)
	if stage != "broker_validation" || reason != "no_valid_wss_broker" || errors.Is(err, ErrLiveUnsupported) || strings.Contains(err.Error(), "private") || source.broker != "" {
		t.Fatal("unsafe broker error")
	}
}
func TestLiveGatewayReplacement(t *testing.T) {
	sg := NewSunGro(DefaultHost, t.TempDir())
	sg.Auth.Response.ResultData.Token = valueTypes.SetStringValue("same-token")
	sg.NeedLogin = false
	first := sg.LiveClient(nil)
	if !first.Available() {
		t.Fatal("default unavailable")
	}
	sg.ApiRoot.SetUrl("https://gateway.isolarcloud.in")
	second := sg.LiveClient(nil)
	if first.SameSession(second) || first.web.ServerUrl.String() != DefaultHost || second.Gateway() != "gateway.isolarcloud.in" {
		t.Fatal("gateway change missed")
	}
	sg.ApiRoot.SetUrl("https://private.example")
	if c := sg.LiveClient(nil); c.Available() || c.Gateway() != "custom" {
		t.Fatal("custom gateway eligible")
	}
}
func TestLiveAutomaticGateway(t *testing.T) {
	sg, auth, _ := recoveryClient(t, recoveryTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "gateway.isolarcloud.com" {
			return nil, errors.New("synthetic gateway timeout")
		}
		if strings.HasSuffix(r.URL.Path, "/login") {
			return recoveryResponse(recoveryLoginResponse("promoted")), nil
		}
		return recoveryResponse(`{"req_serial_num":"fixture","result_code":"1","result_msg":"success","result_data":[]}`), nil
	}))
	sg.ApiRoot.SetUrl(DefaultHost)
	if err := sg.AuthenticateSession(auth, false, nil); err != nil {
		t.Fatal(err)
	}
	c := sg.LiveClient(nil)
	if c.Gateway() != "gateway.isolarcloud.com" || c.auth.Token != "promoted" || c.auth.Appkey != sg.GetAppKey() {
		t.Fatal("did not inherit selected REST session")
	}
	if err := sg.AuthenticateSession(auth, true, nil); err != nil {
		t.Fatal(err)
	}
	if c.SameSession(sg.LiveClient(nil)) {
		t.Fatal("same token concealed new session")
	}
}

func TestLiveDenialDiagnostics(t *testing.T) {
	for _, trace := range []string{"", "1"} {
		t.Setenv("GOSUNGROW_TRACE_HTTP", trace)
		sg := NewSunGro(DefaultHost, t.TempDir())
		sg.NeedLogin = false
		sg.Auth.Response.ResultData.Token = valueTypes.SetStringValue("private-token")
		sg.ApiRoot = sg.ApiRoot.WithTransport(liveTransport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 403, Body: io.NopCloser(strings.NewReader("private-body")), Request: r}, nil
		}))
		count := 0
		c := sg.LiveClient(func(e api.ForbiddenResponse) {
			count++
			if e.Gateway != "augateway.isolarcloud.com" || strings.Contains(fmt.Sprint(e), "private") {
				t.Fatal("unsafe denial")
			}
		})
		_, err := c.Prepare(context.Background(), LiveDevice{UUID: "private-id"}, nil)
		stage, reason := LiveFailureDetails(err)
		if !errors.Is(err, ErrLiveUnsupported) || stage != "support" || reason != "access_denied" || count != 1 || sg.NeedLogin || sg.Error != nil {
			t.Fatal("denial changed session or missing diagnosis")
		}
	}
}

func TestLiveIndependentInventory(t *testing.T) {
	const hybrid = `{"ps_id":"p_1","ps_key":"k_1","device_type":14,"point_data":[{"point_id":13003},{"point_id":13011},{"point_id":"p13141"},{"point_id":13149},{"point_id":13121},{"point_id":13150},{"point_id":13126}]}`
	const adapter = `{"ps_id":"p_1","ps_key":"k_2","device_type":22}`
	both := hybrid + "," + adapter
	verify := func(discovery, query string) LiveInventoryProof {
		t.Helper()
		var devices getDeviceList.Devices
		var rows []queryDeviceList.Device
		if err := json.Unmarshal([]byte("["+discovery+"]"), &devices); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte("["+query+"]"), &rows); err != nil {
			t.Fatal(err)
		}
		return VerifyLiveInventory("p_1", BuildPlantInventories(devices, nil)["p_1"], devices, rows)
	}
	for _, raw := range []string{hybrid, both} {
		if got := verify(raw, raw); !got.AC || !got.PV || !got.Grid || !got.Battery || !got.SOC {
			t.Fatalf("%+v", got)
		}
	}
	if got := verify(both, strings.Replace(both, "13149", "13007", 1)); got.Grid || !got.PV || !got.Battery || !got.SOC {
		t.Fatal(got)
	}
	multi := strings.Replace(both, ":22", ":14", 1)
	for _, tc := range [][2]string{{both, hybrid}, {hybrid, both}, {both, hybrid + "," + hybrid}, {multi, multi}, {hybrid + "," + hybrid, hybrid}, {both, strings.Replace(both, "p_1", "p_2", 1)}, {both, strings.Replace(both, "k_1", "k_3", 1)}, {both, ""}} {
		if got := verify(tc[0], tc[1]); got.PV || got.Grid || got.SOC || got.Battery || got.Reason == "" {
			t.Fatal(got)
		}
	}
}

func TestLiveActivation(t *testing.T) {
	const (
		support  = `{"is_support_live_data":1,"live_data_remote_control_status":"1"}`
		allowed  = `{"overFlag":"0"}`
		closed   = `{"secondCount":1,"opened":0,"closed":"1","operationCount":0,"noSecondCount":0}`
		pending  = `{"secondCount":"1","opened":0,"closed":0,"operationCount":1,"noSecondCount":0}`
		open     = `{"secondCount":1,"opened":"1","closed":0,"operationCount":0,"noSecondCount":0}`
		accepted = `{"code":"1"}`
	)
	for _, tc := range []struct {
		name           string
		replies        []string
		wantSwitch, ok bool
	}{
		{"closed", []string{support, allowed, closed, accepted, pending, open}, true, true},
		{"already_open", []string{support, allowed, open}, false, true},
		{"pending", []string{support, allowed, pending, open}, false, true},
		{"remote_disabled", []string{`{"is_support_live_data":1,"live_data_remote_control_status":0}`}, false, false},
		{"restricted", []string{support, `{"overFlag":1}`}, false, false},
		{"bad_counts", []string{support, allowed, `{"secondCount":1,"opened":1,"closed":1,"operationCount":0,"noSecondCount":0}`}, false, false},
		{"denied", []string{support, allowed, closed, `{"code":6}`}, true, false},
		{"cancel", []string{support, allowed, closed, accepted}, true, false},
		{"timeout", []string{support, allowed, pending}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sg := NewSunGro("https://gateway.isolarcloud.eu", t.TempDir())
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls, switches := 0, 0
			replies := tc.replies
			sg.ApiRoot = sg.ApiRoot.WithTransport(liveTransport(func(r *http.Request) (*http.Response, error) {
				if calls >= len(replies) {
					t.Fatal("unexpected call", r.URL.Path)
				}
				path := "/v1/devService/secondLevelData/getVariousCount"
				switch calls {
				case 0:
					path = "/v1/commonService/checkSnSecondLevel"
				case 1:
					path = "/v1/devService/secondLevelData/getOverTimeFlagByuuidsOrPsId"
				case 3:
					if tc.wantSwitch {
						path = "/v1/devService/secondLevelData/switchLiveData"
						switches++
					}
				}
				if r.Method != "POST" || r.URL.Path != path || r.Header.Get("x-random-secret-key") == "" {
					t.Fatal(r.URL.Path)
				}
				body := `{"result_code":"1","result_msg":"success","req_serial_num":"fixture","result_data":` + replies[calls] + "}"
				calls++
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			}))
			sg.NeedLogin = false
			sg.Auth.Response.ResultData.Token = valueTypes.SetStringValue("test")
			sg.Auth.Request.RequestCommon.Appkey = "fixture-key"
			source := LiveSource{closed: true, device: LiveDevice{Plant: "plant_001"}, client: sg.LiveClient(nil)}
			session := new(LiveActivation)
			run := func() error {
				return source.activate(ctx, session, func(string) {}, func(ctx context.Context) error {
					if tc.name == "cancel" {
						cancel()
					}
					if tc.name == "timeout" {
						return context.DeadlineExceeded
					}
					return ctx.Err()
				})
			}
			err := run()
			if (err == nil) != tc.ok || calls != len(replies) || (switches == 1) != tc.wantSwitch {
				t.Fatalf("calls=%d switches=%d err=%v", calls, switches, err)
			}
			if tc.name == "denied" {
				calls = 0
				replies = []string{support, allowed, closed}
				if run() == nil || calls != 3 || switches != 1 {
					t.Fatal("repeat activation")
				}
			}
		})
	}
}

func TestLiveSnapshotTiming(t *testing.T) {
	zone := time.FixedZone("plant", 3600)
	parse := func(s string) time.Time {
		v, err := time.ParseInLocation("15:04:05.000", s, zone)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, tc := range [][2]string{{"09:47:47.928", "09:47:53.000"}, {"10:07:34.736", "10:07:43.000"}, {"10:12:50.000", "10:12:53.000"}, {"10:12:50.001", "10:13:03.000"}} {
		if !snapshotDue(parse(tc[0]), time.Now()).Equal(parse(tc[1])) {
			t.Fatal(tc)
		}
	}
	now := time.Date(2026, 1, 1, 0, 0, 15, 0, zone)
	if snapshotDue(time.Time{}, now) != now {
		t.Fatal("warm start delayed")
	}
	src := LiveSource{device: LiveDevice{Serial: "sn", UUID: "42", Code: 1}}
	r := src.snapshotRequest(now)
	if r.Start != "20251231235945" || r.End != "20260101000015" || r.Service != "getHisSecondData" || r.UUID != "42" || r.DeviceType != 14 || r.Serial != "sn" || r.DeviceCode != 1 {
		t.Fatal(r)
	}
}

func TestLiveSnapshotSelection(t *testing.T) {
	now := time.Date(2026, 12, 30, 10, 7, 45, 0, time.UTC)
	src := LiveSource{device: LiveDevice{Plant: "plant_1", Serial: "sn", UUID: "42", Code: 1}, points: map[int]bool{13141: true, 13149: true}}
	row := `{"msgTime":20261230100740,"dataList":[{"devType":"14","devCode":1,"data":[{"id":"13141","val":"0.21"},{"id":13149,"val":1}]}]}`
	get := func(request time.Time, values ...string) LiveSnapshot {
		var rows []json.RawMessage
		for _, v := range values {
			rows = append(rows, json.RawMessage(v))
		}
		return src.newestHistory(rows, time.UTC, request, now, func(p map[int]float64) bool { return len(p) == 2 })
	}
	for _, bad := range []string{
		strings.Replace(row, "100740", "100746", 1), strings.Replace(row, "100740", "100729", 1),
		strings.Replace(row, "13149", "13003", 1), strings.Replace(row, "14\"", "22\"", 1),
		strings.Replace(row, `"devCode":1`, `"devCode":2`, 1),
		strings.Replace(row, `"devCode":1`, `"msgTime":"20261230100739"`, 1),
		`{"psId":"other",` + row[1:], `{"sn":"other",` + row[1:], `{"uuid":"43",` + row[1:],
	} {
		if !get(time.Time{}, bad).Measured.IsZero() {
			t.Fatal("accepted", bad)
		}
	}
	if !get(now.Add(-time.Second), row).Measured.IsZero() {
		t.Fatal("previous activation")
	}
	older := strings.Replace(row, "100740", "100730", 1)
	if get(time.Time{}, older).Measured.IsZero() {
		t.Fatal("15s boundary")
	}
	got := get(now.Add(-6*time.Second), row, older)
	if got.Points[13141] != 21 || got.Points[13149] != 1 || got.Measured.Second() != 40 {
		t.Fatal(got)
	}
}

func TestLiveSnapshotBounded(t *testing.T) {
	sg := NewSunGro("https://gateway.isolarcloud.eu", t.TempDir())
	calls := 0
	sg.ApiRoot = sg.ApiRoot.WithTransport(liveTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || r.URL.Path != "/v1/commonService/getHisSecondData" || r.Header.Get("x-random-secret-key") == "" {
			t.Error("wrong request")
		}
		body := `{"result_code":"1","result_msg":"success","req_serial_num":"fixture","result_data":{"code":"1","second_data_list":[]}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	}))
	sg.NeedLogin = false
	sg.Auth.Response.ResultData.Token = valueTypes.SetStringValue("test")
	sg.Auth.Request.RequestCommon.Appkey = "fixture-key"
	src := LiveSource{client: sg.LiveClient(nil)}
	session := new(LiveActivation)
	lease := LiveLease{zone: time.UTC, Expires: time.Now().Add(time.Minute)}
	start := time.Now()
	if _, why := src.Bootstrap(context.Background(), lease, session, func(map[int]float64) bool { return true }); why != "no_fresh_data" || calls != 3 || time.Since(start) < 4*time.Second {
		t.Fatal(calls, why)
	}
	if _, why := src.Bootstrap(context.Background(), lease, session, func(map[int]float64) bool { return true }); why != "skipped" || calls != 3 {
		t.Fatal("repeated snapshot")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	src.Bootstrap(ctx, lease, new(LiveActivation), nil)
	if calls != 3 {
		t.Fatal("late request")
	}
}
