package getPsDetailWithPsType

import (
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/api"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/api/GoStruct"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/api/GoStruct/valueTypes"
)

const Url = "/v1/powerStationService/getPsDetailWithPsType"
const EndPointName = "AppService.getPsDetailWithPsType"
const Disabled = false

type RequestData struct {
	PsId        string `json:"ps_id" required:"true"`
	VersionTag  int    `json:"version_tag"`
	LevelData   int    `json:"is_get_ps_level_data"`
	ShutDown    int    `json:"is_shut_down_flag"`
	HMInfo      int    `json:"is_get_hm_info"`
	HouseholdPV int    `json:"is_get_household_pv_inverter_data"`
	FuncCode    string `json:"func_code"`
}

func NewRequest(id string, plantType int64) RequestData {
	r := RequestData{PsId: id, ShutDown: 1, HMInfo: 1, HouseholdPV: 1, FuncCode: "1,2,5,6,7,8,9"}
	switch plantType {
	case 1, 3, 4, 5, 6, 8, 10, 11, 13, 14:
		r.VersionTag, r.LevelData = 1, 1
	}
	return r
}

func (r RequestData) IsValid() error {
	if r.PsId == "" {
		return errors.New("missing ps_id")
	}
	return nil
}

func (r RequestData) Help() string { return "" }

type ResultData struct {
	CurrPower           valueTypes.UnitValue `json:"curr_power"`
	TodayEnergy         valueTypes.UnitValue `json:"today_energy" PointId:"today_energy" PointUpdateFreq:"UpdateFreqDay"`
	TotalEnergy         valueTypes.UnitValue `json:"total_energy" PointId:"total_energy" PointUpdateFreq:"UpdateFreqTotal"`
	P83102Map           valueTypes.UnitValue `json:"p83102_map" PointId:"p83102" PointName:"Energy Purchased" PointVirtual:"true"`
	P83118Map           valueTypes.UnitValue `json:"p83118_map" PointId:"p83118" PointName:"Energy Used" PointVirtual:"true"`
	P83119Map           valueTypes.UnitValue `json:"p83119_map" PointId:"p83119" PointName:"Energy Feed-In" PointVirtual:"true"`
	P83120Map           valueTypes.UnitValue `json:"p83120_map" PointId:"p83120" PointName:"Energy Battery Charge" PointVirtual:"true"`
	PVPower             valueTypes.UnitValue `json:"pv_power_map" PointId:"pv_power_map" PointVirtual:"true" PointUpdateFreq:"UpdateFreq5Mins"`
	LoadPower           valueTypes.UnitValue `json:"load_power_map" PointId:"load_power_map" PointVirtual:"true" PointUpdateFreq:"UpdateFreq5Mins"`
	GridPower           valueTypes.UnitValue `json:"power_grid_power_map" PointId:"power_grid_power_map" PointVirtual:"true" PointUpdateFreq:"UpdateFreq5Mins"`
	BatteryPower        valueTypes.UnitValue `json:"charging_discharging_power_map" PointId:"charging_discharging_power_map" PointVirtual:"true" PointUpdateFreq:"UpdateFreq5Mins"`
	BatteryLevel        valueTypes.UnitValue `json:"battery_level_percent" PointId:"battery_level_percent" PointVirtual:"true" PointUpdateFreq:"UpdateFreq5Mins"`
	StorageInverterData []Inverter           `json:"storage_inverter_data" DataTable:"false"`
}
type Inverter struct {
	timestamps map[string]time.Time
	GoStruct   GoStruct.GoStruct    `json:"-" PointIdReplace:"true" PointIdFrom:"PsKey" PointDeviceFrom:"PsKey"`
	PsKey      valueTypes.PsKey     `json:"ps_key" PointIgnore:"true"`
	P13003Map  valueTypes.UnitValue `json:"p13003_map" PointId:"p13003" PointName:"PV Power To Load" PointDeviceFrom:"PsKey" PointUpdateFreq:"UpdateFreq5Mins" PointVirtual:"true" PointVirtualShift:"3"`
	P13011Map  valueTypes.UnitValue `json:"p13011_map" PointId:"p13011" PointDeviceFrom:"PsKey" PointUpdateFreq:"UpdateFreq5Mins" PointVirtual:"true" PointVirtualShift:"3"`
	P13119Map  valueTypes.UnitValue `json:"p13119_map" PointId:"p13119" PointName:"Load Power" PointDeviceFrom:"PsKey" PointUpdateFreq:"UpdateFreq5Mins" PointVirtual:"true" PointVirtualShift:"3"`
	P13121Map  valueTypes.UnitValue `json:"p13121_map" PointId:"p13121" PointName:"PV Power To Grid" PointDeviceFrom:"PsKey" PointUpdateFreq:"UpdateFreq5Mins" PointVirtual:"true" PointVirtualShift:"3"`
	P13126Map  valueTypes.UnitValue `json:"p13126_map" PointId:"p13126" PointName:"PV Power To Battery" PointDeviceFrom:"PsKey" PointUpdateFreq:"UpdateFreq5Mins" PointVirtual:"true" PointVirtualShift:"3"`
	P13149Map  valueTypes.UnitValue `json:"p13149_map" PointId:"p13149" PointName:"Grid Power To Load" PointDeviceFrom:"PsKey" PointUpdateFreq:"UpdateFreq5Mins" PointVirtual:"true" PointVirtualShift:"3"`
	P13150Map  valueTypes.UnitValue `json:"p13150_map" PointId:"p13150" PointDeviceFrom:"PsKey" PointUpdateFreq:"UpdateFreq5Mins" PointVirtual:"true" PointVirtualShift:"3"`
	P13141     valueTypes.UnitValue `json:"p13141" PointName:"Battery Charge Percent" PointUnit:"%" PointIcon:"mdi:battery" PointDeviceFrom:"PsKey" PointUpdateFreq:"UpdateFreq5Mins" PointVirtual:"true" PointVirtualShift:"3"`
	P13142     valueTypes.UnitValue `json:"p13142" PointName:"Battery Health" PointUnit:"%" PointDeviceFrom:"PsKey" PointUpdateFreq:"UpdateFreq5Mins" PointVirtual:"true" PointVirtualShift:"3"`
}

