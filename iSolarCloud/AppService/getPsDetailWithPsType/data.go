package getPsDetailWithPsType

import (
	"encoding/json"
	"errors"
	"math"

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
	StorageInverterData []Inverter           `json:"storage_inverter_data" DataTable:"false"`
}
type Inverter struct {
	GoStruct GoStruct.GoStruct `json:"-" PointIdReplace:"true" PointIdFrom:"PsKey" PointDeviceFrom:"PsKey"`
	PsKey    valueTypes.PsKey  `json:"ps_key" PointIgnore:"true"`
	P13141   valueTypes.Float  `json:"p13141" PointName:"Battery Charge Percent" PointUnit:"%" PointIcon:"mdi:battery" PointDeviceFrom:"PsKey" PointUpdateFreq:"UpdateFreq5Mins" PointVirtual:"true" PointVirtualShift:"3"`
}

func (r ResultData) IsValid() error { return nil }

// Decode each field independently. Nested summary maps have a different scope.
func (r *ResultData) UnmarshalJSON(b []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b, &fields); err != nil {
		return err
	}
	*r = ResultData{}
	for key, dst := range map[string]*valueTypes.UnitValue{
		"curr_power": &r.CurrPower, "today_energy": &r.TodayEnergy, "total_energy": &r.TotalEnergy,
		"p83102_map": &r.P83102Map, "p83118_map": &r.P83118Map, "p83119_map": &r.P83119Map, "p83120_map": &r.P83120Map,
	} {
		var v struct {
			Value json.Number
			Unit  string
		}
		if json.Unmarshal(fields[key], &v) != nil {
			continue
		}
		if _, err := v.Value.Float64(); err != nil {
			continue
		}
		switch v.Unit {
		case "W", "kW", "MW":
			if key != "curr_power" {
				continue
			}
		case "Wh", "kWh", "MWh":
			if key == "curr_power" {
				continue
			}
		default:
			continue
		}
		_ = json.Unmarshal(fields[key], dst)
	}
	var rows []json.RawMessage
	if json.Unmarshal(fields["storage_inverter_data"], &rows) == nil {
		for _, raw := range rows {
			var row Inverter
			if json.Unmarshal(raw, &row) == nil && row.PsKey.String() != "" && row.P13141.Valid && !math.IsNaN(row.P13141.Value()) && !math.IsInf(row.P13141.Value(), 0) {
				r.StorageInverterData = append(r.StorageInverterData, row)
			}
		}
	}
	return nil
}

func (e EndPoint) GetData() api.DataMap { return e.PlantData(nil) }

// PlantData admits only device rows verified against this plant's current inventory.
func (e EndPoint) PlantData(known func(string) bool) api.DataMap {
	id := e.Request.PsId
	rows := e.Response.ResultData.StorageInverterData
	e.Response.ResultData.StorageInverterData = nil
	seen := make(map[string]float64)
	conflicts := make(map[string]bool)
	for _, row := range rows {
		key := row.PsKey.Value()
		if v, ok := seen[key]; ok && v != row.P13141.Value() {
			conflicts[key] = true
		}
		seen[key] = row.P13141.Value()
	}
	for _, row := range rows {
		key := row.PsKey.Value()
		if _, present := seen[key]; present && !conflicts[key] && known != nil && known(key) {
			delete(seen, key)
			e.Response.ResultData.StorageInverterData = append(e.Response.ResultData.StorageInverterData, row)
		}
	}
	dm := api.NewDataMap()
	dm.StructToDataMapAs(e, id, GoStruct.NewEndPointPath(id), "getPsDetail")
	for _, points := range []map[string]*GoStruct.Reflect{dm.StructMap.Map, dm.StructMap.VirtualMap} {
		for key, point := range points {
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
			if point.DataStructure.PointId == "p13141" {
				point.Source.PsKey = point.DataStructure.PointDevice
			}
		}
	}
	return dm
}
