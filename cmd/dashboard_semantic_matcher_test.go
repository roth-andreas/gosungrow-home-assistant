package cmd

import (
	"testing"
	"time"
)

func issue19SemanticFixture() (haDashboardTarget, []haState) {
	target := haDashboardTarget{
		PsID: "1498605", PsKey: "1498605_11_0_0",
		PlantDevices: []dashboardPlantDevice{
			{PsKey: "1498605_1_1_1", DeviceType: 1},
			{PsKey: "1498605_7_1_1", DeviceType: 7},
			{PsKey: "1498605_11_0_0", DeviceType: 11},
		},
	}
	energy := func(entity, value string) haState {
		return haState{EntityID: entity, RegistryUniqueID: entity, State: value, Attributes: map[string]any{"unit_of_measurement": "kWh", "state_class": "total_increasing"}}
	}
	states := []haState{
		{EntityID: "sensor.gosungrow_1498605_7_1_1_phase_b_active_power", RegistryUniqueID: "sensor.gosungrow_1498605_7_1_1_phase_b_active_power", State: "0", Attributes: map[string]any{"unit_of_measurement": "kW"}},
		{EntityID: "sensor.gosungrow_1498605_1_1_1_total_active_power", RegistryUniqueID: "sensor.gosungrow_1498605_1_1_1_total_active_power", State: "1.2", Attributes: map[string]any{"unit_of_measurement": "kW"}},
		energy("sensor.gosungrow_1498605_1_1_1_daily_generation", "5.0"),
		energy("sensor.gosungrow_1498605_11_0_0_feed_in_energy_today", "3.6"),
		energy("sensor.gosungrow_1498605_11_0_0_energy_purchased_today", "6.4"),
		energy("sensor.gosungrow_1498605_11_0_0_daily_home_consumption", "7.1"),
		{EntityID: "sensor.gosungrow_1498605_11_0_0_total_energy", State: "27.036", Attributes: map[string]any{"unit_of_measurement": "MWh", "state_class": "total_increasing"}},
	}
	return target, states
}

func TestDashboardCanonicalMatcherUsesRegistryUniqueIDAfterEntityRename(t *testing.T) {
	target, _ := issue19SemanticFixture()
	states := []haState{{
		EntityID: "sensor.meine_solaranlage_heute", RegistryUniqueID: "gosungrow_1498605_11_0_0_p13112", State: "12.4",
		Attributes: map[string]any{"unit_of_measurement": "kWh", "friendly_name": "Ertrag heute", "state_class": "total_increasing"},
	}}
	match := dashboardSemanticRecommendation(target, "p13112", states, true)
	if !match.Confident || match.Entity != states[0].EntityID || match.Candidates[0].PointID != "p13112" {
		t.Fatalf("renamed canonical entity was not matched through unique_id: %#v", match)
	}
}

func TestDashboardCanonicalMatcherRejectsDirectionAndLifetimeConflicts(t *testing.T) {
	target, _ := issue19SemanticFixture()
	states := []haState{
		{EntityID: "sensor.export", RegistryUniqueID: "gosungrow_1498605_11_0_0_p13173", State: "4", Attributes: map[string]any{"unit_of_measurement": "kWh"}},
		{EntityID: "sensor.lifetime", RegistryUniqueID: "gosungrow_1498605_11_0_0_total_energy", State: "1234", Attributes: map[string]any{"unit_of_measurement": "kWh"}},
	}
	if match := dashboardSemanticRecommendation(target, "p13112", states, true); match.Entity != "" {
		t.Fatalf("production selected export or lifetime energy: %#v", match)
	}
}

func TestDashboardCanonicalDirectSolarAcceptsOnlyNativePoints(t *testing.T) {
	target, _ := issue19SemanticFixture()
	states := []haState{
		{EntityID: "sensor.calculated", RegistryUniqueID: "gosungrow_1498605_11_0_0_pv_consumption_energy", State: "9", Attributes: map[string]any{"unit_of_measurement": "kWh"}},
		{EntityID: "sensor.native", RegistryUniqueID: "gosungrow_1498605_11_0_0_p83097", State: "8", Attributes: map[string]any{"unit_of_measurement": "kWh"}},
	}
	match := dashboardSemanticRecommendation(target, "p13116", states, true)
	if !match.Confident || match.Entity != "sensor.native" || len(match.Candidates) != 1 {
		t.Fatalf("unexpected direct-solar match: %#v", match)
	}
}

