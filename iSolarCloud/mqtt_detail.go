package iSolarCloud

import (
	"math"

	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/AppService/getDeviceList"
	detail "github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/AppService/getPsDetailWithPsType"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/AppService/getPsList"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/api"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/api/GoStruct/valueTypes"
)

// SetMQTTPlants obtains IDs and request profiles from the same plant-list response.
func (d *SunGrowData) SetMQTTPlants() (map[string]int64, error) {
	ep := d.sunGrow.GetByStruct(getPsList.EndPointName, nil, DefaultCacheTimeout)
	if d.sunGrow.Error != nil {
		return nil, d.sunGrow.Error
	}
	list := getPsList.AssertResultData(ep)
	var ids valueTypes.PsIds = list.GetPsIds()
	d.Request.SetPSIDs(ids.Strings())
	types := make(map[string]int64)
	for _, p := range list.PageList {
		types[p.PsId.String()] = p.PsType.Value()
	}
	return types, nil
}

func (d *SunGrowData) GetMQTTData(types map[string]int64, devices getDeviceList.Devices) error {
	owners := make(map[string]string)
	for _, device := range devices {
		key := device.PsKey.Value()
		if _, exists := owners[key]; exists {
			owners[key] = ""
			continue
		}
		owners[key] = device.PsId.String()
	}
	for _, name := range d.endPoints {
		if name != "getPsDetail" {
			if err := d.GetDataSingle(name); err != nil {
				return err
			}
			continue
		}
		for _, plant := range d.Request.GetPSIDs() {
			id := plant.String()
			ep := d.sunGrow.GetByStruct(detail.EndPointName, detail.NewRequest(id, types[id]), d.cacheTimeout)
			if d.sunGrow.Error != nil {
				return d.sunGrow.Error
			}
			result := SunGrowDataResult{EndPointArea: ep.GetArea(), EndPointName: "getPsDetail", EndPoint: ep}
			result.Response.Data = detail.Assert(ep).PlantData(func(key string) bool { return key != "" && owners[key] == id })
			d.Results[name+"/"+id] = result
		}
		if err := d.Process(); err != nil {
			return err
		}
	}
	for _, plant := range d.Request.GetPSIDs() {
		id := plant.String()
		details, ok := d.Results["getPsDetail/"+id]
		if !ok {
			continue
		}
		query := d.Results["queryDeviceList/"+id]
		preferDeviceReadings(details.Response.Data, query.Response.Data)
	}
	return nil
}

// Resolve duplicate device points before filtering, independently of endpoint order.
func preferDeviceReadings(details, query api.DataMap) {
	for path, entries := range details.Map {
		e := entries.GetEntry(api.LastEntry)
		if e == nil || e.Current == nil || e.Current.Source.PsKey == "" {
			continue
		}
		src := e.Current.Source
		virtual := "virtual." + src.PsKey + "." + src.PointID
		other := query.Map[virtual].GetEntry(api.LastEntry)
		if other == nil || other.Current == nil {
			continue
		}
		q := other.Current.Source
		if q.PsID != src.PsID || q.PsKey != src.PsKey || q.Derived {
			continue
		}
		_, valid := plantPowerKilowatts(other)
		if e.Value.Unit() == "%" {
			n := other.Value.ValueFloat()
			valid = q.NumericValid && other.Value.Valid && other.Value.Unit() == "%" && !math.IsNaN(n) && n >= 0 && n <= 100
		}
		if valid {
			delete(details.Map, path)
		} else {
			delete(query.Map, virtual)
		}
	}
}
