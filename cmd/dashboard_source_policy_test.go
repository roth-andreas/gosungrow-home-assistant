package cmd

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

type dashboardSnapshotReader struct {
	config map[string]any
	err    error
}

func (r dashboardSnapshotReader) GetConfig(context.Context, string) (map[string]any, error) {
	return r.config, r.err
}

func TestReconciliationRechecksConcurrentManualChoiceBeforeSaving(t *testing.T) {
	original := map[string]any{"overrides": map[string]any{"p13199": "sensor.old"}}
	changed := map[string]any{"overrides": map[string]any{"p13199": "sensor.new_manual"}}
	if err := verifyDashboardConfigSnapshot(context.Background(), dashboardSnapshotReader{config: original}, "gosungrow-flow", original); err != nil {
		t.Fatal(err)
	}
	err := verifyDashboardConfigSnapshot(context.Background(), dashboardSnapshotReader{config: changed}, "gosungrow-flow", original)
	var conflict *dashboardConfigChangedError
	if !errors.As(err, &conflict) {
		t.Fatalf("concurrent manual source was not protected: %v", err)
	}
	if changed["overrides"].(map[string]any)["p13199"] != "sensor.new_manual" {
		t.Fatal("conflict check changed the saved choice")
	}
	if err := verifyDashboardConfigSnapshot(context.Background(), dashboardSnapshotReader{err: errors.New("connection reset")}, "gosungrow-flow", original); err == nil {
		t.Fatal("failed read authorized an overwrite")
	}
}

func TestDashboardSourceMeaningIsIndependentOfLiveAvailability(t *testing.T) {
	target := dailyDashboardTarget()
	now := time.Now()
	for _, test := range []struct {
		name, identity, value, unit, verification, automatic, manual string
	}{
		{"unverified MWh magnitude", "GoSungrow-virtual-100_11_0_0-total_energy", "9.92", "MWh", "unverified", "withheld", "warned"},
		{"verified genuine zero", "GoSungrow-virtual-100_11_0_0-p13199", "0", "kWh", "verified", "normal", "normal"},
		{"known meaning missing current reading", "GoSungrow-virtual-100_11_0_0-p13199", "unavailable", "kWh", "verified", "normal", "normal"},
		{"known opposite direction", "GoSungrow-virtual-100_11_0_0-p13173", "4", "kWh", "incompatible", "withheld", "withheld"},
		{"foreign plant", "GoSungrow-virtual-999_11_0_0-p13199", "4", "kWh", "incompatible", "withheld", "withheld"},
		{"wrong physical quantity", "GoSungrow-virtual-100_11_0_0-p13199", "4", "W", "incompatible", "withheld", "withheld"},
		{"missing unit evidence", "GoSungrow-virtual-100_11_0_0-p13199", "unavailable", "", "unverified", "withheld", "warned"},
	} {
		t.Run(test.name, func(t *testing.T) {
			state := dashboardTestCanonicalState("sensor.renamed_consumption_2", test.identity, test.value, test.unit)
			for _, manual := range []bool{false, true} {
				policy := assessDashboardSource(target, "p13199", state.EntityID, manual, []haState{state}, now)
				decision := test.automatic
				if manual {
					decision = test.manual
				}
				if policy.EntityID != state.EntityID || policy.Verification != test.verification || policy.DisplayDecision != decision {
					t.Fatalf("manual=%t: %#v", manual, policy)
				}
				if strings.Contains(policy.Reason, "9.92") || strings.Contains(strings.ToLower(policy.Reason), "lifetime") {
					t.Fatal("magnitude was treated as semantic evidence")
				}
			}
		})
	}
}

