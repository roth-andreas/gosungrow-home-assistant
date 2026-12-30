package iSolarCloud

import (
	"context"
	"encoding/json"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/api"
)

// LiveActivation belongs to one continuous demand session, not a connection.
type LiveActivation struct {
	requested       atomic.Int64 // Unix nanoseconds of the single activation request
	snapshotStarted atomic.Bool
}

type livePlantState struct {
	Code        json.RawMessage `json:"code"`
	Live        json.RawMessage `json:"is_support_live_data"`
	Remote      json.RawMessage `json:"live_data_remote_control_status"`
	Over        json.RawMessage `json:"overFlag"`
	Total       json.RawMessage `json:"secondCount"`
	Unsupported json.RawMessage `json:"noSecondCount"`
	Busy        json.RawMessage `json:"operationCount"`
	Open        json.RawMessage `json:"opened"`
	Closed      json.RawMessage `json:"closed"`
}

func liveCount(raw json.RawMessage) int {
	var n json.Number
	if json.Unmarshal(raw, &n) != nil {
		return -1
	}
	v, err := strconv.ParseUint(n.String(), 10, 31)
	if err != nil {
		return -1
	}
	return int(v)
}

func (p livePlantState) state() string {
	total, busy, open, closed := liveCount(p.Total), liveCount(p.Busy), liveCount(p.Open), liveCount(p.Closed)
	if total <= 0 || busy < 0 || open < 0 || closed < 0 || liveCount(p.Unsupported) != 0 || open > total || closed > total-open {
		return "invalid_counts"
	}
	if busy > 0 {
		return "pending"
	}
	if open+closed != total {
		return "invalid_counts"
	}
	if open == total {
		return "open"
	}
	return "closed"
}

func (s *LiveSource) EnsureActive(ctx context.Context, session *LiveActivation, report func(string)) error {
	if !s.closed {
		return ctx.Err()
	}
	return s.activate(ctx, session, report, func(ctx context.Context) error {
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		}
	})
}

func (s *LiveSource) activate(ctx context.Context, session *LiveActivation, report func(string), wait func(context.Context) error) error {
	fail := func(reason string) error { return liveFailure{"activation", reason, errLive} }
	if session == nil || s.device.Plant == "" {
		return fail("missing_context")
	}
	req := liveRequest{Plant: s.device.Plant}
	call := func(name api.EndPointName, r liveRequest) (livePlantState, error) {
		var p livePlantState
		err := s.client.call(ctx, name, "activation", r, &p)
		if err == nil && (p.Code != nil || name == "switchLiveData") && liveFlag(p.Code) != "1" {
			err = fail("rejected")
		}
		return p, err
	}
	support, err := call("checkSnSecondLevel", liveRequest{Plant: req.Plant, PlantLevel: "1"})
	if err != nil {
		return err
	}
	if liveFlag(support.Live) != "1" || liveFlag(support.Remote) != "1" {
		return liveFailure{"activation", "plant_unavailable", ErrLiveUnsupported}
	}
	limit, err := call("getOverTimeFlagByuuidsOrPsId", req)
	if err != nil {
		return err
	}
	if liveFlag(limit.Over) != "0" {
		return fail("time_restricted")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	for first := true; ; first = false {
		counts, err := call("getVariousCount", req)
		if ctx.Err() != nil {
			return fail("poll_ended")
		}
		if err != nil {
			return err
		}
		switch counts.state() {
		case "open":
			report("open")
			return nil
		case "closed":
			if first {
				if !session.requested.CompareAndSwap(0, time.Now().UnixNano()) {
					return fail("already_attempted")
				}
				report("requesting")
				_, err = call("switchLiveData", liveRequest{Plant: req.Plant, UUIDs: &[]string{}, Operation: "1"})
				if err != nil {
					return err
				}
			}
		case "pending":
			if first {
				report("pending")
			}
		default:
			return fail("invalid_counts")
		}
		if wait(ctx) != nil {
			return fail("poll_ended")
		}
	}
}
