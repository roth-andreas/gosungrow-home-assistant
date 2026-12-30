package iSolarCloud

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/api"
)

var ErrLiveUnsupported = errors.New("live data unavailable")
var errLive = errors.New("invalid live response")
var ErrLiveSession = errors.New("live session invalid")

type LiveDevice struct {
	Plant, Key, Serial, UUID string
	Code                     int64
}
type LiveClient struct {
	gateway    string
	generation uint64
	web        api.Web
	auth       api.RequestCommon
}

// Called only by the REST owner. Workers receive a value copy.
func (s *SunGrow) LiveClient(denied func(api.ForbiddenResponse)) LiveClient {
	if s == nil {
		return LiveClient{}
	}
	root := strings.TrimSuffix(s.ApiRoot.ServerUrl.String(), "/")
	client := LiveClient{gateway: "custom", generation: s.sessionGeneration}
	for _, host := range api.GatewayHosts() {
		if strings.EqualFold(root, "https://"+host) {
			client.gateway = host
			break
		}
	}
	if client.gateway == "custom" || s.NeedLogin || s.GetToken() == "" {
		return client
	}
	client.web = s.ApiRoot.WithoutCache().WithForbiddenResponseHandler(denied)
	client.web.ServerUrl = api.SetUrl(root)
	key := s.GetAppKey()
	if key == "" {
		key = DefaultApiAppKey
	}
	client.auth = api.RequestCommon{Appkey: key, Lang: "_en_US", SysCode: "200", Token: s.GetToken(), UserId: s.GetUserId()}.WithSessionEvidence(s.sessionOrigin, false)
	return client
}
func (c LiveClient) Gateway() string {
	if c.gateway == "" {
		return "unavailable"
	}
	return c.gateway
}
func (c LiveClient) Available() bool { return c.auth.Token != "" }
func (c LiveClient) SameSession(other LiveClient) bool {
	return c.generation == other.generation && c.gateway == other.gateway && c.auth == other.auth
}

// Only fixed local categories may cross the diagnostics boundary.
type liveFailure struct {
	stage, reason string
	cause         error
}

func (e liveFailure) Error() string { return e.stage + ": " + e.reason }
func (e liveFailure) Unwrap() error { return e.cause }
func LiveFailureDetails(err error) (string, string) {
	var failure liveFailure
	if errors.As(err, &failure) {
		return failure.stage, failure.reason
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "setup", "timeout"
	}
	return "setup", "failed"
}

type liveRequest struct {
	Start      string    `json:"start_time,omitempty"`
	End        string    `json:"end_time,omitempty"`
	Plant      string    `json:"ps_id,omitempty"`
	PlantLevel string    `json:"is_ps_level,omitempty"`
	UUIDs      *[]string `json:"uuid_list,omitempty"`
	Operation  string    `json:"operation_type,omitempty"`
	api.RequestCommon
	Service    string `json:"service,omitempty"`
	UUID       string `json:"uuid,omitempty"`
	Serial     string `json:"sn,omitempty"`
	DeviceType int    `json:"device_type,omitempty"`
	PointType  int    `json:"point_device_type,omitempty"`
	DeviceCode int64  `json:"device_code,omitempty"`
	Renew      *int   `json:"is_renew,omitempty"`
}

func (c LiveClient) call(ctx context.Context, name api.EndPointName, stage string, r liveRequest, out any) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !c.Available() {
		return liveFailure{"session", "unavailable", errLive}
	}
	r.RequestCommon = c.auth
	b, err := c.web.LiveRequest(ctx, name, r)
	if errors.Is(err, api.ErrHTTPForbidden) {
		return liveFailure{stage, "access_denied", ErrLiveUnsupported}
	}
	if err != nil {
		return liveFailure{stage, "transport_failed", errLive}
	}
	var res struct {
		api.ResponseCommon
		Data json.RawMessage `json:"result_data"`
	}
	if json.Unmarshal(b, &res) != nil {
		return liveFailure{stage, "invalid_response", errLive}
	}
	if res.ResultCode == "E00003" || res.ResultMsg == "er_token_login_invalid" {
		return liveFailure{stage, "session_invalid", ErrLiveSession}
	}
	if res.IsValid() != nil || len(res.Data) == 0 || string(res.Data) == "null" || json.Unmarshal(res.Data, out) != nil {
		return liveFailure{stage, "invalid_response", errLive}
	}
	return nil
}