func TestSavedManualSelectionSurvivesFallbackAndPromotionBeforeStateFileUpdate(t *testing.T) {
	target := dailyDashboardTarget()
	id := dashboardSourceMappingID(target)
	entity := "sensor.gosungrow_100_total_energy"
	current := map[string]any{"views": []any{map[string]any{"cards": []any{map[string]any{
		"type": dashboardSourceMappingCardType, "schema_version": 1, "matcher_version": 4, "mapping_id": id,
		"defaults": map[string]any{"p13199": entity}, "pinned_defaults": map[string]any{"p13199": entity}, "overrides": map[string]any{"p13199": entity},
	}}}}}
	states := []haState{dashboardTestCanonicalState(entity, "GoSungrow-virtual-100_11_0_0-total_energy", "9.92", "MWh")}
	config, accepted, report := composeDashboardSources(dailyDashboardTemplate(t, []haDashboardTarget{target}), current, nil, []haDashboardTarget{target}, states, "gosungrow-flow", defaultDashboardLocaleBundle)
	if report.SourcePolicyError != nil {
		t.Fatal(report.SourcePolicyError)
	}
	if accepted[id]["p13199"] != entity {
		t.Fatalf("saved manual selection was discarded: %#v", accepted)
	}
	trace := dailyTrace(t, report, target.PsKey, "p13199")
	if trace.Resolution.Policy.DisplayDecision != "warned" || trace.Source != "manual" {
		t.Fatalf("missing persistent manual warning: %#v", trace)
	}
	fallback, err := nativeDashboardFallback(config, defaultDashboardLocaleBundle)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(extractDashboardSourceOverrides(fallback), accepted) {
		t.Fatal("native fallback lost the saved override")
	}
	var notice map[string]any
	var walk func(any)
	walk = func(value any) {
		switch typed := value.(type) {
		case map[string]any:
			if metadata, ok := typed["gosungrow_source_mapping"].(map[string]any); ok {
				notice = metadata
				return
			}
			for _, child := range typed {
				walk(child)
			}
		case []any:
			for _, child := range typed {
				walk(child)
			}
		}
	}
	walk(fallback)
	if notice == nil || len(notice) != 8 {
		t.Fatalf("invalid retained notice: %#v", notice)
	}
	for _, forbidden := range []string{"bindings", "candidates", "source_policy", "native_template", "native_bindings"} {
		if _, exists := notice[forbidden]; exists {
			t.Fatal("notice retained stale or transient metadata: " + forbidden)
		}
	}
	promoted, _, next := composeDashboardSources(dailyDashboardTemplate(t, []haDashboardTarget{target}), fallback, nil, []haDashboardTarget{target}, states, "gosungrow-flow", defaultDashboardLocaleBundle)
	if next.SourcePolicyError != nil {
		t.Fatal(next.SourcePolicyError)
	}
	if extractDashboardSourceOverrides(promoted)[id]["p13199"] != entity {
		t.Fatal("promotion replaced the accepted identity")
	}
	// A reset in current configuration wins over the older diagnostic copy.
	findDashboardSourceMappingCard(promoted, id)["overrides"] = map[string]any{}
	_, reset, _ := composeDashboardSources(dailyDashboardTemplate(t, []haDashboardTarget{target}), promoted, accepted, []haDashboardTarget{target}, states, "gosungrow-flow", defaultDashboardLocaleBundle)
	if reset[id]["p13199"] != "" {
		t.Fatal("diagnostic state resurrected a reset override")
	}
}

func TestSourcePolicyCompositionHasDeterministicNativeBindings(t *testing.T) {
	target := dailyDashboardTarget()
	states := []haState{dashboardTestCanonicalState("sensor.renamed_yield", "GoSungrow-virtual-100_11_0_0-p13112", "0", "kWh")}
	var baseline string
	for i := 0; i < 15; i++ {
		config, _, report := composeDashboardSources(dailyDashboardTemplate(t, []haDashboardTarget{target}), nil, nil, []haDashboardTarget{target}, states, "gosungrow-flow", defaultDashboardLocaleBundle)
		if report.SourcePolicyError != nil {
			t.Fatal(report.SourcePolicyError)
		}
		hash, err := hashCanonicalJSON(config)
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 && hash != baseline {
			t.Fatal("unchanged composition produced different bindings")
		}
		baseline = hash
	}
}

