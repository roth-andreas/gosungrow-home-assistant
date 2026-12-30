package iSolarCloud

import (
	"context"
	"encoding/json"
	"strconv"
	"time"
)

const snapshotLayout = "20060102150405"

func snapshotDue(request, now time.Time) time.Time {
	if request.IsZero() {
		return now
	}
	tick := request.Truncate(10 * time.Second)
	if tick.Before(request) {
		tick = tick.Add(10 * time.Second)
	}
	return tick.Add(3 * time.Second)
}

func (s *LiveSource) snapshotRequest(end time.Time) liveRequest {
	d := s.device
	return liveRequest{Service: "getHisSecondData", UUID: d.UUID, Serial: d.Serial, DeviceCode: d.Code, DeviceType: 14,
		Start: end.Add(-30 * time.Second).Format(snapshotLayout), End: end.Format(snapshotLayout)}
}

type historyResponse struct {
	Code json.RawMessage
	Rows []json.RawMessage `json:"second_data_list"`
}

// The history request is device-scoped. Do not combine partial rows, even
// when their timestamps match. MQTT keeps its stricter envelope requirements.
func (s *LiveSource) newestHistory(rows []json.RawMessage, zone *time.Location, request, at time.Time, eligible func(map[int]float64) bool) LiveSnapshot {
	var best LiveSnapshot
	for _, raw := range rows {
		var row struct {
			PsID     json.RawMessage
			Sn       string
			UUID     json.Number
			MsgTime  json.Number
			DataList []struct {
				DevCode, DevType, MsgTime json.Number
				Data                      []json.RawMessage
			}
		}
		if json.Unmarshal(raw, &row) != nil || len(row.DataList) != 1 || row.Sn != "" && row.Sn != s.device.Serial || row.UUID != "" && row.UUID.String() != s.device.UUID {
			continue
		}
		if row.PsID != nil {
			var id string
			if json.Unmarshal(row.PsID, &id) != nil {
				id = string(row.PsID)
			}
			if id != s.device.Plant {
				continue
			}
		}
		g := row.DataList[0]
		if g.DevCode != "" && g.DevCode.String() != strconv.FormatInt(s.device.Code, 10) || g.DevType != "" && g.DevType != "14" || g.MsgTime != "" && g.MsgTime != row.MsgTime {
			continue
		}
		stamp := liveStamp(row.MsgTime.String(), zone, at)
		if !stamp.After(best.Measured) || stamp.Before(request.Truncate(time.Second)) || at.Sub(stamp) > 15*time.Second {
			continue
		}
		snap, err := s.livePoints(g.Data, stamp, at)
		if err == nil && eligible(snap.Points) {
			best = snap
		}
	}
	return best
}

// Bootstrap is optional. Its context is independent of MQTT setup and
// expires with demand or the original lease, whichever ends first.
func (s *LiveSource) Bootstrap(parent context.Context, lease LiveLease, session *LiveActivation, eligible func(map[int]float64) bool) (LiveSnapshot, string) {
	if session == nil || lease.zone == nil || parent.Err() != nil || !session.snapshotStarted.CompareAndSwap(false, true) {
		return LiveSnapshot{}, "skipped"
	}
	ctx, cancel := context.WithDeadline(parent, lease.Expires)
	defer cancel()
	var request time.Time
	if ns := session.requested.Load(); ns != 0 {
		request = time.Unix(0, ns)
	}
	due := snapshotDue(request, time.Now())
	for attempt := 0; attempt < 3; attempt++ {
		select {
		case <-ctx.Done():
			return LiveSnapshot{}, "cancelled"
		case <-time.After(time.Until(due)):
		}
		now := time.Now()
		due = now.Add(2 * time.Second)
		var response historyResponse
		err := s.client.call(ctx, "getHisSecondData", "snapshot", s.snapshotRequest(now.In(lease.zone)), &response)
		if ctx.Err() != nil {
			return LiveSnapshot{}, "cancelled"
		}
		if err != nil {
			_, reason := LiveFailureDetails(err)
			return LiveSnapshot{}, reason
		}
		if liveFlag(response.Code) != "1" {
			return LiveSnapshot{}, "rejected"
		}
		snap := s.newestHistory(response.Rows, lease.zone, request, time.Now(), eligible)
		if !snap.Measured.IsZero() {
			return snap, "received"
		}
	}
	return LiveSnapshot{}, "no_fresh_data"
}