type liveConfig struct {
	Code     json.Number
	URL      string   `json:"mqtt_url"`
	URLs     []string `json:"mqtt_url_list"`
	Username string   `json:"mqtt_username"`
	Password string   `json:"mqtt_password"`
	Key      string   `json:"mqtt_rsa_public_key"`
}
type LiveSource struct {
	closed                     bool
	client                     LiveClient
	device                     LiveDevice
	points                     map[int]bool
	broker, username, password string
	pub                        *rsa.PublicKey
}

func liveFlag(raw json.RawMessage) string {
	switch string(raw) {
	case "", "null":
		return "missing"
	case "1", `"1"`:
		return "1"
	case "0", `"0"`:
		return "0"
	default:
		return "other"
	}
}

func (c LiveClient) Prepare(ctx context.Context, d LiveDevice, report func(live, second, sw string)) (*LiveSource, error) {
	var support struct {
		Live   json.RawMessage `json:"is_support_live_data"`
		Second json.RawMessage `json:"is_support_second_level"`
		Switch json.RawMessage `json:"second_level_switch"`
	}
	req := liveRequest{UUID: d.UUID}
	if err := c.call(ctx, "checkSnSecondLevel", "support", req, &support); err != nil {
		return nil, err
	}
	live, second := liveFlag(support.Live), liveFlag(support.Second)
	if report != nil {
		report(live, second, liveFlag(support.Switch))
	}
	if live != "1" || second != "1" {
		return nil, liveFailure{"support", "unsupported", ErrLiveUnsupported}
	}
	var meta struct {
		Points []json.RawMessage `json:"second_data_all_point_list"`
	}
	if err := c.call(ctx, "getSecondDataPoint", "metadata", req, &meta); err != nil {
		return nil, err
	}
	source := &LiveSource{closed: liveFlag(support.Switch) == "0", client: c, device: d, points: liveMetadata(meta.Points)}
	if len(source.points) == 0 {
		return nil, liveFailure{"metadata", "no_compatible_points", ErrLiveUnsupported}
	}
	var cfg liveConfig
	if err := c.call(ctx, "getMqttConfigInfoByAppkey", "broker_configuration", liveRequest{Service: "getMqttConfigInfoByAppkey"}, &cfg); err != nil {
		return nil, err
	}
	if err := source.configureBroker(cfg); err != nil {
		return nil, err
	}
	return source, nil
}

func (s *LiveSource) configureBroker(cfg liveConfig) error {
	if cfg.Code != "1" {
		return liveFailure{"broker_configuration", "invalid_code", errLive}
	}
	if strings.TrimSpace(cfg.Username) == "" || cfg.Password == "" {
		return liveFailure{"broker_configuration", "missing_credentials", errLive}
	}
	pub := livePublicKey(cfg.Key)
	if pub == nil {
		return liveFailure{"broker_configuration", "invalid_public_key", errLive}
	}
	broker := cfg.brokerURL()
	if broker == "" {
		return liveFailure{"broker_validation", "no_valid_wss_broker", errLive}
	}
	s.broker, s.username, s.password, s.pub = broker, cfg.Username, cfg.Password, pub
	return nil
}

type LiveLease struct {
	Topic            string
	RenewAt, Expires time.Time
	zone             *time.Location
}

type subscriptionResult struct {
	Code    json.RawMessage
	Topic   json.RawMessage
	Minutes json.RawMessage `json:"subscribe_effective_minute"`
	Zone    json.RawMessage `json:"ps_time_zone"`
}