func TestPlantSourcePriorityAndIdentity(t *testing.T) {
	target := haDashboardTarget{PsID: "100", PsKey: "100_14_1"}
	now := time.Now()
	state := func(entity, id string) haState {
		return haState{EntityID: entity, RegistryUniqueID: id, RegistryObserved: true, State: "91", LastUpdated: now.Format(time.RFC3339), Attributes: map[string]any{"unit_of_measurement": "W"}}
	}
	for _, metric := range []string{"pv_power", "load_power"} {
		device := state("sensor.gosungrow_virtual_100_14_1_"+metric, "GoSungrow-virtual-100_14_1-"+metric)
		plant := state("sensor.renamed_2", "GoSungrow-virtual-100-"+metric+"_map")
		states := []haState{device, plant}
		if got := resolveDashboardMetricEntity(target, metric, states, nil, true); got != plant.EntityID {
			t.Errorf("%s chose %q", metric, got)
		}
		if p := assessDashboardSource(target, metric, plant.EntityID, false, states, now); p.SourceKind != "plant_direct" || p.Verification != "verified" {
			t.Errorf("direct %+v", p)
		}
		if metric == "pv_power" {
			canonical := state("sensor.canonical", dashboardPlantPVUniqueID(target))
			states = append(states, canonical)
			if got := resolveDashboardMetricEntity(target, metric, states, nil, true); got != canonical.EntityID {
				t.Error(got)
			}
			if p := assessDashboardSource(target, metric, canonical.EntityID, false, states, now); p.SourceKind != "plant_canonical" {
				t.Error(p)
			}
		} else {
			if p := assessDashboardSource(target, metric, device.EntityID, true, states, now); p.SourceKind != "device" || p.SelectionOrigin != "manual" {
				t.Error(p)
			}
		}
		for _, id := range []string{"", "GoSungrow-virtual-200-" + metric + "_map"} {
			wrong := state("sensor.gosungrow_virtual_100_"+metric+"_map", id)
			if got := resolveDashboardMetricEntity(target, metric, []haState{wrong}, nil, true); got != "" {
				t.Errorf("unverified source %s", got)
			}
		}
	}
}

func TestPlantLiveDefaultsAndSignedMigration(t *testing.T) {
	target := haDashboardTarget{PsID: "100", PsKey: "100_14_1_1"}
	id := dashboardSourceMappingID(target)
	for metric, field := range map[string]string{"pv_power": "pv_power_map", "load_power": "load_power_map", "grid_power": "power_grid_power_map", "battery_power": "charging_discharging_power_map", "p13141": "battery_level_percent"} {
		unit := "kW"
		if metric == "p13141" {
			unit = "%"
		}
		state := dashboardTestState("sensor.renamed", "0", unit)
		state.RegistryUniqueID = "GoSungrow-virtual-100-" + field
		states := []haState{state}
		match := dashboardSemanticRecommendation(target, metric, states, true)
		if !match.Confident || match.Entity != state.EntityID {
			t.Fatalf("%s: %+v", metric, match)
		}
		if metric == "p13141" {
			if !dashboardTargetHasBattery(target, states, true) {
				t.Fatal("renamed SOC not detected")
			}
			states[0].State = "101"
			if dashboardSemanticRecommendation(target, metric, states, true).Confident {
				t.Fatal("invalid SOC")
			}
		}
	}
	for point, metric := range map[string]string{"p13149": "grid_power", "p13121": "grid_power", "p13126": "battery_power", "p13150": "battery_power"} {
		old := dashboardTestState("sensor.gosungrow_100_14_1_1_"+metric+"_"+point, "0", "kW")
		old.RegistryUniqueID = "GoSungrow-virtual-100_14_1_1-" + point
		direct := dashboardTestState("sensor.direct", "0.176", "kW")
		direct.RegistryUniqueID = plantDetailIdentity(target, metric)
		pinned := map[string]map[string]string{id: {metric: old.EntityID}}
		resolve := func(states []haState, manual map[string]map[string]string) *dashboardDailyResolution {
			traces, _ := prepareDashboardSourceTraces([]dashboardMetricTrace{{Metric: metric, TargetPsKey: target.PsKey}}, []haDashboardTarget{target}, states, pinned, manual, manual)
			return traces[0].Resolution
		}
		if r := resolve([]haState{old}, nil); r.Match.Confident || !r.NeedsReview || r.Policy.DisplayDecision != "withheld" || r.Default != old.EntityID {
			t.Fatalf("%s: %+v", point, r)
		}
		if r := resolve([]haState{old, direct}, nil); r.Default != direct.EntityID || r.Policy.SourceKind != "plant_direct" || r.NeedsReview {
			t.Fatalf("%s: %+v", point, r)
		}
		if r := resolve([]haState{old, direct}, pinned); r.Override != old.EntityID || r.Policy.SelectionOrigin != "manual" {
			t.Fatalf("lost override: %+v", r)
		}
		old.RegistryUniqueID = ""
		if r := resolve([]haState{old, direct}, nil); r.Default != old.EntityID {
			t.Fatal("missing registry evidence triggered correction")
		}
	}
}