func (row *Inverter) points() map[string]*valueTypes.UnitValue {
	return map[string]*valueTypes.UnitValue{"p13003": &row.P13003Map, "p13011": &row.P13011Map, "p13119": &row.P13119Map, "p13121": &row.P13121Map, "p13126": &row.P13126Map, "p13149": &row.P13149Map, "p13150": &row.P13150Map, "p13141": &row.P13141, "p13142": &row.P13142}
}

// A scalar in the base block has no implicit unit or percentage scale.
func deviceReading(fields map[string]json.RawMessage, id string, base bool) valueTypes.UnitValue {
	percent := id == "p13141" || id == "p13142"
	key := id
	if !base && !percent {
		key += "_map"
	}
	var v struct {
		Value json.Number
		Unit  string
	}
	if base || percent {
		if json.Unmarshal(fields[key], &v.Value) != nil {
			return valueTypes.UnitValue{}
		}
		if !base {
			v.Unit = "%"
		} else if json.Unmarshal(fields[id+"_unit"], &v.Unit) != nil {
			return valueTypes.UnitValue{}
		}
	} else if json.Unmarshal(fields[key], &v) != nil {
		return valueTypes.UnitValue{}
	}
	n, err := v.Value.Float64()
	if err != nil {
		return valueTypes.UnitValue{}
	}
	if percent {
		if v.Unit != "%" || n < 0 || n > 100 {
			return valueTypes.UnitValue{}
		}
		return valueTypes.SetUnitValueFloat("%", "", n)
	}
	switch v.Unit {
	case "W":
		n /= 1000
	case "kW":
	case "MW":
		n *= 1000
	default:
		return valueTypes.UnitValue{}
	}
	if math.IsInf(n, 0) {
		return valueTypes.UnitValue{}
	}
	return valueTypes.SetUnitValueFloat("kW", "Power", n)
}

func inverterRows(fields map[string]json.RawMessage) []Inverter {
	var rows []Inverter
	index := map[string]int{}
	conflicts := map[[2]string]bool{}
	for _, block := range []string{"storage_inverter_data", "storage_inverter_base_data"} {
		var rawRows []json.RawMessage
		if json.Unmarshal(fields[block], &rawRows) != nil {
			continue
		}
		for _, raw := range rawRows {
			var row map[string]json.RawMessage
			var key valueTypes.PsKey
			if json.Unmarshal(raw, &row) != nil || json.Unmarshal(row["ps_key"], &key) != nil || key.Value() == "" {
				continue
			}
			i, ok := index[key.Value()]
			if !ok {
				i = len(rows)
				index[key.Value()] = i
				rows = append(rows, Inverter{PsKey: key})
			}
			var stamp valueTypes.DateTime
			_ = json.Unmarshal(row["update_time"], &stamp)
			for id, dst := range rows[i].points() {
				identity := [2]string{key.Value(), id}
				if conflicts[identity] {
					continue
				}
				v := deviceReading(row, id, block == "storage_inverter_base_data")
				if !v.Valid {
					continue
				}
				if dst.Valid && dst.Value() != v.Value() {
					conflicts[identity] = true
					*dst = valueTypes.UnitValue{}
					continue
				}
				*dst = v
				if !stamp.IsZero() {
					if rows[i].timestamps == nil {
						rows[i].timestamps = map[string]time.Time{}
					}
					rows[i].timestamps[id] = stamp.Time
				}
			}
		}
	}
	return rows
}

