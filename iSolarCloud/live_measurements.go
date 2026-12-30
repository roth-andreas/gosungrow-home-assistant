package iSolarCloud

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/AppService/getDeviceList"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/AppService/queryDeviceList"
)

type LiveSnapshot struct {
	Measured, Received time.Time
	Points             map[int]float64
}
type liveUnit struct {
	raw, display string
	factor       float64
}

// The request language is fixed to English. Treat changed semantics as
// unavailable even if a point number and unit happen to match.
var liveNames = map[int]string{
	13003: "Total DC power", 13007: "Grid frequency", 13008: "Phase A current", 13009: "Phase B current", 13010: "Phase C current", 13011: "Total active power",
	13121: "Feed-in power", 13126: "Battery charging power", 13138: "Battery voltage", 13139: "Battery current", 13140: "Battery capacity", 13141: "Battery level (SOC)",
	13149: "Grid energy purchasing power", 13150: "Battery discharging power", 13157: "Phase A voltage", 13158: "Phase B voltage", 13159: "Phase C voltage",
}

var liveCatalog = map[int]liveUnit{
	13003: {"W", "kW", 1}, 13007: {"Hz", "Hz", 1}, 13008: {"A", "A", 1}, 13009: {"A", "A", 1}, 13010: {"A", "A", 1},
	13011: {"W", "kW", 1}, 13121: {"W", "kW", 1}, 13126: {"W", "kW", 1}, 13138: {"V", "V", 1}, 13139: {"A", "A", 1},
	13140: {"Wh", "kWh", 1}, 13141: {"", "%", 100}, 13149: {"W", "kW", 1}, 13150: {"W", "kW", 1},
	13157: {"V", "V", 1}, 13158: {"V", "V", 1}, 13159: {"V", "V", 1},
}

func liveMetadata(rows []json.RawMessage) map[int]bool {
	result := map[int]bool{}
	seen := map[int]bool{}
	for _, row := range rows {
		var p struct {
			ID      json.Number `json:"point_id"`
			Name    string      `json:"point_name"`
			Unit    string      `json:"point_data_unit"`
			Display string      `json:"show_unit"`
			Factor  json.Number `json:"coefficient"`
		}
		if json.Unmarshal(row, &p) != nil {
			continue
		}
		id, _ := strconv.Atoi(p.ID.String())
		expected, ok := liveCatalog[id]
		if !ok {
			continue
		}
		factor, _ := p.Factor.Float64()
		if seen[id] || !strings.EqualFold(strings.TrimSpace(p.Name), liveNames[id]) || expected != (liveUnit{p.Unit, p.Display, factor}) {
			delete(result, id)
		} else {
			result[id] = true
		}
		seen[id] = true
	}
	return result
}

func (s *LiveSource) measurement(plain []byte, zone *time.Location, at time.Time) (LiveSnapshot, error) {
	var m struct {
		PsID        json.RawMessage
		Sn, MsgTime string
		DataList    []struct {
			DevCode, DevType json.Number
			MsgTime          string
			Data             []json.RawMessage
		}
	}
	var snap LiveSnapshot
	if zone == nil || json.Unmarshal(plain, &m) != nil || strings.TrimSpace(m.Sn) != s.device.Serial {
		return snap, liveFailure{"decoding", "invalid_measurement", errLive}
	}
	var plant string
	if json.Unmarshal(m.PsID, &plant) != nil {
		var id json.Number
		if json.Unmarshal(m.PsID, &id) != nil {
			return snap, liveFailure{"decoding", "invalid_measurement", errLive}
		}
		plant = id.String()
	}
	if strings.TrimSpace(plant) != s.device.Plant {
		return snap, liveFailure{"decoding", "invalid_measurement", errLive}
	}
	stamp := liveStamp(m.MsgTime, zone, at)
	if stamp.IsZero() {
		return snap, liveFailure{"freshness", "invalid_or_expired_time", errLive}
	}
	var rows []json.RawMessage
	for _, g := range m.DataList {
		if g.DevCode.String() != strconv.FormatInt(s.device.Code, 10) || g.DevType != "14" {
			continue
		}
		if rows != nil || g.MsgTime != m.MsgTime || g.Data == nil {
			return snap, liveFailure{"decoding", "invalid_measurement", errLive}
		}
		rows = g.Data
	}
	return s.livePoints(rows, stamp, at)
}

func liveStamp(raw string, zone *time.Location, at time.Time) time.Time {
	stamp, err := time.ParseInLocation("20060102150405", raw, zone)
	if err != nil || stamp.Format("20060102150405") != raw || stamp.Add(-time.Hour).Format("20060102150405") == raw || stamp.Add(time.Hour).Format("20060102150405") == raw || stamp.After(at) || at.Sub(stamp) >= 45*time.Second {
		return time.Time{}
	}
	return stamp
}