func TestDashboardCanonicalProductionDoesNotSilentlyChooseOneOfMultipleInverters(t *testing.T) {
	target, _ := issue19SemanticFixture()
	target.PlantDevices = append(target.PlantDevices, dashboardPlantDevice{PsKey: "1498605_1_2_1", DeviceType: 1})
	states := []haState{{EntityID: "sensor.one", RegistryUniqueID: "gosungrow_1498605_1_1_1_p1", State: "6", Attributes: map[string]any{"unit_of_measurement": "kWh"}}}
	match := dashboardSemanticRecommendation(target, "p13112", states, true)
	if match.Confident || match.Entity != "sensor.one" {
		t.Fatalf("multi-inverter candidate should be review-only: %#v", match)
	}
}

func TestDashboardCanonicalMatcherFallsBackConservativelyWithoutRegistry(t *testing.T) {
	target, _ := issue19SemanticFixture()
	states := []haState{{EntityID: "sensor.gosungrow_1498605_11_0_0_p13112", State: "5", Attributes: map[string]any{"unit_of_measurement": "kWh"}}}
	match := dashboardSemanticRecommendation(target, "p13112", states, true)
	if match.Confident || len(match.Candidates) != 1 || match.Candidates[0].Compatibility != "unverified" {
		t.Fatalf("registry-less match was not conservative: %#v", match)
	}
}

func TestDashboardCanonicalMatcherSupportsCommunicationTargetAndIsolatesPlants(t *testing.T) {
	target := haDashboardTarget{
		PsID: "1610907", PsKey: "1610907_22_247_1",
		PlantDevices: []dashboardPlantDevice{{PsKey: "1610907_22_247_1", DeviceType: 22}},
	}
	states := []haState{
		{EntityID: "sensor.target_load", RegistryUniqueID: "gosungrow_1610907_22_247_1_p13199", State: "8", Attributes: map[string]any{"unit_of_measurement": "kWh"}},
		{EntityID: "sensor.other_load", RegistryUniqueID: "gosungrow_9999999_22_247_1_p13199", State: "99", Attributes: map[string]any{"unit_of_measurement": "kWh"}},
	}
	match := dashboardSemanticRecommendation(target, "p13199", states, false)
	if !match.Confident || match.Entity != "sensor.target_load" || len(match.Candidates) != 1 {
		t.Fatalf("communication target was not isolated: %#v", match)
	}
}

func TestDashboardCanonicalMatcherPrefersPlantAggregateOverSingleInverter(t *testing.T) {
	target, _ := issue19SemanticFixture()
	states := []haState{
		{EntityID: "sensor.inverter", RegistryUniqueID: "gosungrow_1498605_1_1_1_p1", State: "5", Attributes: map[string]any{"unit_of_measurement": "kWh"}},
		{EntityID: "sensor.plant", RegistryUniqueID: "gosungrow_1498605_11_0_0_p83022", State: "5", Attributes: map[string]any{"unit_of_measurement": "kWh"}},
	}
	match := dashboardSemanticRecommendation(target, "p13112", states, true)
	if !match.Confident || match.Entity != "sensor.plant" {
		t.Fatalf("plant aggregate was not preferred: %#v", match)
	}
}

func TestDashboardSemanticMatcherResolvesIssue19Meanings(t *testing.T) {
	target, states := issue19SemanticFixture()
	want := map[string]string{
		"pv_power": "sensor.gosungrow_1498605_1_1_1_total_active_power",
		"p13112":   "sensor.gosungrow_1498605_1_1_1_daily_generation",
		"p13173":   "sensor.gosungrow_1498605_11_0_0_feed_in_energy_today",
		"p13147":   "sensor.gosungrow_1498605_11_0_0_energy_purchased_today",
		"p13199":   "sensor.gosungrow_1498605_11_0_0_daily_home_consumption",
	}
	for metric, entity := range want {
		match := dashboardSemanticRecommendation(target, metric, states, true)
		if !match.Confident || match.Entity != entity {
			t.Errorf("%s: got entity %q confident=%v, want %q", metric, match.Entity, match.Confident, entity)
		}
	}
}

