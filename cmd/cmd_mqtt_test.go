package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/AppService/getPsDetail"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/roth-andreas/gosungrow-home-assistant/cmdHassio"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/AppService/getDeviceList"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/AppService/login"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/WebAppService/getDevicePointAttrs"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/WebIscmAppService/getPsTreeMenu"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/api"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/api/GoStruct"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/api/GoStruct/valueTypes"
)

type mqttRecoveryTransport func(*http.Request) (*http.Response, error)

func (f mqttRecoveryTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type mqttRecoveryFixture struct {
	command                                      *CmdMqtt
	denialOutput                                 bytes.Buffer
	denyRequest                                  func(*http.Request) bool
	resultData                                   func(string, string) string
	broker                                       *pvTestTransport
	requests                                     []string
	loginCalls, collectionCalls, configWrites    int
	remoteDown, dnsDown, loginFailed, fatalQuery bool
	tokenFailures                                int
	remoteQueryFailures                          int
	fixedToken, loginHost                        string
	clock                                        time.Time
}

func newMQTTRecoveryFixture(t *testing.T) *mqttRecoveryFixture {
	t.Helper()
	oldAPI, oldWriter := cmds.Api, apiWriteConfig
	t.Cleanup(func() { cmds.Api = oldAPI; apiWriteConfig = oldWriter })
	f := &mqttRecoveryFixture{clock: time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC), broker: &pvTestTransport{}}
	f.command = pvCommand(t, f.broker)
	f.command.log.SetLogLevel("error")
	f.command.endpoints["queryDeviceList"] = MqttEndPoint{Include: []string{"virtual.100.pv_power"}}
	f.command.optionSleepDelay, f.command.optionFetchSchedule = 0, -time.Second
	f.command.now = func() time.Time { return f.clock }
	f.command.Client.SungrowDevices = nil
	rows, tree := []string{}, []string{}
	for i := 1; i <= 9; i++ {
		key := fmt.Sprintf("100_55_1_%d", i)
		f.command.Client.SungrowDevices = append(f.command.Client.SungrowDevices, testDeviceListDevice("100", key, 55))
		rows = append(rows, fmt.Sprintf(`{"ps_id":"100","ps_key":%q,"device_type":55,"uuid":%d,"point_data":[{"point_id":"p24","point_name":"Active Power","value":0.2,"unit":"kW","time_stamp":"2026-10-05 12:00:00"}]}`, key, i))
		tree = append(tree, fmt.Sprintf(`{"ps_id":"100","ps_key":%q,"device_type":55,"uuid":%d,"up_uuid":0}`, key, i))
	}
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "token.json")
	sg := iSolarCloud.NewSunGro("https://gateway.isolarcloud.eu", dir)
	sg.ApiRoot = sg.ApiRoot.WithTransport(mqttRecoveryTransport(func(r *http.Request) (*http.Response, error) {
		f.requests = append(f.requests, r.URL.Host+r.URL.Path)
		if f.denyRequest != nil && f.denyRequest(r) {
			response := mqttFixtureResponse("PRIVATE-BODY")
			response.StatusCode, response.Status = http.StatusForbidden, "403 gateway timeout PRIVATE-REASON"
			response.Header.Set("X-Request-ID", "PRIVATE-REQUEST-ID")
			return response, nil
		}
		isLogin := strings.HasSuffix(r.URL.Path, "/login")
		if isLogin {
			f.loginCalls++
		}
		if strings.HasSuffix(r.URL.Path, "/queryDeviceList") {
			f.collectionCalls++
		}
		if f.dnsDown {
			return nil, errors.New("lookup EU on 127.0.0.11:53: no such host")
		}
		if f.remoteDown || (isLogin && (f.loginFailed || (f.loginHost != "" && r.URL.Host != f.loginHost))) {
			if r.URL.Host == "gateway.isolarcloud.com.cn" {
				return nil, errors.New("lookup CN on 127.0.0.11:53: no such host")
			}
			return nil, errors.New("synthetic gateway timeout")
		}
		result := `{}`
		switch {
		case isLogin:
			token := fmt.Sprintf("fresh_%d", f.loginCalls)
			if f.fixedToken != "" {
				token = f.fixedToken
			}
			result = fmt.Sprintf(`{"token":%q,"user_id":"1","login_state":"1","loginLastDate":%q}`, token, time.Now().Format("2006-01-02 15:04:05"))
		case strings.HasSuffix(r.URL.Path, "/getUserList"):
			result = `[]`
		case strings.HasSuffix(r.URL.Path, "/getPsList"):
			result = `{"pageList":[{"ps_id":"100"}]}`
		case strings.HasSuffix(r.URL.Path, "/getDeviceList"):
			result = `{"pageList":[` + strings.Join(rows, ",") + `]}`
		case strings.HasSuffix(r.URL.Path, "/getPsTreeMenu"):
			result = `{"list":[` + strings.Join(tree, ",") + `]}`
		case strings.HasSuffix(r.URL.Path, "/getDevicePointAttrs"):
			result = `[]`
		case strings.HasSuffix(r.URL.Path, "/getPsDetailWithPsType"):
		case strings.HasSuffix(r.URL.Path, "/queryDeviceList"):
			if f.remoteQueryFailures > 0 {
				f.remoteQueryFailures--
				return nil, errors.New("synthetic gateway timeout")
			}
			if f.fatalQuery {
				return nil, errors.New("synthetic malformed request")
			}
			if f.tokenFailures != 0 {
				if f.tokenFailures > 0 {
					f.tokenFailures--
				}
				return mqttFixtureResponse(`{"req_serial_num":"synthetic","result_code":"E00003","result_msg":"er_token_login_invalid","result_data":{}}`), nil
			}
			result = `{"pageList":[` + strings.Join(rows, ",") + `]}`
		default:
			t.Errorf("unexpected API path %s", r.URL.Path)
		}
		if f.resultData != nil {
			result = f.resultData(filepath.Base(r.URL.Path), result)
		}
		return mqttFixtureResponse(`{"req_serial_num":"synthetic","result_code":"1","result_msg":"success","result_data":` + result + `}`), nil
	}))
	denials := &cloudDenialLog{command: "GoSungrow mqtt run", operation: cloudLogin, output: &f.denialOutput}
	sg.ApiRoot = sg.ApiRoot.WithForbiddenResponseHandler(denials.report)
	if err := sg.Init(); err != nil {
		t.Fatal(err)
	}
	sg.AuthDetails = &login.SunGrowAuth{TokenPath: func() string { return tokenPath }}
	cmds.Api = &CmdApi{SunGrow: sg, Url: sg.ApiRoot.ServerUrl.String(), AppKey: iSolarCloud.DefaultApiAppKey, Username: "synthetic", Password: "synthetic-secret", cloudDenials: denials}
	apiWriteConfig = func() error { f.configWrites++; return nil }
	if err := cmds.Api.ApiLogin(false); err != nil {
		t.Fatal(err)
	}
	return f
}
func mqttFixtureResponse(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func TestMQTTCyclesRecoverFailedLoginSequenceWithoutRestart(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	c := f.command
	if err := c.Cron(); err != nil {
		t.Fatal(err)
	}
	beforeRefresh, published := c.Client.LastRefresh, len(f.broker.publications)
	if published == 0 {
		t.Fatal("fixture did not publish retained MQTT state")
	}
	f.remoteDown = true
	for cycle := 0; cycle < 3; cycle++ {
		before := len(f.requests)
		f.clock = f.clock.Add(time.Minute)
		if err := c.Cron(); err != nil {
			t.Fatal(err)
		}
		if len(f.requests) <= before || !cmds.Api.SunGrow.NeedLogin {
			t.Fatal("recoverable failure became a sticky no-network cycle")
		}
		if c.Client.LastRefresh != beforeRefresh || len(f.broker.publications) != published {
			t.Fatal("failed cycle changed refresh time or retained publications")
		}
	}
	f.remoteDown = false
	start := len(f.requests)
	f.clock = f.clock.Add(time.Minute)
	if err := c.Cron(); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(f.requests[start], "gateway.isolarcloud.eu/v1/userService/login") {
		t.Fatalf("recovery started at wrong gateway: %s", f.requests[start])
	}
	if cmds.Api.SunGrow.NeedLogin || c.rediscoveryPending || c.Client.LastRefresh == beforeRefresh || len(f.broker.publications) <= published {
		t.Fatal("healthy EU did not resume discovery and publication")
	}
	for _, publication := range f.broker.publications {
		if !publication.retained {
			t.Fatal("publication lost retained semantics")
		}
	}
}

func TestMQTTDirectDockerDNSRetriesNetworkWithoutLogin(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	c := f.command
	if err := c.Cron(); err != nil {
		t.Fatal(err)
	}
	beforeLogin, published, refreshed := f.loginCalls, len(f.broker.publications), c.Client.LastRefresh
	f.dnsDown = true
	for cycle := 0; cycle < 6; cycle++ {
		before := len(f.requests)
		if err := c.Cron(); err != nil {
			t.Fatal(err)
		}
		if len(f.requests) != before+1 || f.loginCalls != beforeLogin || cmds.Api.SunGrow.NeedLogin {
			t.Fatal("DNS retry reused an error or initiated authentication")
		}
		idx := cycle
		if idx >= len(dockerDNSRetryDelays) {
			idx = len(dockerDNSRetryDelays) - 1
		}
		if c.nextSyncDelay() != dockerDNSRetryDelays[idx] {
			t.Fatal("incorrect DNS retry delay")
		}
		if c.Client.LastRefresh != refreshed || len(f.broker.publications) != published {
			t.Fatal("DNS failure changed retained state")
		}
	}
	f.dnsDown = false
	f.clock = f.clock.Add(time.Hour)
	if err := c.Cron(); err != nil {
		t.Fatal(err)
	}
	if c.dockerDNSErrorCount != 0 || c.nextSyncDelay() != c.optionFetchSchedule || c.Client.LastRefresh == refreshed {
		t.Fatal("DNS recovery did not reset scheduling")
	}
}

func TestMQTTTokenInvalidLoginFailureDefersAndRecovers(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	f.tokenFailures, f.loginFailed = 1, true
	if err := f.command.Cron(); err != nil {
		t.Fatalf("recoverable forced login terminated MQTT: %v", err)
	}
	if !cmds.Api.SunGrow.NeedLogin || !f.command.Client.LastRefresh.IsZero() {
		t.Fatal("failed forced login lost authentication obligation")
	}
	before := len(f.requests)
	f.loginFailed = false
	if err := f.command.Cron(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.requests[before], "/login") || f.command.Client.LastRefresh.IsZero() {
		t.Fatal("next cycle failed to authenticate before collection")
	}
}

func TestMQTTRediscoveryFailureRetriesWithoutAnotherLogin(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	oldLoader := mqttLoadDevices
	t.Cleanup(func() { mqttLoadDevices = oldLoader })
	f.tokenFailures = 1
	discoveryCalls := 0
	mqttLoadDevices = func() (getDeviceList.Devices, error) {
		discoveryCalls++
		if discoveryCalls == 1 {
			cmds.Api.SunGrow.Error = errors.New("gateway timeout during synthetic discovery")
			return nil, cmds.Api.SunGrow.Error
		}
		return oldLoader()
	}
	priorDevices, _ := json.Marshal(f.command.Client.SungrowDevices)
	if err := f.command.Cron(); err != nil {
		t.Fatal(err)
	}
	if !f.command.rediscoveryPending || cmds.Api.SunGrow.NeedLogin {
		t.Fatal("discovery failure lost its separate obligation")
	}
	afterDevices, _ := json.Marshal(f.command.Client.SungrowDevices)
	if string(priorDevices) != string(afterDevices) {
		t.Fatal("failed rediscovery replaced devices")
	}
	before := f.loginCalls
	if err := f.command.Cron(); err != nil {
		t.Fatal(err)
	}
	if f.loginCalls != before || f.command.rediscoveryPending || f.command.Client.LastRefresh.IsZero() {
		t.Fatal("rediscovery retry forced another login or failed to collect")
	}
}

func TestMQTTCycleBoundsForcedLoginAndCollectionReplay(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	f.tokenFailures = -1
	before := f.loginCalls
	if err := f.command.Cron(); err != nil {
		t.Fatal(err)
	}
	if f.loginCalls != before+1 || f.collectionCalls != 2 || !cmds.Api.SunGrow.NeedLogin {
		t.Fatalf("cycle exceeded retry limits: logins=%d collections=%d", f.loginCalls-before, f.collectionCalls)
	}
	before, collections := f.loginCalls, f.collectionCalls
	if err := f.command.Cron(); err != nil {
		t.Fatal(err)
	}
	if f.loginCalls != before+1 || f.collectionCalls != collections+1 {
		t.Fatal("pending-auth cycle replayed collection or forced login twice")
	}
}

func TestMQTTPendingAuthenticationDNSBackoffPreservesAnchor(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	cmds.Api.SunGrow.RequireAuthentication()
	f.dnsDown = true
	before := f.loginCalls
	if err := f.command.Cron(); err != nil {
		t.Fatal(err)
	}
	if f.loginCalls != before+1 || !cmds.Api.SunGrow.NeedLogin || f.command.nextSyncDelay() != 15*time.Second {
		t.Fatal("pending authentication did not retain DNS obligation")
	}
	f.dnsDown = false
	if err := f.command.Cron(); err != nil {
		t.Fatal(err)
	}
	if cmds.Api.SunGrow.NeedLogin || f.command.Client.LastRefresh.IsZero() || f.command.dockerDNSErrorCount != 0 {
		t.Fatal("pending DNS authentication failed to recover")
	}
}

func TestMQTTFatalPhaseErrorsPropagate(t *testing.T) {
	for _, phase := range []string{"authentication", "persistence", "rediscovery", "collection"} {
		t.Run(phase, func(t *testing.T) {
			f := newMQTTRecoveryFixture(t)
			fatal := errors.New("synthetic fatal local error")
			oldDevices := mqttLoadDevices
			t.Cleanup(func() { mqttLoadDevices = oldDevices })
			switch phase {
			case "authentication":
				cmds.Api.Password = ""
				cmds.Api.SunGrow.RequireAuthentication()
			case "persistence":
				apiWriteConfig = func() error { return errors.New("synthetic configuration write i/o timeout") }
				cmds.Api.SunGrow.RequireAuthentication()
			case "rediscovery":
				f.command.rediscoveryPending = true
				mqttLoadDevices = func() (getDeviceList.Devices, error) { return nil, fatal }
			case "collection":
				f.fatalQuery = true
			}
			if err := f.command.Cron(); err == nil || iSolarCloud.ShouldRecoverGatewayError(err) {
				t.Fatalf("fatal %s error swallowed: %v", phase, err)
			}
			if !f.command.Client.LastRefresh.IsZero() {
				t.Fatal("fatal cycle changed LastRefresh")
			}
		})
	}
}

func TestMQTTSyncRunnerUsesDNSDeadlinesAndPropagatesFatalError(t *testing.T) {
	c := NewCmdMqtt("error")
	c.dockerDNSErrorCount = 1
	ticks, deadlines := make(chan struct{}, 4), make(chan time.Time, 1)
	delays := make(chan time.Duration, 1)
	fatal := errors.New("synthetic fatal sync failure")
	result := make(chan error, 1)
	go func() {
		result <- c.runScheduledSync(ticks, func() error { return fatal }, func(delay time.Duration) <-chan time.Time { delays <- delay; return deadlines })
	}()
	if delay := <-delays; delay != 15*time.Second {
		t.Fatalf("DNS deadline=%s", delay)
	}
	ticks <- struct{}{}
	select {
	case err := <-result:
		t.Fatalf("cron shortened DNS deadline: %v", err)
	default:
	}
	deadlines <- time.Now()
	select {
	case err := <-result:
		if !errors.Is(err, fatal) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("fatal cycle failed to terminate runner")
	}
}

func TestMQTTEndpointRecoveryRetainsSeparateReplayBound(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	f.remoteQueryFailures = 2
	before := f.loginCalls
	if err := f.command.Cron(); err != nil {
		t.Fatal(err)
	}
	if f.collectionCalls != 2 || f.loginCalls != before+1 || cmds.Api.SunGrow.NeedLogin || !f.command.Client.LastRefresh.IsZero() {
		t.Fatal("endpoint recovery exceeded one session recovery and replay")
	}
	if err := f.command.Cron(); err != nil {
		t.Fatal(err)
	}
	if f.collectionCalls != 3 || f.command.Client.LastRefresh.IsZero() {
		t.Fatal("new cycle reused endpoint replay failure")
	}
}

func TestMQTTMetadataFailurePreservesInventoryAndRetriesDiscovery(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	oldLoader := mqttLoadDevicePoints
	t.Cleanup(func() { mqttLoadDevicePoints = oldLoader })
	f.command.rediscoveryPending = true
	f.command.plantInventories["100"] = f.command.plantTopologies["100"].Inventory
	before, _ := json.Marshal(f.command.Client.SungrowDevices)
	mqttLoadDevicePoints = func(*iSolarCloud.PlantTreeDiscovery) (map[string]getDevicePointAttrs.Points, error) {
		return nil, errors.New("synthetic gateway timeout")
	}
	logins := f.loginCalls
	if err := f.command.Cron(); err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(f.command.Client.SungrowDevices)
	if string(before) != string(after) || len(f.command.plantInventories["100"].Devices) != 9 || !f.command.rediscoveryPending {
		t.Fatal("failed metadata discovery changed committed membership")
	}
	mqttLoadDevicePoints = oldLoader
	if err := f.command.Cron(); err != nil {
		t.Fatal(err)
	}
	if f.loginCalls != logins || f.command.rediscoveryPending {
		t.Fatal("metadata retry unnecessarily reauthenticated")
	}
}

func TestMQTTTopologyFailureDoesNotPoisonCollection(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	oldLoader := mqttLoadPlantTrees
	t.Cleanup(func() { mqttLoadPlantTrees = oldLoader })
	mqttLoadPlantTrees = func(*iSolarCloud.PlantTreeDiscovery) (iSolarCloud.PsTrees, error) {
		cmds.Api.SunGrow.Error = errors.New("synthetic invalid topology")
		return nil, cmds.Api.SunGrow.Error
	}
	f.command.rediscoveryPending = true
	if err := f.command.Cron(); err != nil {
		t.Fatal(err)
	}
	if f.command.Client.LastRefresh.IsZero() || f.collectionCalls != 1 || cmds.Api.SunGrow.Error != nil || f.command.plantTopologies["100"].Complete {
		t.Fatal("nonfatal topology failure poisoned the cycle")
	}
}

func TestMQTTFatalSequenceClassificationOverridesEarlierTokenText(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	original := mqttApiLogin
	t.Cleanup(func() { mqttApiLogin = original })
	fatal := iSolarCloud.SummarizeLoginAttemptFailures([]iSolarCloud.LoginAttemptFailure{
		{Attempt: iSolarCloud.LoginAttempt{Host: "EU"}, Err: errors.New("need to login again 'er_token_login_invalid'")},
		{Attempt: iSolarCloud.LoginAttempt{Host: "AU"}, Err: errors.New("synthetic malformed response")},
	})
	mqttApiLogin = func(bool) error { return fatal }
	cmds.Api.SunGrow.RequireAuthentication()
	if err := f.command.Cron(); !errors.Is(err, fatal) {
		t.Fatalf("fatal sequence was swallowed based on historical token text: %v", err)
	}
}

func TestRefreshPlantTopologiesKeepsFailureNonfatal(t *testing.T) {
	originalLoader := mqttLoadPlantTrees
	defer func() { mqttLoadPlantTrees = originalLoader }()
	mqttLoadPlantTrees = func(*iSolarCloud.PlantTreeDiscovery) (iSolarCloud.PsTrees, error) {
		return nil, errors.New("tree unavailable")
	}

	c := NewCmdMqtt("")
	c.Client = &cmdHassio.Mqtt{SungrowDevices: getDeviceList.Devices{
		testDeviceListDevice("100", "100_55_1_1", 55),
	}}
	c.refreshPlantTopologies(c.Client.SungrowDevices)

	topology, ok := c.plantTopologies["100"]
	if !ok || topology.Complete || topology.Reason != "plant topology unavailable" {
		t.Fatalf("topology after nonfatal failure = %#v", topology)
	}
}

func TestMQTTSensorDiscoveryUnits(t *testing.T) {
	const endpoint = "virtual.100.p13019"
	tests := []struct {
		unit, reading, wantUnit string
		frequency               string
	}{
		{unit: "C", reading: "21.5", wantUnit: "°C"},
		{unit: "°C", reading: "21.5", wantUnit: "°C"},
		{unit: "℃", reading: "21.5", wantUnit: "°C"},
		{unit: "F", reading: "21.5", wantUnit: "°F"},
		{unit: "°F", reading: "21.5", wantUnit: "°F"},
		{unit: "℉", reading: "21.5", wantUnit: "°F"},
		{unit: "W/㎡", reading: "offline"},
		{unit: "Wh/㎡", reading: "offline", frequency: GoStruct.UpdateFreqDay},
	}

	for _, tc := range tests {
		t.Run(tc.unit, func(t *testing.T) {
			broker := &pvTestTransport{}
			command := pvCommand(t, broker)
			value := valueTypes.SetUnitValueString(tc.unit, "", tc.reading)
			frequency := tc.frequency
			if frequency == "" {
				frequency = GoStruct.UpdateFreqInstant
			}
			point := &api.Point{Id: "p13019", Unit: tc.unit, UpdateFreq: frequency, Valid: true}
			data := api.NewDataMap()
			data.Map[endpoint] = &api.DataEntries{Entries: []api.DataEntry{{
				Current:  &GoStruct.Reflect{FieldPath: GoStruct.NewEndPointPath("queryDeviceList")},
				EndPoint: endpoint,
				Point:    point,
				Parent:   api.NewParentDevice("100"),
				Value:    value,
			}}}

			if tc.unit == "℃" {
				// Seed the retained discovery left by an older process.
				if err := command.Client.SensorPublishConfig(cmdHassio.EntityConfig{
					FullId: endpoint, ParentName: "100", ParentId: endpoint,
					Units: tc.unit, StateClass: "measurement", Value: &value, Point: point,
				}); err != nil {
					t.Fatal(err)
				}
				if len(broker.publications) != 1 || !broker.publications[0].retained ||
					broker.publications[0].payload["unit_of_measurement"] != "℃" {
					t.Fatalf("legacy discovery was not retained: %#v", broker.publications)
				}
			}

			start := len(broker.publications)
			if err := command.Update("queryDeviceList", data, false); err != nil {
				t.Fatal(err)
			}
			published := broker.publications[start:]
			if len(published) != 2 {
				t.Fatalf("expected retained discovery and state, got %#v", published)
			}
			discovery, state := published[0], published[1]
			if !discovery.retained || !state.retained || discovery.payload["state_topic"] != state.topic {
				t.Fatalf("discovery and state must be retained with matching state topics: %#v", published)
			}
			if state.payload["value"] != tc.reading {
				t.Fatalf("state = %#v, want %q", state.payload, tc.reading)
			}

			if tc.wantUnit == "" {
				for _, field := range []string{"unit_of_measurement", "state_class", "last_reset_value_template"} {
					if _, present := discovery.payload[field]; present {
						t.Errorf("text discovery includes %s: %#v", field, discovery.payload)
					}
				}
			} else if discovery.payload["unit_of_measurement"] != tc.wantUnit ||
				discovery.payload["device_class"] != "temperature" ||
				discovery.payload["state_class"] != "measurement" {
				t.Errorf("discovery = %#v, want %q, temperature, measurement", discovery.payload, tc.wantUnit)
			}

			if start != 0 {
				legacy := broker.publications[0]
				if discovery.topic != legacy.topic {
					t.Errorf("discovery topic changed from %q to %q", legacy.topic, discovery.topic)
				}
				for _, field := range []string{"object_id", "unique_id", "state_topic"} {
					if legacy.payload[field] == nil || discovery.payload[field] != legacy.payload[field] {
						t.Errorf("%s changed from %v to %v", field, legacy.payload[field], discovery.payload[field])
					}
				}
			}
		})
	}
}

func TestNormalizeEntityMeasurementKeepsReactivePowerMetadataAligned(t *testing.T) {
	tests := []struct {
		name  string
		unit  string
		value float64
	}{
		{name: "base reading", unit: "var", value: 750},
		{name: "equivalent kilo reading", unit: "kVar", value: 0.75},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			entry := &api.DataEntry{
				Point: &api.Point{Unit: tc.unit, ValueType: "Reactive Power"},
				Value: valueTypes.SetUnitValueFloat(tc.unit, "Reactive Power", tc.value),
			}
			unit := normalizeEntityMeasurement(entry)
			if entry.Value.Value() != 750 {
				t.Fatalf("state value = %v, want 750", entry.Value.Value())
			}
			if unit != "var" || entry.Value.Unit() != unit || entry.Point.Unit != unit {
				t.Fatalf("units disagree: returned=%q value=%q point=%q", unit, entry.Value.Unit(), entry.Point.Unit)
			}
			if entry.Point.ValueType != "Reactive Power" {
				t.Fatalf("point type = %q", entry.Point.ValueType)
			}
		})
	}
}