func (s *LiveSource) livePoints(rows []json.RawMessage, stamp, at time.Time) (LiveSnapshot, error) {
	points := map[int]float64{}
	conflicts := map[int]bool{}
	for _, row := range rows {
		var p struct{ ID, Val json.Number }
		if json.Unmarshal(row, &p) != nil {
			continue
		}
		id, _ := strconv.Atoi(p.ID.String())
		if !s.points[id] || conflicts[id] {
			continue
		}
		val, err := p.Val.Float64()
		val *= liveCatalog[id].factor
		if err != nil || math.IsNaN(val) || math.IsInf(val, 0) || id == 13141 && (val < 0 || val > 100) {
			continue
		}
		if old, ok := points[id]; ok && old != val {
			delete(points, id)
			conflicts[id] = true
			continue
		}
		points[id] = val
	}
	if len(points) == 0 {
		return LiveSnapshot{}, liveFailure{"decoding", "no_usable_points", errLive}
	}
	return LiveSnapshot{stamp, at, points}, nil
}

// A hybrid can represent grid and storage only if it is the sole
// energy device in both discovery views. Never infer this from DC alone.
func LivePlantCoverage(top PlantTopology, inv PlantInventory, key string) bool {
	if !top.Complete || !inv.Available || inv.Conflict || top.Devices[key].DeviceType != 14 || inv.Devices[key].DeviceType != 14 {
		return false
	}
	auxiliary := func(kind int64) bool { return kind == 7 || kind == 11 || kind == 22 }
	for k, node := range top.Devices {
		if k != key && !auxiliary(node.DeviceType) {
			return false
		}
	}
	for k, d := range inv.Devices {
		if k != key && !auxiliary(d.DeviceType) {
			return false
		}
	}
	return true
}

// LivePlantDC requires complete producer coverage independent of the current readings.
func LivePlantDC(top PlantTopology, inv PlantInventory, key string) bool {
	if !top.Complete || !inv.Available || inv.Conflict {
		return false
	}
	producers := map[string]*producerCandidates{}
	for k, d := range inv.Devices {
		if !inventoryProducer(d) {
			continue
		}
		node, ok := top.Devices[k]
		if !ok || node.PsKey != k || node.DeviceType != d.DeviceType {
			return false
		}
		producers[k] = &producerCandidates{device: node}
	}
	leaves := producerLeaves(producers, top)
	if len(leaves) != 1 || leaves[0].device.PsKey != key {
		return false
	}
	for _, p := range inv.Devices[key].Points {
		if strings.TrimPrefix(p.Id.String(), "p") == "13003" {
			return true
		}
	}
	return false
}

// LiveInventoryProof contains no telemetry. It expires with the collection attempt.
type LiveInventoryProof struct {
	Reason                     string
	PV, Grid, Battery, SOC, AC bool
}

// VerifyLiveInventory compares independent plant-wide observations without
// inferring parentage or promoting a selected-device query to a plant total.
func VerifyLiveInventory(plant string, inv PlantInventory, discovered getDeviceList.Devices, rows []queryDeviceList.Device) LiveInventoryProof {
	reject := func(reason string) LiveInventoryProof { return LiveInventoryProof{Reason: reason} }
	if plant == "" || !inv.Available || inv.Conflict || len(inv.Devices) == 0 {
		return reject("inventory_unverified")
	}
	seen := map[string]bool{}
	for _, d := range discovered {
		if d.PsId.String() == "" {
			return reject("missing_plant")
		}
		if d.PsId.String() != plant {
			continue
		}
		key := d.PsKey.String()
		if key == "" || seen[key] || inv.Devices[key].DeviceType != d.DeviceType.Value() {
			return reject("discovery_conflict")
		}
		seen[key] = true
	}
	if len(seen) != len(inv.Devices) || len(rows) != len(seen) {
		return reject("inventory_incomplete")
	}
	points := map[string]bool{}
	hybrid := false
	for _, d := range rows {
		key, kind := d.PsKey.String(), d.DeviceType.Value()
		if d.PsId.String() != plant || !seen[key] || inv.Devices[key].DeviceType != kind {
			return reject("query_conflict")
		}
		delete(seen, key)
		if kind == 22 {
			continue
		}
		if kind != 14 || hybrid {
			return reject("additional_device")
		}
		hybrid = true
		for _, p := range d.PointData {
			points[strings.TrimPrefix(p.PointId.String(), "p")] = true
		}
	}
	if !hybrid {
		return reject("missing_hybrid")
	}
	return LiveInventoryProof{Reason: "inventory_verified", AC: points["13011"], PV: points["13003"], SOC: points["13141"], Grid: points["13149"] && points["13121"], Battery: points["13150"] && points["13126"]}
}
