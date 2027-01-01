package cmd

import "strconv"

// linkDashboardSourcePages gives the page cards of every target the final path
// of that target's Data Sources view. Saved paths can differ from the template.
func linkDashboardSourcePages(config map[string]any) {
	views, _ := config["views"].([]any)
	path := ""
	// The Data Sources view is the last prototype view of each target.
	for index := len(views) - 1; index >= 0; index-- {
		view, _ := views[index].(map[string]any)
		cards, _ := view["cards"].([]any)
		for _, raw := range cards {
			card, _ := raw.(map[string]any)
			switch stringValue(card["type"]) {
			case dashboardSourceMappingCardType:
				path = stringValue(view["path"])
			case dashboardHistoryPageCardType, dashboardEnergyPageCardType:
				card["sources_path"] = path
			}
		}
	}
}

var dashboardNativeHistoryPageSeries = []struct{ Field, Color string }{
	{"pv_to_load_power", "#e8a200"},
	{"battery_to_load_power", "#0e7c7b"},
	{"grid_to_load_power", "#3b86f0"},
	{"pv_to_battery_power", "#16a765"},
	{"pv_to_grid_power", "#8b67e0"},
	{"battery_soc", "#87919a"},
}

// nativeDashboardHistoryPage shows the sources of the history page in one
// native chart. Home Assistant separates power and charge level by unit.
func nativeDashboardHistoryPage(card map[string]any, locale dashboardLocaleBundle) (map[string]any, error) {
	entities, _ := card["entities"].(map[string]any)
	source, hasPolicy := card["source_policy"].(map[string]any)
	metrics, _ := source["metrics"].(map[string]any)
	rows := []any{}
	owned := make(map[string]any)
	for _, series := range dashboardNativeHistoryPageSeries {
		entity := stringValue(entities[series.Field])
		if entity == "" {
			continue
		}
		metric := dashboardFlowEntityMetrics[series.Field]
		if _, ok := metrics[metric]; ok {
			owned[metric] = []any{"/entities/" + strconv.Itoa(len(rows)) + "/entity"}
		}
		rows = append(rows, map[string]any{"entity": entity, "name": localeText(locale, dashboardNativeEntityLabels[series.Field], series.Field), "color": series.Color})
	}
	graph := map[string]any{"type": "history-graph", "title": localeText(locale, "view_trends", "History"), "hours_to_show": 24, "entities": rows}
	if !hasPolicy {
		return graph, nil
	}
	rendered, _, err := renderDashboardNativeProjection(map[string]any{"mapping_id": source["mapping_id"], "metrics": metrics, "native_template": graph, "native_bindings": owned})
	return rendered, err
}
