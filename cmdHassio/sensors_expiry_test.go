package cmdHassio

import (
	"testing"
	"time"

	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/api"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/api/GoStruct"
	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud/api/GoStruct/valueTypes"
)

func TestOnlyInstantReadingsExpire(t *testing.T) {
	number := func(unit string) valueTypes.UnitValue { return valueTypes.SetUnitValueFloat(unit, "", 1.5) }
	for name, test := range map[string]struct {
		value     valueTypes.UnitValue
		frequency string
		expires   bool
	}{
		"power":                {number("W"), GoStruct.UpdateFreq5Mins, true},
		"battery level":        {number("%"), GoStruct.UpdateFreqInstant, true},
		"daily energy":         {number("kWh"), GoStruct.UpdateFreqDay, false},
		"instant energy meter": {number("kWh"), GoStruct.UpdateFreqInstant, false},
		"total energy":         {number("MWh"), GoStruct.UpdateFreqTotal, false},
		"text":                 {valueTypes.SetUnitValueString("", "", "Inverter"), GoStruct.UpdateFreqInstant, false},
	} {
		t.Run(name, func(t *testing.T) {
			config := EntityConfig{Units: test.value.Unit(), Value: &test.value, Point: &api.Point{UpdateFreq: test.frequency}, StateClass: test.frequency}
			config.FixConfig()
			want := time.Duration(0)
			if test.expires {
				want = 30 * time.Minute
			}
			if got := (&Mqtt{ReadingExpiry: 30 * time.Minute}).readingExpiry(config); got != want {
				t.Fatalf("expiry = %s, want %s", got, want)
			}
			if got := (&Mqtt{}).readingExpiry(config); got != 0 {
				t.Fatalf("an unknown interval expires after %s", got)
			}
		})
	}
}