func TestAutomaticPlantTierUpgradeAndReset(t *testing.T) {
	target := haDashboardTarget{PsID: "100", PsKey: "100_14_1_1"}
	id := dashboardSourceMappingID(target)
	for _, metric := range []string{"pv_power", "load_power", "grid_power", "p13141"} {
		unit := "kW"
		if metric == "p13141" {
			unit = "%"
		}
		old := dashboardTestState("sensor.gosungrow_100_14_1_1_"+metric, "1", unit)
		old.RegistryUniqueID = "GoSungrow-virtual-100_14_1_1-" + metric
		direct := dashboardTestState("sensor.direct", "0", unit)
		direct.RegistryUniqueID = plantDetailIdentity(target, metric)
		resolve := func(pin string, manual bool, states ...haState) *dashboardDailyResolution {
			pins := map[string]map[string]string{id: {metric: pin}}
			var overrides map[string]map[string]string
			if manual {
				overrides = map[string]map[string]string{id: {metric: old.EntityID}}
			}
			traces, _ := prepareDashboardSourceTraces([]dashboardMetricTrace{{Metric: metric, TargetPsKey: target.PsKey}}, []haDashboardTarget{target}, states, pins, overrides, overrides)
			return traces[0].Resolution
		}
		if r := resolve(old.EntityID, true, old, direct); r.Default != direct.EntityID || r.Override != old.EntityID {
			t.Fatalf("%s manual: %+v", metric, r)
		}
		if r := resolve(direct.EntityID, false, old, direct); r.Policy.SourceKind != "plant_direct" || r.NeedsReview || r.Override != "" {
			t.Fatalf("%s reset: %+v", metric, r)
		}
		if r := resolve(direct.EntityID, false, old); r.Default != direct.EntityID {
			t.Fatalf("%s downgraded", metric)
		}
		conflict := direct
		conflict.EntityID = "sensor.conflict"
		if r := resolve(old.EntityID, false, old, direct, conflict); r.Default != old.EntityID || !r.NeedsReview {
			t.Fatalf("%s ambiguous: %+v", metric, r)
		}
		foreign := direct
		foreign.RegistryUniqueID = plantDetailIdentity(haDashboardTarget{PsID: "200"}, metric)
		if r := resolve(old.EntityID, false, old, foreign); r.Default != old.EntityID {
			t.Fatal("foreign upgrade")
		}
		if metric == "pv_power" {
			canonical := dashboardTestState("sensor.aggregate", "0", "kW")
			canonical.RegistryUniqueID = dashboardPlantPVUniqueID(target)
			if r := resolve(direct.EntityID, false, direct, canonical); r.Default != canonical.EntityID {
				t.Fatal("missing canonical upgrade")
			}
			canonical.State = "unavailable"
			if r := resolve(canonical.EntityID, false, direct, canonical); r.Default != canonical.EntityID || r.Match.Confident {
				t.Fatal("canonical downgrade offered")
			}
		}
	}
}