func subscriptionNumber(raw json.RawMessage) (json.Number, string) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", "missing"
	}
	var n json.Number
	if json.Unmarshal(raw, &n) != nil {
		return "", "malformed"
	}
	kind := "number:"
	if raw[0] == '"' {
		kind = "string:"
	}
	if len(n) > 16 {
		return n, kind + "oversized"
	}
	return n, kind + n.String()
}

func (r subscriptionResult) lease(start, now time.Time, zone *time.Location) (LiveLease, string, string) {
	code, codeInfo := subscriptionNumber(r.Code)
	duration, durationInfo := subscriptionNumber(r.Minutes)
	var topic, tz string
	topicInfo := "valid"
	switch {
	case len(r.Topic) == 0 || string(r.Topic) == "null":
		topicInfo = "missing"
	case json.Unmarshal(r.Topic, &topic) != nil:
		topicInfo = "malformed"
	case !liveTopic(topic):
		topicInfo = "invalid"
	}
	info := "code=" + codeInfo + " subscribe_effective_minute=" + durationInfo + " topic=" + topicInfo
	if code != "1" {
		return LiveLease{}, info, "invalid_code"
	}
	minutes, err := duration.Float64()
	if err != nil || minutes <= 0 || math.IsNaN(minutes) || minutes >= float64(math.MaxInt64)/float64(time.Minute) {
		return LiveLease{}, info, "invalid_duration"
	}
	if topicInfo != "valid" {
		return LiveLease{}, info, "invalid_topic"
	}
	if len(r.Zone) > 0 && json.Unmarshal(r.Zone, &tz) != nil {
		return LiveLease{}, info, "invalid_zone"
	}
	if tz != "" {
		hours, e := strconv.ParseFloat(strings.TrimPrefix(tz, "GMT"), 64)
		if e != nil || math.IsNaN(hours) || math.Abs(hours) > 14 || math.Trunc(hours*60) != hours*60 {
			return LiveLease{}, info, "invalid_zone"
		}
		zone = time.FixedZone(tz, int(hours*3600))
	}
	if zone == nil {
		return LiveLease{}, info, "invalid_zone"
	}
	lease := LiveLease{Topic: topic, zone: zone}
	ttl := time.Duration(minutes * float64(time.Minute))
	lease.Expires = start.Add(ttl)
	lease.RenewAt = start.Add(ttl - ttl/10)
	if !now.Before(lease.RenewAt) {
		return LiveLease{}, info, "expired_lease"
	}
	return lease, info, "accepted"
}

func (s *LiveSource) Subscribe(ctx context.Context, previous *LiveLease, report func(string)) (LiveLease, error) {
	var res subscriptionResult
	var zone *time.Location
	start := time.Now()
	renew := 0
	if previous != nil && start.Before(previous.Expires) {
		renew = 1
		zone = previous.zone
	}
	d := s.device
	req := liveRequest{Service: "reqSecondDataSubscribe", Serial: d.Serial, DeviceCode: d.Code, UUID: d.UUID, DeviceType: 14, PointType: 14, Renew: &renew}
	var lease LiveLease
	info := "code=unavailable subscribe_effective_minute=unavailable topic=unavailable"
	reason := ""
	err := s.client.call(ctx, "reqSecondDataSubscribe", "subscription", req, &res)
	if err != nil {
		_, reason = LiveFailureDetails(err)
	} else {
		lease, info, reason = res.lease(start, time.Now(), zone)
		if reason != "accepted" {
			err = liveFailure{"subscription", reason, errLive}
		}
	}
	if report != nil {
		field := func(present bool, kind string) string {
			if !present {
				return "missing"
			}
			return kind
		}
		report(fmt.Sprintf("reason=%s service=%s device_type=%d point_device_type=%d is_renew=%d sn=%s uuid=%s device_code=%s %s", reason, req.Service, req.DeviceType, req.PointType, *req.Renew, field(req.Serial != "", "string"), field(req.UUID != "", "string"), field(req.DeviceCode != 0, "number"), info))
	}
	return lease, err
}
