package cmd

import (
	"path/filepath"
	"testing"
)

func renderedDashboardPages(t *testing.T, targets []haDashboardTarget) map[string]any {
	t.Helper()
	config, err := renderDashboardConfig(filepath.Join("..", "addon", "gosungrow", "assets", dashboardTemplateFile), defaultDashboardTitle, targets, defaultDashboardLocaleBundle)
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func dashboardPageCard(config map[string]any, view int) map[string]any {
	return config["views"].([]any)[view].(map[string]any)["cards"].([]any)[0].(map[string]any)
}

func TestDashboardPagesLinkTheirOwnDataSources(t *testing.T) {
	config := renderedDashboardPages(t, []haDashboardTarget{{PsKey: "1_14_1_1", ViewTitle: "Roof", ViewPath: "roof"}, {PsKey: "2_14_1_1", ViewTitle: "Barn", ViewPath: "barn"}})
	// A preserved path differs from the rendered one.
	config["views"].([]any)[7].(map[string]any)["path"] = "my-sources"
	linkDashboardSourcePages(config)
	for view, want := range map[int]string{1: "roof-data-sources", 2: "roof-data-sources", 5: "my-sources", 6: "my-sources"} {
		if got := dashboardPageCard(config, view)["sources_path"]; got != want {
			t.Errorf("view %d opens %v, want %s", view, got, want)
		}
	}
	single := renderedDashboardPages(t, []haDashboardTarget{{PsKey: "1_14_1_1"}})
	linkDashboardSourcePages(single)
	if got := dashboardPageCard(single, 1)["sources_path"]; got != "data-sources" {
		t.Errorf("single target opens %v", got)
	}
}

func TestDashboardPagesKeepPermittedValuesInNativeFallback(t *testing.T) {
	config := renderedDashboardPages(t, []haDashboardTarget{{PsKey: "1_14_1_1"}})
	history := dashboardPageCard(config, 2)
	entities := history["entities"].(map[string]any)
	policy := func(entity any, decision, verification string) map[string]any {
		return map[string]any{"entity_id": entity, "selection_origin": "automatic", "source_kind": "device", "verification": verification, "display_decision": decision, "reason": "Reason"}
	}
	history["source_policy"] = map[string]any{"mapping_id": "source-1", "metrics": map[string]any{
		"pv_to_load_power": policy(entities["pv_to_load_power"], "normal", "verified"),
		"p13141":           policy(entities["battery_soc"], "withheld", "unverified"),
	}}
	fallback, err := nativeDashboardFallback(config, defaultDashboardLocaleBundle)
	if err != nil {
		t.Fatal(err)
	}
	if dashboardConfigContainsCustomGoSungrow(fallback["views"]) {
		t.Fatal("fallback contains a custom card")
	}
	if _, ok := fallback["views"].([]any)[3].(map[string]any)["subview"]; ok {
		t.Error("Data Sources stays unreachable without the page cards")
	}
	if energy := dashboardPageCard(fallback, 1); energy["type"] != "entities" || len(energy["entities"].([]any)) != 7 {
		t.Errorf("energy fallback = %v", energy)
	}
	raw := fallback["views"].([]any)[2].(map[string]any)["cards"].([]any)[0].(map[string]any)
	graph := raw
	if raw["type"] == "vertical-stack" {
		for _, entry := range raw["cards"].([]any) {
			if card := entry.(map[string]any); card["type"] == "history-graph" {
				graph = card
			}
		}
	}
	if graph["type"] != "history-graph" || len(graph["entities"].([]any)) != 5 {
		t.Errorf("history fallback = %v", raw)
	}
}
