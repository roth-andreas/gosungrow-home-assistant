package iSolarCloud

import (
	"context"
	"encoding/json"
	"errors"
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
	web  api.Web
	auth api.RequestCommon
}

// Called only by the REST owner. Workers receive a value copy.
func (s *SunGrow) LiveClient(denied func(api.ForbiddenResponse)) LiveClient {
	if s == nil || s.NeedLogin || strings.TrimSuffix(s.ApiRoot.ServerUrl.String(), "/") != "https://gateway.isolarcloud.eu" || s.GetToken() == "" {
		return LiveClient{}
	}
	key := s.GetAppKey()
	if key == "" {
		key = DefaultApiAppKey
	}
	return LiveClient{s.ApiRoot.WithoutCache().WithForbiddenResponseHandler(denied), api.RequestCommon{Appkey: key, Lang: "_en_US", SysCode: "200", Token: s.GetToken(), UserId: s.GetUserId()}.WithSessionEvidence(s.sessionOrigin, false)}
}
func (c LiveClient) Available() bool                   { return c.auth.Token != "" }
func (c LiveClient) SameSession(other LiveClient) bool { return c.auth == other.auth }

type liveRequest struct {
	api.RequestCommon
	Service    string `json:"service,omitempty"`
	UUID       string `json:"uuid,omitempty"`
	Serial     string `json:"sn,omitempty"`
	DeviceType int    `json:"device_type,omitempty"`
	PointType  int    `json:"point_device_type,omitempty"`
	DeviceCode int64  `json:"device_code,omitempty"`
	Renew      *int   `json:"is_renew,omitempty"`
}

func (c LiveClient) call(ctx context.Context, name api.EndPointName, r liveRequest, out any) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !c.Available() {
		return ErrLiveUnsupported
	}
	r.RequestCommon = c.auth
	b, err := c.web.LiveRequest(ctx, name, r)
	if errors.Is(err, api.ErrHTTPForbidden) {
		return ErrLiveUnsupported
	}
	if err != nil {
		return errLive
	}
	var res struct {
		api.ResponseCommon
		Data json.RawMessage `json:"result_data"`
	}
	if json.Unmarshal(b, &res) != nil {
		return errLive
	}
	if res.ResultCode == "E00003" || res.ResultMsg == "er_token_login_invalid" {
		return ErrLiveSession
	}
	if res.IsValid() != nil || len(res.Data) == 0 || string(res.Data) == "null" || json.Unmarshal(res.Data, out) != nil {
		return errLive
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
	client LiveClient
	device LiveDevice
	points map[int]bool
	config liveConfig
}

func (c LiveClient) Prepare(ctx context.Context, d LiveDevice) (*LiveSource, error) {
	var support struct {
		Live    json.Number `json:"is_support_live_data"`
		Second  json.Number `json:"is_support_second_level"`
		Enabled json.Number `json:"second_level_switch"`
	}
	req := liveRequest{UUID: d.UUID}
	if err := c.call(ctx, "checkSnSecondLevel", req, &support); err != nil {
		return nil, err
	}
	if support.Live != "1" || support.Second != "1" || support.Enabled != "1" {
		return nil, ErrLiveUnsupported
	}
	var meta struct {
		Points []json.RawMessage `json:"second_data_all_point_list"`
	}
	if err := c.call(ctx, "getSecondDataPoint", req, &meta); err != nil {
		return nil, err
	}
	source := &LiveSource{client: c, device: d, points: liveMetadata(meta.Points)}
	if len(source.points) == 0 {
		return nil, ErrLiveUnsupported
	}
	if err := c.call(ctx, "getMqttConfigInfoByAppkey", liveRequest{Service: "getMqttConfigInfoByAppkey"}, &source.config); err != nil {
		return nil, err
	}
	if !source.config.valid() {
		return nil, ErrLiveUnsupported
	}
	return source, nil
}

type LiveLease struct {
	Topic            string
	RenewAt, Expires time.Time
	zone             *time.Location
}

func (s *LiveSource) Subscribe(ctx context.Context, previous *LiveLease) (LiveLease, error) {
	var res struct {
		Code    json.Number
		Topic   string
		Minutes json.Number `json:"subscribe_effective_minute"`
		Zone    string      `json:"ps_time_zone"`
	}
	var lease LiveLease
	start := time.Now()
	renew := 0
	if previous != nil && start.Before(previous.Expires) {
		renew = 1
		lease.zone = previous.zone
	}
	d := s.device
	req := liveRequest{Service: "reqSecondDataSubscribe", Serial: d.Serial, DeviceCode: d.Code, UUID: d.UUID, DeviceType: 14, PointType: 14, Renew: &renew}
	if err := s.client.call(ctx, "reqSecondDataSubscribe", req, &res); err != nil {
		return lease, err
	}
	minutes, err := res.Minutes.Float64()
	if err != nil || minutes <= 0 || math.IsNaN(minutes) || minutes >= float64(math.MaxInt64)/float64(time.Minute) || res.Code != "1" || !liveTopic(res.Topic) {
		return lease, errLive
	}
	if res.Zone != "" {
		hours, e := strconv.ParseFloat(strings.TrimPrefix(res.Zone, "GMT"), 64)
		if e != nil || math.IsNaN(hours) || math.Abs(hours) > 14 || math.Trunc(hours*60) != hours*60 {
			return lease, errLive
		}
		lease.zone = time.FixedZone(res.Zone, int(hours*3600))
	}
	ttl := time.Duration(minutes * float64(time.Minute))
	lease.Topic = res.Topic
	lease.Expires = start.Add(ttl)
	lease.RenewAt = start.Add(ttl - ttl/10)
	if lease.zone == nil || !time.Now().Before(lease.RenewAt) {
		return LiveLease{}, errLive
	}
	return lease, nil
}
