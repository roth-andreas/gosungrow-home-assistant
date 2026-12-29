package api

import (
	"context"
	"net/http"
)

// Live requests share the wire protocol, but have no file cache, trace or
// access to the mutable authentication recovery state.
type wireEndpoint interface {
	GetArea() AreaName
	GetName() EndPointName
	GetUrl() EndPointUrl
	IsRequestValid() error
	RequestRef() interface{}
}
type liveEndpoint struct {
	name    EndPointName
	request any
}

func (e liveEndpoint) GetArea() AreaName     { return "AppService" }
func (e liveEndpoint) GetName() EndPointName { return e.name }
func (e liveEndpoint) GetUrl() EndPointUrl {
	switch e.name {
	case "getOverTimeFlagByuuidsOrPsId", "getVariousCount", "switchLiveData":
		return SetUrl("/v1/devService/secondLevelData/" + e.name.String())
	}
	return SetUrl("/v1/commonService/" + e.name.String())
}
func (e liveEndpoint) IsRequestValid() error { return nil }
func (e liveEndpoint) RequestRef() any       { return e.request }

func (w Web) LiveRequest(ctx context.Context, name EndPointName, request any) ([]byte, error) {
	w.Body, w.Error, w.liveContext = nil, nil, ctx
	w.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return w.getApi(liveEndpoint{name, request})
}
