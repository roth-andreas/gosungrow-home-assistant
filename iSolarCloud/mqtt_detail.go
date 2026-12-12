package iSolarCloud

import (
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/AppService/getDeviceList"
	detail "github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/AppService/getPsDetailWithPsType"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/AppService/getPsList"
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
			counts := make(map[string]int)
			for _, device := range devices {
				if device.PsId.String() == id {
					counts[device.PsKey.Value()]++
				}
			}
			result := SunGrowDataResult{EndPointArea: ep.GetArea(), EndPointName: "getPsDetail", EndPoint: ep}
			result.Response.Data = detail.Assert(ep).PlantData(func(key string) bool { return key != "" && counts[key] == 1 })
			d.Results[name+"/"+id] = result
		}
		if err := d.Process(); err != nil {
			return err
		}
	}
	return nil
}