func TestDashboardSemanticMatcherDoesNotGuessMissingDailyConsumption(t *testing.T) {
	target, states := issue19SemanticFixture()
	states = states[:len(states)-2]
	states = append(states, haState{EntityID: "sensor.gosungrow_1498605_11_0_0_total_energy", State: "27.036", Attributes: map[string]any{"unit_of_measurement": "MWh"}})
	match := dashboardSemanticRecommendation(target, "p13199", states, true)
	if match.Entity != "" || match.Confident {
		t.Fatalf("lifetime total was accepted as daily consumption: %#v", match)
	}
}

func TestPlantDailyPointsFillMissingExportAndConsumption(t *testing.T) {
	target := haDashboardTarget{PsID: "100", PsKey: "100_14_1_1", DeviceType: 14, PlantDevices: []dashboardPlantDevice{{PsKey: "100_14_1_1", DeviceType: 14}}}
	export := dashboardTestCanonicalState("sensor.feed_in", "GoSungrow-virtual-100-p83072", "0", "kWh")
	load := dashboardTestCanonicalState("sensor.load", "GoSungrow-virtual-100-p83118", "12", "kWh")
	for _, tt := range []struct {
		metric string
		point  haState
		better []haState
	}{
		{"p13173", export, []haState{
			dashboardTestCanonicalState("sensor.inverter", "GoSungrow-virtual-100_14_1_1-p13173", "0", "kWh"),
			dashboardTestCanonicalState("sensor.detail", "GoSungrow-virtual-100-p83119", "5", "kWh"),
		}},
		{"p13199", load, []haState{dashboardTestCanonicalState("sensor.inverter", "GoSungrow-virtual-100_14_1_1-p13199", "11", "kWh")}},
	} {
		match := dashboardSemanticRecommendation(target, tt.metric, []haState{export, load}, true)
		if !match.Confident || match.Entity != tt.point.EntityID {
			t.Fatalf("%s was not filled: %#v", tt.metric, match)
		}
		for _, better := range tt.better {
			match = dashboardSemanticRecommendation(target, tt.metric, []haState{tt.point, better}, true)
			if !match.Confident || match.Entity != better.EntityID || len(match.Candidates) != 2 {
				t.Fatalf("%s lost its precedence: %#v", better.RegistryUniqueID, match)
			}
		}
	}
	if policy := assessDashboardSource(target, "p13147", export.EntityID, true, []haState{export}, time.Now()); policy.Verification != "incompatible" {
		t.Fatalf("export accepted as import: %#v", policy)
	}
}

func TestPlantPointCopiesAreOneMeasurement(t *testing.T) {
	target := haDashboardTarget{PsID: "100", PsKey: "100_14_1_1", DeviceType: 14, PlantDevices: []dashboardPlantDevice{{PsKey: "100_14_1_1", DeviceType: 14}, {PsKey: "100_14_2_1", DeviceType: 14}, {PsKey: "100_11_0_0", DeviceType: 11}}}
	copies := []haState{
		dashboardTestCanonicalState("sensor.a_detail", "GoSungrow-getPsDetail-100-p83102", "7.1", "kWh"),
		dashboardTestCanonicalState("sensor.b_record", "GoSungrow-virtual-100_11_0_0-p83102", "7", "kWh"),
		dashboardTestCanonicalState("sensor.c_plant", "GoSungrow-virtual-100-p83102", "7.2", "kWh"),
	}
	match := dashboardSemanticRecommendation(target, "p13147", copies, true)
	if !match.Confident || match.Entity != "sensor.c_plant" || len(match.Candidates) != 3 {
		t.Fatalf("copies were treated as ambiguous: %#v", match)
	}
	inverters := []haState{
		dashboardTestCanonicalState("sensor.one", "GoSungrow-virtual-100_14_1_1-p13147", "3", "kWh"),
		dashboardTestCanonicalState("sensor.two", "GoSungrow-virtual-100_14_2_1-p13147", "4", "kWh"),
	}
	if match = dashboardSemanticRecommendation(target, "p13147", inverters, true); match.Confident {
		t.Fatalf("two inverters were merged: %#v", match)
	}
	foreign := dashboardTestCanonicalState("sensor.foreign", "GoSungrow-virtual-200-p83102", "9", "kWh")
	if match = dashboardSemanticRecommendation(target, "p13147", []haState{copies[2], foreign}, false); len(match.Candidates) != 1 {
		t.Fatalf("another plant was merged: %#v", match)
	}
}