func TestNormalizeEntityMeasurementLeavesUnrelatedMetadataUntouched(t *testing.T) {
	entry := &api.DataEntry{
		Point: &api.Point{Unit: "%", ValueType: "Percent"},
		Value: valueTypes.SetUnitValueFloat("%", "Percent", 75),
	}
	unit := normalizeEntityMeasurement(entry)
	if unit != "%" || entry.Point.Unit != "%" || entry.Value.Value() != 75 {
		t.Fatalf("unrelated measurement changed: %#v", entry)
	}
}

func TestCmdMqttIsTokenInvalidError(t *testing.T) {
	c := NewCmdMqtt("")

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "token code", err: errors.New("er_token_login_invalid"), want: true},
		{name: "need login", err: errors.New("Need to login again"), want: true},
		{name: "other", err: errors.New("mqtt publish failed"), want: false},
	}

	for _, tc := range tests {
		if got := c.isTokenInvalidError(tc.err); got != tc.want {
			t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestCmdMqttIsRecoverableGatewayError(t *testing.T) {
	c := NewCmdMqtt("")

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "token invalid", err: errors.New("er_token_login_invalid"), want: true},
		{name: "http 500", err: errors.New("API httpResponse is 500 Internal Server Error"), want: true},
		{name: "request timeout", err: errors.New("context deadline exceeded (Client.Timeout exceeded while awaiting headers)"), want: true},
		{name: "other", err: errors.New("mqtt publish failed"), want: false},
	}

	for _, tc := range tests {
		if got := c.isRecoverableGatewayError(tc.err); got != tc.want {
			t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestCmdMqttIsDockerDNSError(t *testing.T) {
	c := NewCmdMqtt("")

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "docker dns server misbehaving", err: errors.New("dial tcp: lookup gateway.isolarcloud.eu on 127.0.0.11:53: server misbehaving"), want: true},
		{name: "docker dns no such host", err: errors.New("dial tcp: lookup gateway.isolarcloud.eu on 127.0.0.11:53: no such host"), want: true},
		{name: "docker dns temporary failure", err: errors.New("dial tcp: lookup gateway.isolarcloud.eu on 127.0.0.11:53: temporary failure in name resolution"), want: true},
		{name: "non docker dns", err: errors.New("dial tcp: lookup gateway.isolarcloud.eu on 192.168.1.1:53: server misbehaving"), want: false},
		{name: "other", err: errors.New("API httpResponse is 500 Internal Server Error"), want: false},
	}

	for _, tc := range tests {
		if got := c.isDockerDNSError(tc.err); got != tc.want {
			t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestCmdMqttDockerDNSBackoffSequenceAndCap(t *testing.T) {
	c := NewCmdMqtt("")
	err := errors.New("dial tcp: lookup gateway.isolarcloud.eu on 127.0.0.11:53: server misbehaving")
	now := time.Date(2026, 7, 16, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }

	want := []time.Duration{
		15 * time.Second,
		30 * time.Second,
		60 * time.Second,
		120 * time.Second,
		300 * time.Second,
		300 * time.Second,
	}
	for i, delay := range want {
		c.recordDockerDNSError(err)
		if got := c.nextSyncDelay(); got != delay {
			t.Fatalf("attempt %d: got delay %s want %s", i+1, got, delay)
		}
	}
	if c.dockerDNSOutageAt != now {
		t.Fatalf("outage start changed: got %s want %s", c.dockerDNSOutageAt, now)
	}
}

func TestCmdMqttDockerDNSRecoveryResetsNormalSchedule(t *testing.T) {
	c := NewCmdMqtt("")
	now := time.Date(2026, 7, 16, 12, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	err := errors.New("dial tcp: lookup gateway.isolarcloud.eu on 127.0.0.11:53: server misbehaving")
	c.recordDockerDNSError(err)
	now = now.Add(45 * time.Second)
	c.clearDockerDNSOutage()

	if c.dockerDNSErrorCount != 0 {
		t.Fatalf("expected Docker DNS failure count reset, got %d", c.dockerDNSErrorCount)
	}
	if !c.dockerDNSOutageAt.IsZero() {
		t.Fatalf("expected outage timestamp reset, got %s", c.dockerDNSOutageAt)
	}
	if got := c.nextSyncDelay(); got != c.optionFetchSchedule {
		t.Fatalf("got normal delay %s want %s", got, c.optionFetchSchedule)
	}
}

func TestCmdMqttRetryStartupRecoverableRelogsAndRetries(t *testing.T) {
	c := NewCmdMqtt("")

	originalLogin := mqttApiLogin
	defer func() { mqttApiLogin = originalLogin }()

	loginCalls := 0
	mqttApiLogin = func(force bool) error {
		if !force {
			t.Fatal("expected forced login refresh")
		}
		loginCalls++
		return nil
	}

	runCalls := 0
	err := c.retryStartupRecoverable("metadata discovery", func() error {
		runCalls++
		if runCalls == 1 {
			return errors.New("need to login again 'er_token_login_invalid'")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if loginCalls != 1 {
		t.Fatalf("expected 1 login refresh, got %d", loginCalls)
	}
	if runCalls != 2 {
		t.Fatalf("expected 2 execution attempts, got %d", runCalls)
	}
}

func TestCmdMqttRetryStartupRecoverableRetriesHttp500(t *testing.T) {
	c := NewCmdMqtt("")

	originalLogin := mqttApiLogin
	defer func() { mqttApiLogin = originalLogin }()

	loginCalls := 0
	mqttApiLogin = func(force bool) error {
		if !force {
			t.Fatal("expected forced login refresh")
		}
		loginCalls++
		return nil
	}

	runCalls := 0
	err := c.retryStartupRecoverable("metadata discovery", func() error {
		runCalls++
		if runCalls < 3 {
			return errors.New("API httpResponse is 500 Internal Server Error")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if loginCalls != 2 {
		t.Fatalf("expected 2 login refreshes, got %d", loginCalls)
	}
	if runCalls != 3 {
		t.Fatalf("expected 3 execution attempts, got %d", runCalls)
	}
}

func TestCmdMqttRetryStartupRecoverableLeavesNonRecoverableErrorsAlone(t *testing.T) {
	c := NewCmdMqtt("")

	originalLogin := mqttApiLogin
	defer func() { mqttApiLogin = originalLogin }()

	loginCalls := 0
	mqttApiLogin = func(force bool) error {
		loginCalls++
		return nil
	}

	expected := errors.New("broker unavailable")
	err := c.retryStartupRecoverable("device discovery", func() error {
		return expected
	})
	if !errors.Is(err, expected) {
		t.Fatalf("expected original error, got %v", err)
	}
	if loginCalls != 0 {
		t.Fatalf("expected no login refresh, got %d", loginCalls)
	}
}

func TestCmdMqttRetryStartupDockerDNSErrorDoesNotRelogin(t *testing.T) {
	c := NewCmdMqtt("")

	originalLogin := mqttApiLogin
	defer func() { mqttApiLogin = originalLogin }()

	loginCalls := 0
	mqttApiLogin = func(force bool) error {
		loginCalls++
		return nil
	}

	expected := errors.New("dial tcp: lookup gateway.isolarcloud.eu on 127.0.0.11:53: server misbehaving")
	runCalls := 0
	err := c.retryStartupRecoverable("device discovery", func() error {
		runCalls++
		return expected
	})
	if !errors.Is(err, expected) {
		t.Fatalf("expected original DNS error, got %v", err)
	}
	if loginCalls != 0 {
		t.Fatalf("expected no login refresh for DNS failure, got %d", loginCalls)
	}
	if runCalls != 1 {
		t.Fatalf("expected one startup attempt before wrapper retry, got %d", runCalls)
	}
}

func TestMergeDefaultMqttEndpointsAddsRequiredVirtualIncludes(t *testing.T) {
	endpoints := MqttEndPoints{
		"queryDeviceList": {
			Include: []string{"legacy.*"},
			Exclude: []string{"custom.exclude"},
		},
	}

	changed, err := mergeDefaultMqttEndpoints(&endpoints)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !changed {
		t.Fatal("expected endpoint config to change")
	}
	if !stringSliceContains(endpoints["queryDeviceList"].Include, "legacy.*") {
		t.Fatalf("expected custom include to be preserved: %#v", endpoints["queryDeviceList"].Include)
	}
	if !stringSliceContains(endpoints["queryDeviceList"].Include, "virtual.*") {
		t.Fatalf("expected required virtual include to be added: %#v", endpoints["queryDeviceList"].Include)
	}
	if !stringSliceContains(endpoints["queryDeviceList"].Exclude, "custom.exclude") {
		t.Fatalf("expected custom exclude to be preserved: %#v", endpoints["queryDeviceList"].Exclude)
	}
	if _, ok := endpoints["queryDeviceRealTimeDataByPsKeys"]; !ok {
		t.Fatal("expected missing default endpoint to be added")
	}
}

func TestMergeDefaultMqttEndpointsLeavesCurrentDefaultsUnchanged(t *testing.T) {
	endpoints, err := defaultMqttEndpoints()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	changed, err := mergeDefaultMqttEndpoints(&endpoints)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if changed {
		t.Fatal("expected current default endpoint config to remain unchanged")
	}
}

func TestDescribeRealtimePsKeySelectionPrefersType14(t *testing.T) {
	devices := getDeviceList.Devices{
		testDeviceListDevice("100", "100_11_1_1", 11),
		testDeviceListDevice("100", "100_14_1_1", 14),
	}

	got := describeRealtimePsKeySelection(devices)
	want := "1 plant: ps_id=100 ps_key=100_14_1_1 device_type=14 source=device-type-14"
	if got != want {
		t.Fatalf("unexpected realtime selection: %q", got)
	}
}

func TestDescribeRealtimePsKeySelectionPrefersType11OverCommunicationModuleFallback(t *testing.T) {
	devices := getDeviceList.Devices{
		testDeviceListDevice("100", "100_22_247_1", 22),
		testDeviceListDevice("100", "100_11_0_0", 11),
	}

	got := describeRealtimePsKeySelection(devices)
	want := "1 plant: ps_id=100 ps_key=100_11_0_0 device_type=11 source=device-type-11"
	if got != want {
		t.Fatalf("unexpected realtime selection: %q", got)
	}
}

func TestSelectRealtimePsKeyTargetsReturnsOneTargetPerPlant(t *testing.T) {
	devices := getDeviceList.Devices{
		testDeviceListDevice("200", "200_22_247_1", 22),
		testDeviceListDevice("100", "100_11_0_0", 11),
		testDeviceListDevice("200", "200_14_1_1", 14),
		testDeviceListDevice("100", "100_14_1_1", 14),
	}

	targets := selectRealtimePsKeyTargets(devices)
	if len(targets) != 2 {
		t.Fatalf("expected two realtime targets, got %#v", targets)
	}
	if targets[0].PsID != "100" || targets[0].PsKey != "100_14_1_1" {
		t.Fatalf("unexpected first target: %#v", targets[0])
	}
	if targets[1].PsID != "200" || targets[1].PsKey != "200_14_1_1" {
		t.Fatalf("unexpected second target: %#v", targets[1])
	}
}

func TestSelectRealtimePsKeyTargetsIgnoresDevicesWithoutPsKey(t *testing.T) {
	devices := getDeviceList.Devices{
		testDeviceListDevice("100", "", 14),
		testDeviceListDevice("100", "100_11_0_0", 11),
	}

	targets := selectRealtimePsKeyTargets(devices)
	if len(targets) != 1 {
		t.Fatalf("expected one realtime target, got %#v", targets)
	}
	if targets[0].PsKey != "100_11_0_0" {
		t.Fatalf("unexpected selected target: %#v", targets[0])
	}
}

func TestSelectRealtimePsKeyTargetsDerivesPsIDFromPsKey(t *testing.T) {
	devices := getDeviceList.Devices{
		testDeviceListDevice("", "300_14_1_1", 14),
	}

	targets := selectRealtimePsKeyTargets(devices)
	if len(targets) != 1 {
		t.Fatalf("expected one realtime target, got %#v", targets)
	}
	if targets[0].PsID != "300" || targets[0].PsKey != "300_14_1_1" {
		t.Fatalf("unexpected selected target: %#v", targets[0])
	}
}

func TestDescribeRealtimePsKeySelectionIncludesMultiplePlants(t *testing.T) {
	devices := getDeviceList.Devices{
		testDeviceListDevice("200", "200_14_1_1", 14),
		testDeviceListDevice("100", "100_11_0_0", 11),
	}

	got := describeRealtimePsKeySelection(devices)
	if !strings.Contains(got, "2 plants") {
		t.Fatalf("expected multi-plant summary, got %q", got)
	}
	if !strings.Contains(got, "ps_id=100 ps_key=100_11_0_0") || !strings.Contains(got, "ps_id=200 ps_key=200_14_1_1") {
		t.Fatalf("expected both selected plants in summary, got %q", got)
	}
}

func TestBuildMqttEndpointBatchesSplitsRealtimePerTarget(t *testing.T) {
	batches := buildMqttEndpointBatches(
		[]string{"queryDeviceList", realtimeEndpointName, "getPsList"},
		[]realtimePsKeyTarget{
			{PsID: "100", PsKey: "100_14_1_1"},
			{PsID: "200", PsKey: "200_11_0_0"},
		},
	)

	if len(batches) != 3 {
		t.Fatalf("expected non-realtime plus two realtime batches, got %#v", batches)
	}
	if strings.Join(batches[0].Endpoints, ",") != "queryDeviceList,getPsList" || len(batches[0].Args) != 0 {
		t.Fatalf("unexpected non-realtime batch: %#v", batches[0])
	}
	if strings.Join(batches[1].Endpoints, ",") != realtimeEndpointName || strings.Join(batches[1].Args, ",") != "PsKeyList:100_14_1_1" {
		t.Fatalf("unexpected first realtime batch: %#v", batches[1])
	}
	if strings.Join(batches[2].Endpoints, ",") != realtimeEndpointName || strings.Join(batches[2].Args, ",") != "PsKeyList:200_11_0_0" {
		t.Fatalf("unexpected second realtime batch: %#v", batches[2])
	}
}

func TestBuildMqttEndpointBatchesSkipsRealtimeWithoutTargets(t *testing.T) {
	batches := buildMqttEndpointBatches([]string{"queryDeviceList", realtimeEndpointName}, nil)
	if len(batches) != 1 {
		t.Fatalf("expected only non-realtime batch, got %#v", batches)
	}
	if strings.Join(batches[0].Endpoints, ",") != "queryDeviceList" {
		t.Fatalf("unexpected batch: %#v", batches[0])
	}
}

func TestFormatSungrowDeviceTypeSummary(t *testing.T) {
	devices := getDeviceList.Devices{
		testDeviceListDevice("", "", 22),
		testDeviceListDevice("", "", 14),
		testDeviceListDevice("", "", 22),
	}

	got := formatSungrowDeviceTypeSummary(devices)
	if got != "14=1, 22=2" {
		t.Fatalf("unexpected device type summary: %q", got)
	}
}

func testDeviceListDevice(psID string, psKey string, deviceType int64) getDeviceList.Device {
	var device getDeviceList.Device
	device.PsId.SetString(psID)
	device.PsKey.SetValue(psKey)
	device.DeviceType.SetValue(deviceType)
	return device
}

func TestMQTTStartupReportsActualDeniedMetadataRequest(t *testing.T) {
	t.Setenv("GOSUNGROW_TRACE_HTTP", "")
	for _, endpoint := range []string{"getPsList", "getDevicePointAttrs"} {
		t.Run(endpoint, func(t *testing.T) {
			f := newMQTTRecoveryFixture(t)
			f.command.syncCycle = 0
			f.denyRequest = func(r *http.Request) bool {
				return strings.HasSuffix(r.URL.Path, "/"+endpoint)
			}
			err := f.command.retryStartupRecoverable("device point discovery", f.command.refreshPlantInventories)
			if iSolarCloud.ClassifyFailure(err) != iSolarCloud.FailureClassNonRecoverable || f.loginCalls != 1 {
				t.Fatalf("metadata discovery = %v, login count = %d", err, f.loginCalls)
			}
			service := "devService"
			if endpoint == "getPsList" {
				service = "powerStationService"
			}
			assertCloudDenialLog(t, f.denialOutput.String(), "operation=point_metadata", "."+endpoint+" ",
				"path=/v1/"+service+"/"+endpoint, "session_origin=fresh")
			if strings.Contains(f.denialOutput.String(), "sync_cycle=") {
				t.Fatal("startup diagnostic contains a sync cycle")
			}
		})
	}
}

func TestMQTTStartupKeepsSeparateTopologyAndTerminalDenials(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	f.command.syncCycle = 0
	f.resultData = func(endpoint, result string) string {
		switch endpoint {
		case "getPsList":
			return `{"pageList":[{"ps_id":"100"},{"ps_id":"200"}]}`
		case "getPsTreeMenu":
			return `{"list":[{"ps_id":"200","ps_key":"200_55_1_1","device_type":55,"uuid":1}]}`
		default:
			return result
		}
	}
	trees := 0
	f.denyRequest = func(r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/getPsTreeMenu") {
			trees++
			return trees == 1
		}
		return strings.HasSuffix(r.URL.Path, "/getDevicePointAttrs")
	}
	f.command.refreshPlantTopologies(f.command.Client.SungrowDevices)
	err := f.command.retryStartupRecoverable("device point discovery", f.command.refreshPlantInventories)
	if iSolarCloud.ClassifyFailure(err) != iSolarCloud.FailureClassNonRecoverable || f.loginCalls != 1 {
		t.Fatalf("metadata discovery = %v, login count = %d", err, f.loginCalls)
	}
	if trees != 2 {
		t.Fatalf("issued %d tree requests across two plants, want 2", trees)
	}
	lines := strings.Split(strings.TrimSpace(f.denialOutput.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d denial records, want 2", len(lines))
	}
	assertCloudDenialLog(t, lines[0], "operation=topology", "endpoint=WebIscmAppService.getPsTreeMenu")
	assertCloudDenialLog(t, lines[1], "operation=point_metadata", "endpoint=WebAppService.getDevicePointAttrs")
}

func TestMQTTTreeDenialPreservesVerifiedPublicationAcrossStartupAndScheduledSync(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	c := f.command
	const deniedKey, healthyKey = "100_55_1_1", "200_55_1_1"
	const healthyRow = `{"ps_id":"200","ps_key":"200_55_1_1","device_type":55,"uuid":2,"point_data":[{"point_id":"p24","point_name":"Active Power","value":0.2,"unit":"kW"},{"point_id":"fallback_missing","value":3}]}`
	var treeCalls, deviceCalls, attrsCalls, detailCalls int
	var scheduled bool
	f.denyRequest = func(r *http.Request) bool {
		if filepath.Base(r.URL.Path) == "getPsTreeMenu" {
			treeCalls++
			return treeCalls == 1
		}
		return false
	}
	f.resultData = func(endpoint, result string) string {
		switch endpoint {
		case "getPsDetailWithPsType":
			detailCalls++
			if detailCalls%2 == 0 {
				return "{}"
			}
			if scheduled {
				return `{"pv_power_map":{"unit":"W","value":"89"},"p83102_map":{"value":"2.7","unit":"kWh"}}`
			}
			return `{"pv_power_map":{"unit":"W","value":"89"},"p83102_map":{"value":"2.6","unit":"kWh"}}`
		case "getPsList":
			return `{"pageList":[{"ps_id":"100"},{"ps_id":"200"}]}`
		case "getDeviceList":
			deviceCalls++
			if deviceCalls == 1 {
				return `{"pageList":[{"ps_id":"100","ps_key":"100_55_1_1","device_type":55,"uuid":1}]}`
			}
			return `{"pageList":[` + healthyRow + `]}`
		case "getPsTreeMenu":
			return `{"list":[{"ps_id":"200","ps_key":"200_55_1_1","device_type":55,"uuid":2}]}`
		case "getDevicePointAttrs":
			attrsCalls++
			return `[{"id":"fallback_missing","unit":"V"},{"id":"fallback_retained","unit":"V"}]`
		case "queryDeviceList":
			if f.collectionCalls%2 == 0 {
				return `{"pageList":[` + healthyRow + `]}`
			}
			knownValue, knownUnit, retainedUnit, changedUnit := 2, "kW", `,"unit":"V"`, "V"
			var native string
			if scheduled {
				knownValue, knownUnit, retainedUnit, changedUnit = 3000, "W", "", "A"
			} else {
				native = `,{"ps_id":"100","ps_key":"100","device_type":11,"point_data":[{"point_id":"p83076","value":6,"unit":"kW"}]}`
			}
			return fmt.Sprintf(`{"pageList":[{"ps_id":"100","ps_key":%q,"device_type":55,"alarm_count":2,"fault_count":null,"point_data":[
				{"point_id":"p24","point_name":"Active Power","value":%d,"unit":%q},
				{"point_id":"fallback_retained","value":1%s},
				{"point_id":"fallback_changed_unit","value":1,"unit":%q},
				{"point_id":"fallback_missing","value":3},
				{"point_id":"fallback_blank","value":3,"unit":""},
				{"point_id":"fallback_null","value":3,"unit":null},
				{"point_id":"fallback_dash","value":3,"unit":"--"},
				{"point_id":"fallback_unknown","value":3,"unit":"unrecognized"},
				{"point_id":"fallback_invalid_value","value":"NaN","unit":"kW"}
			]},{"ps_id":"100","ps_key":"100_55_1_9","device_type":55,"point_data":[{"point_id":"fallback_unknown_parent","value":4,"unit":"kW"}]}%s]}`, deniedKey, knownValue, knownUnit, retainedUnit, changedUnit, native)
		default:
			return result
		}
	}

	oldConfigDir := cmds.ConfigDir
	t.Cleanup(func() { cmds.ConfigDir = oldConfigDir })
	cmds.ConfigDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(cmds.ConfigDir, "mqtt_endpoints.json"), []byte(`{"queryDeviceList":{"include":["virtual.*","queryDeviceList.*"]},"getPsDetail":{"include":["virtual.*"]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	c.syncCycle, c.Host, c.Port = 0, "127.0.0.1", "1883"
	c.Username, c.Password = "synthetic", "synthetic"
	if err := c.startMQTT(func(client *cmdHassio.Mqtt) error {
		client.WithClient(f.broker)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	assertCloudDenialLog(t, f.denialOutput.String(), "operation=topology", "endpoint=WebIscmAppService.getPsTreeMenu")
	denied := c.plantInventories["100"].Devices[deniedKey]
	healthy := c.plantInventories["200"].Devices[healthyKey]
	if treeCalls != 2 || attrsCalls != 1 || denied.PsKey != deniedKey || len(denied.Points) != 0 || len(healthy.Points) != 2 || c.plantTopologies["100"].Complete || !c.plantTopologies["200"].Complete {
		t.Fatalf("discovery did not scope fallback to one plant: trees=%d attrs=%d denied=%+v healthy=%+v", treeCalls, attrsCalls, denied, healthy)
	}
	// Use the configured query endpoint without the additional realtime batches in this fixture.
	delete(c.endpoints, realtimeEndpointName)
	initialStart := len(f.broker.publications)
	if err := c.Cron(); err != nil {
		t.Fatal(err)
	}
	initial := f.broker.publications[initialStart:]
	assertMQTTRetainedPoint(t, initial, "virtual-100-p83102", "kWh", "2.6")
	assertMQTTRetainedPoint(t, initial, "virtual-"+deniedKey+"-p24", "kW", "2")
	assertMQTTRetainedPoint(t, initial, "queryDeviceList-100-devices-"+deniedKey+"-alarm_count", "", "2")
	assertMQTTRetainedPoint(t, initial, "virtual-"+deniedKey+"-fallback_retained", "V", "1")
	assertMQTTRetainedPoint(t, initial, "virtual-"+deniedKey+"-fallback_changed_unit", "V", "1")
	assertMQTTRetainedPoint(t, initial, "virtual-"+healthyKey+"-fallback_missing", "V", "3")
	assertMQTTRetainedPoint(t, initial, "virtual-100-pv_power", "kW", "6")
	assertMQTTRetainedPoint(t, initial, "virtual-200-pv_power", "kW", "0.2")
	for _, name := range []string{"fallback_missing", "fallback_blank", "fallback_null", "fallback_dash", "fallback_unknown", "fallback_invalid_value"} {
		assertNoMQTTPointMessages(t, initial, "virtual-"+deniedKey+"-"+name+"/", "-"+deniedKey+"-data-"+name+"-value/")
	}
	assertNoMQTTPointMessages(t, initial, "queryDeviceList-100-devices-"+deniedKey+"-fault_count/", "virtual-100_55_1_9-fallback_unknown_parent/", "-100_55_1_9-data-fallback_unknown_parent-value/")
	if !c.Client.LastRefresh.Equal(f.clock) {
		t.Fatal("initial publication did not advance LastRefresh")
	}

	scheduled = true
	f.clock = f.clock.Add(5 * time.Minute)
	start := len(f.broker.publications)
	if err := c.Cron(); err != nil {
		t.Fatal(err)
	}
	updates := f.broker.publications[start:]
	assertMQTTRetainedPoint(t, updates, "virtual-100-p83102", "kWh", "2.7")
	assertMQTTRetainedPoint(t, updates, "virtual-"+deniedKey+"-p24", "kW", "3")
	assertMQTTRetainedPoint(t, updates, "virtual-"+deniedKey+"-fallback_changed_unit", "A", "1")
	assertMQTTRetainedPoint(t, updates, "virtual-100-pv_power", "kW", "0.089")
	assertNoMQTTPointMessages(t, updates, deniedKey+"-fallback_retained")
	if !c.Client.LastRefresh.Equal(f.clock) || f.loginCalls != 1 || treeCalls != 2 || attrsCalls != 1 || f.collectionCalls != 4 {
		t.Fatalf("scheduled sync did not maintain fallback: refresh=%s login=%d tree=%d attrs=%d telemetry=%d", c.Client.LastRefresh, f.loginCalls, treeCalls, attrsCalls, f.collectionCalls)
	}
}

func assertMQTTRetainedPoint(t *testing.T, publications []pvPublication, objectID, unit, value string) {
	t.Helper()
	var config, state bool
	for _, message := range publications {
		if !message.retained {
			continue
		}
		if strings.HasSuffix(message.topic, objectID+"/config") {
			publishedUnit, present := message.payload["unit_of_measurement"]
			config = config || (!present && unit == "") || (present && publishedUnit == unit && unit != "")
		}
		if config && strings.HasSuffix(message.topic, objectID+"/state") && message.payload["value"] == value {
			state = true
		}
	}
	if !config || !state {
		t.Errorf("%s retained config (%q)=%v, state (%q)=%v", objectID, unit, config, value, state)
		for _, message := range publications {
			if strings.Contains(message.topic, objectID) {
				t.Logf("%s: %v", message.topic, message.payload)
			}
		}
	}
}

func assertNoMQTTPointMessages(t *testing.T, publications []pvPublication, names ...string) {
	t.Helper()
	for _, publication := range publications {
		for _, name := range names {
			if strings.Contains(publication.topic, name) {
				t.Errorf("unexpected publication on %s", publication.topic)
			}
		}
	}
}

func TestMQTTTreeDenialAfterTokenRecoveryDiscardsAndRestoresMetadata(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	c := f.command
	const key = "100_55_1_1"
	f.resultData = func(endpoint, result string) string {
		if endpoint == "getDevicePointAttrs" {
			return `[{"id":"p24","unit":"kW"}]`
		}
		return result
	}
	c.refreshPlantTopologies(c.Client.SungrowDevices)
	if err := c.refreshPlantInventories(); err != nil {
		t.Fatal(err)
	}
	if !c.plantTopologies["100"].Complete || len(c.plantInventories["100"].Devices[key].Points) != 1 {
		t.Fatal("expected baseline discovery to have usable topology and metadata")
	}
	cloud := cmds.Api.SunGrow
	tree := cloud.GetEndpoint(getPsTreeMenu.EndPointName).SetRequest(getPsTreeMenu.RequestData{PsId: valueTypes.SetPsIdString("100")})
	if err := cloud.ApiRoot.WebCacheRemove(tree); err != nil {
		t.Fatal(err)
	}
	var deniedRequests, attributeRequests int
	f.denyRequest = func(r *http.Request) bool {
		switch filepath.Base(r.URL.Path) {
		case "getPsTreeMenu":
			deniedRequests++
			return true
		case "getDevicePointAttrs":
			attributeRequests++
		}
		return false
	}
	f.tokenFailures = 1
	if err := c.Cron(); err != nil {
		t.Fatal(err)
	}
	inventory := c.plantInventories["100"]
	if c.rediscoveryPending || !c.treeDiscovery.Denied("100") || c.plantTopologies["100"].Complete || len(c.points) != 0 || len(inventory.Devices[key].Points) != 0 || len(inventory.Devices) != 9 || c.Client.LastRefresh.IsZero() {
		t.Fatalf("degraded rediscovery: pending=%v denied=%v complete=%v points=%d device points=%d devices=%d refresh=%s requests=%v", c.rediscoveryPending, c.treeDiscovery.Denied("100"), c.plantTopologies["100"].Complete, len(c.points), len(inventory.Devices[key].Points), len(inventory.Devices), c.Client.LastRefresh, f.requests)
	}
	assertNoMQTTPointMessages(t, f.broker.publications, "virtual-100-pv_power")
	if f.loginCalls != 2 || deniedRequests != 1 || attributeRequests != 0 || f.collectionCalls != 2 {
		t.Fatalf("degraded rediscovery retried unexpectedly: login=%d tree=%d attrs=%d telemetry=%d", f.loginCalls, deniedRequests, attributeRequests, f.collectionCalls)
	}
	assertCloudDenialLog(t, f.denialOutput.String(), "operation=runtime_rediscovery", "endpoint=WebIscmAppService.getPsTreeMenu")

	f.denyRequest = nil
	cmds.Api.SunGrow.RequireAuthentication()
	f.clock = f.clock.Add(5 * time.Minute)
	if err := c.Cron(); err != nil {
		t.Fatal(err)
	}
	if c.rediscoveryPending || c.treeDiscovery.Denied("100") || !c.plantTopologies["100"].Complete || len(c.plantInventories["100"].Devices[key].Points) != 1 || !c.Client.LastRefresh.Equal(f.clock) {
		t.Fatal("later permitted rediscovery did not restore normal topology and metadata")
	}
	assertMQTTRetainedPoint(t, f.broker.publications, "virtual-100-pv_power", "kW", "1.8")
}

func TestMQTTLive403DistinguishesLookupFromCollection(t *testing.T) {
	tests := []struct {
		name, wirePath, logicalName, operation string
		realtime                               bool
	}{
		{"plant lookup", "/v1/powerStationService/getPsList", "AppService.getPsList", cloudLivePlantLookup, false},
		{"plant detail", "/v1/powerStationService/getPsDetailWithPsType", "AppService.getPsDetailWithPsType", cloudLiveCollection, false},
		{"ordinary telemetry", "/v1/devService/queryDeviceList", "AppService.queryDeviceList", cloudLiveCollection, false},
		{"realtime telemetry", "/v1/devService/queryDeviceList", "AppService.queryDeviceRealTimeDataByPsKeys", cloudLiveCollection, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, level := range []string{"info", "debug"} {
				t.Run(level, func(t *testing.T) {
					t.Setenv("GOSUNGROW_TRACE_HTTP", "")
					f := newMQTTRecoveryFixture(t)
					f.command.syncCycle = 0
					if err := f.command.Cron(); err != nil {
						t.Fatal(err)
					}
					if f.denialOutput.Len() != 0 || f.loginCalls != 1 || len(f.broker.publications) == 0 {
						t.Fatal("healthy sync did not preserve successful publication and normal login behavior")
					}
					if test.name == "plant detail" {
						f.command.endpoints = MqttEndPoints{"getPsDetail": {}}
					}
					if test.realtime {
						f.command.endpoints = MqttEndPoints{realtimeEndpointName: {}}
					}
					sg := cmds.Api.SunGrow
					sg.ApiRoot = sg.ApiRoot.WithoutCache()
					if err := sg.Init(); err != nil {
						t.Fatal(err)
					}
					hits := 0
					f.denyRequest = func(r *http.Request) bool {
						if r.URL.Path == test.wirePath {
							hits++
							return true
						}
						return false
					}
					f.command.log.SetLogLevel(level)
					before := len(f.broker.publications)
					lastRefresh := f.command.Client.LastRefresh
					err := f.command.Cron()
					if iSolarCloud.ClassifyFailure(err) != iSolarCloud.FailureClassNonRecoverable || hits != 1 || f.loginCalls != 1 {
						t.Fatalf("sync = %v, denied requests = %d, logins = %d", err, hits, f.loginCalls)
					}
					if len(f.broker.publications) != before || f.command.Client.LastRefresh != lastRefresh {
						t.Fatal("denied sync changed retained publication or last refresh")
					}
					assertCloudDenialLog(t, f.denialOutput.String(), "sync_cycle=2", "operation="+test.operation,
						"endpoint="+test.logicalName+" ", "path="+test.wirePath, "session_origin=fresh")
				})
			}
		})
	}
}

func assertCloudDenialLog(t *testing.T, line string, fields ...string) {
	t.Helper()
	if strings.Count(line, "iSolarCloud HTTP denial:") != 1 {
		t.Fatalf("got %q, want one denial record", line)
	}
	for _, field := range append(fields, "status=403", "gateway=gateway.isolarcloud.eu", `command="GoSungrow mqtt run"`, "version=") {
		if !strings.Contains(line, field) {
			t.Errorf("record %q omitted %q", line, field)
		}
	}
	for _, field := range strings.Fields(line) {
		if strings.HasPrefix(field, "at=") {
			at, err := time.Parse(time.RFC3339Nano, strings.TrimPrefix(field, "at="))
			if err != nil || at.Location() != time.UTC {
				t.Errorf("invalid UTC time field: %q", field)
			}
		}
	}
	for _, secret := range []string{"PRIVATE-", "fresh_1", "synthetic-secret", "100_55_1_1", "ps_id", "ps_key"} {
		if strings.Contains(line, secret) {
			t.Errorf("denial record contains %q", secret)
		}
	}
}

func TestMQTTStartupDeviceDiscovery403StopsBeforeConnecting(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	f.command.syncCycle = 0
	f.command.Host = "127.0.0.1"
	f.denyRequest = func(r *http.Request) bool {
		return strings.HasSuffix(r.URL.Path, "/getDeviceList")
	}
	err := f.command.MqttArgs(nil, nil)
	if iSolarCloud.ClassifyFailure(err) != iSolarCloud.FailureClassNonRecoverable || f.loginCalls != 1 {
		t.Fatalf("startup device discovery = %v, login count = %d", err, f.loginCalls)
	}
	assertCloudDenialLog(t, f.denialOutput.String(), "operation=startup_device_discovery",
		"endpoint=AppService.getDeviceList", "session_origin=fresh")
}

func TestDashboardTargetDiscoveryReports403AfterLogin(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	cmds.Api.cloudDenials.command = "GoSungrow ha install-dashboard"
	f.denyRequest = func(r *http.Request) bool {
		return strings.HasSuffix(r.URL.Path, "/getPsTreeMenu")
	}
	err := (&CmdHa{}).installManagedDashboard(nil, haDashboardInstallOptions{SupervisorToken: "private-supervisor-token"})
	if iSolarCloud.ClassifyFailure(err) != iSolarCloud.FailureClassNonRecoverable || f.loginCalls != 2 {
		t.Fatalf("dashboard discovery = %v, login count = %d", err, f.loginCalls)
	}
	line := f.denialOutput.String()
	for _, field := range []string{`command="GoSungrow ha install-dashboard"`, "operation=dashboard_discovery",
		"endpoint=WebIscmAppService.getPsTreeMenu", "status=403", "session_origin=fresh"} {
		if !strings.Contains(line, field) {
			t.Errorf("dashboard denial record omitted %q", field)
		}
	}
	if strings.Count(line, "iSolarCloud HTTP denial:") != 1 || strings.Contains(line, "private-supervisor-token") {
		t.Fatalf("unexpected dashboard denial record: %q", line)
	}
}

func TestMQTTPlantDetailProfiles(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	f.resultData = func(name, original string) string {
		if name == "getPsList" {
			return `{"pageList":[{"ps_id":"001_abc","ps_type":5},{"ps_id":"002","ps_type":2},{"ps_id":"003"},{"ps_id":"004","ps_type":"unknown"}]}`
		}
		return original
	}
	d := cmds.Api.SunGrow.NewSunGrowData()
	types, err := d.SetMQTTPlants()
	if err != nil {
		t.Fatal(err)
	}
	d.SetEndpoints("getPsDetail")
	if err := d.GetMQTTData(types, nil); err != nil {
		t.Fatal(err)
	}
	for id, profile := range map[string]float64{"001_abc": 1, "002": 0, "003": 0, "004": 0} {
		result, ok := d.Results["getPsDetail/"+id]
		if !ok {
			t.Fatalf("missing %s in %v", id, types)
		}
		data, err := json.Marshal(result.EndPoint.RequestRef())
		if err != nil {
			t.Fatal(err)
		}
		var req map[string]any
		if err := json.Unmarshal(data, &req); err != nil {
			t.Fatal(err)
		}
		for key, want := range map[string]any{"ps_id": id, "version_tag": profile, "is_get_ps_level_data": profile, "is_shut_down_flag": float64(1), "is_get_hm_info": float64(1), "is_get_household_pv_inverter_data": float64(1), "func_code": "1,2,5,6,7,8,9"} {
			if req[key] != want {
				t.Errorf("%s %s=%v want %v", id, key, req[key], want)
			}
		}
		// The transport removes empty optional flags before encryption.
		if req["valid_flag"] != "" && req["valid_flag"] != nil {
			t.Error("unexpected valid_flag")
		}
	}
}

func TestMQTTPlantDetailCompatibility(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	c := f.command
	c.endpoints = MqttEndPoints{"getPsDetail": {Include: []string{"virtual.100.p83102", "virtual.100.p83119"}, Exclude: []string{"virtual.100.p83119", "*.p83102_*"}}}
	const values = `{"p83102_map":{"value":"2.6","unit":"kWh"},"p83119_map":{"value":"0","unit":"kWh"},"today_energy":{"value":5,"unit":"kWh"}}`
	legacy := getPsDetail.Init(cmds.Api.SunGrow.ApiRoot)
	legacy.Request.PsId.SetString("100")
	body := []byte(`{"result_code":"1","result_msg":"success","result_data":` + values + "}")
	legacy = getPsDetail.Assert(legacy.SetResponse(body))
	if err := cmds.Api.SunGrow.ApiRoot.WebCacheWrite(legacy, body); err != nil {
		t.Fatal(err)
	}
	c.optionFetchSchedule = time.Minute
	oldBroker := &pvTestTransport{}
	old := pvCommand(t, oldBroker)
	old.endpoints = c.endpoints
	previous := legacy.GetData()
	previous.ProcessMap()
	if err := old.Update("getPsDetail", previous, true); err != nil {
		t.Fatal(err)
	}
	calls := 0
	f.resultData = func(name, original string) string {
		if name == "getPsDetailWithPsType" {
			calls++
			if calls == 1 {
				return values
			}
			return "{}"
		}
		return original
	}
	if err := c.Cron(); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || len(f.broker.publications) == 0 || !reflect.DeepEqual(oldBroker.publications, f.broker.publications) {
		t.Fatalf("calls=%d legacy=%v new=%v", calls, oldBroker.publications, f.broker.publications)
	}
	for _, p := range f.broker.publications {
		if !strings.Contains(p.topic, "p83102") || !p.retained {
			t.Errorf("unexpected publication %+v", p)
		}
	}
	c.optionFetchSchedule = -time.Second
	f.clock = f.clock.Add(5 * time.Minute)
	if err := c.Cron(); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || !reflect.DeepEqual(oldBroker.publications, f.broker.publications) {
		t.Fatalf("missing value changed publication: calls=%d publications=%v", calls, f.broker.publications)
	}
}

func TestDashboardRecoversDiscoveryAfterMetadataLogin(t *testing.T) {
	f := newMQTTRecoveryFixture(t)
	c := f.command
	c.DashboardEnabled = true
	devices, err := cmds.Api.SunGrow.GetDeviceList("100")
	if err != nil {
		t.Fatal(err)
	}
	c.Client.SungrowDevices = devices
	c.plantTopologies = make(map[string]iSolarCloud.PlantTopology)
	oldTrees, oldPoints := mqttLoadPlantTrees, mqttLoadDevicePoints
	t.Cleanup(func() { mqttLoadPlantTrees, mqttLoadDevicePoints = oldTrees, oldPoints })
	mqttLoadPlantTrees = func(*iSolarCloud.PlantTreeDiscovery) (iSolarCloud.PsTrees, error) {
		return nil, errors.New("need to login again")
	}
	c.refreshPlantTopologies(c.Client.SungrowDevices)
	if c.dashboardDiscovery != nil {
		t.Fatal("failed topology produced targets")
	}
	attempts, denials := 0, 0
	f.denyRequest = func(r *http.Request) bool {
		if filepath.Base(r.URL.Path) == "getPsTreeMenu" {
			denials++
			return true
		}
		return false
	}
	mqttLoadDevicePoints = func(d *iSolarCloud.PlantTreeDiscovery) (map[string]getDevicePointAttrs.Points, error) {
		attempts++
		if attempts == 1 {
			return nil, errors.New("need to login again 'er_token_login_invalid'")
		}
		return oldPoints(d)
	}
	before := f.loginCalls
	if err := c.retryStartupRecoverable("device point discovery", c.refreshPlantInventories); err != nil {
		t.Fatal(err)
	}
	if c.dashboardDiscovery == nil || denials != 1 || f.loginCalls != before+1 {
		t.Fatalf("missing discovery or excess requests: attempts=%d denials=%d logins=%d", attempts, denials, f.loginCalls-before)
	}
	if result := c.dashboardDiscovery.selectTargets(nil); result.reason != "" || len(result.targets) == 0 {
		t.Fatalf("inventory fallback failed: %+v", result)
	}
}