func (r ResultData) IsValid() error { return nil }

// Decode each field independently. Nested summary maps have a different scope.
func (r *ResultData) UnmarshalJSON(b []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b, &fields); err != nil {
		return err
	}
	*r = ResultData{}
	var level json.Number
	if json.Unmarshal(fields["battery_level_percent"], &level) == nil {
		if n, err := level.Float64(); err == nil && n >= 0 && n <= 100 {
			r.BatteryLevel = valueTypes.SetUnitValueFloat("%", "", n)
		}
	}
	for key, dst := range map[string]*valueTypes.UnitValue{
		"curr_power": &r.CurrPower, "pv_power_map": &r.PVPower, "load_power_map": &r.LoadPower,
		"power_grid_power_map": &r.GridPower, "charging_discharging_power_map": &r.BatteryPower,
	} {
		decodeMeasure(fields[key], dst, "W", "kW", "MW")
	}
	for key, dst := range map[string]*valueTypes.UnitValue{
		"today_energy": &r.TodayEnergy, "total_energy": &r.TotalEnergy,
		"p83102_map": &r.P83102Map, "p83118_map": &r.P83118Map, "p83119_map": &r.P83119Map, "p83120_map": &r.P83120Map,
	} {
		decodeMeasure(fields[key], dst, "Wh", "kWh", "MWh")
	}
	r.StorageInverterData = inverterRows(fields)
	return nil
}

func decodeMeasure(raw json.RawMessage, dst *valueTypes.UnitValue, units ...string) {
	var m struct {
		Value json.Number
		Unit  string
	}
	if json.Unmarshal(raw, &m) != nil {
		return
	}
	if _, err := m.Value.Float64(); err != nil {
		return
	}
	for _, u := range units {
		if m.Unit == u {
			_ = json.Unmarshal(raw, dst)
			return
		}
	}
}

func (e EndPoint) GetData() api.DataMap { return e.PlantData(nil) }

// PlantData admits only device rows verified against this plant's current inventory.
func (e EndPoint) PlantData(known func(string) bool) api.DataMap {
	id := e.Request.PsId
	rows := e.Response.ResultData.StorageInverterData
	e.Response.ResultData.StorageInverterData = nil
	times := map[string]map[string]time.Time{}
	for _, row := range rows {
		if known != nil && known(row.PsKey.Value()) {
			times[row.PsKey.Value()] = row.timestamps
			e.Response.ResultData.StorageInverterData = append(e.Response.ResultData.StorageInverterData, row)
		}
	}
	dm := api.NewDataMap()
	dm.StructToDataMapAs(e, id, GoStruct.NewEndPointPath(id), "getPsDetail")
	for index, points := range []map[string]*GoStruct.Reflect{dm.StructMap.Map, dm.StructMap.VirtualMap} {
		for key, point := range points {
			// New plant readings have a single virtual publication identity.
			if index == 0 {
				switch point.DataStructure.PointId {
				case "pv_power_map", "load_power_map", "power_grid_power_map", "charging_discharging_power_map", "battery_level_percent":
					delete(points, key)
					continue
				}
			}
			// The reflection scanner also indexes absent UnitValue fields.
			if point.Value.Length() == 0 || point.Value.GetUnit() == "" || !point.Value.First().Valid {
				delete(points, key)
				continue
			}
			point.Source = GoStruct.MeasurementSource{
				Endpoint: EndPointName, PsID: id, PointID: point.DataStructure.PointId,
				PointName: point.DataStructure.PointName, Unit: point.Value.GetUnit(),
				NumericValid: true, Timestamp: dm.TimeStamp,
			}
			if point.DataStructure.PointDeviceFrom == "PsKey" {
				point.Source.PsKey = point.DataStructure.PointDevice
				if t := times[point.Source.PsKey][point.Source.PointID]; !t.IsZero() {
					point.Source.Timestamp = t
					point.DataStructure.PointTimestamp = t
				}
			}
		}
	}
	return dm
}
