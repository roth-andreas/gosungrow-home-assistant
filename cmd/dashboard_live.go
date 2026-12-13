package cmd

// Device policies do not need proof of plant-wide coverage. Keep the scope
// in memory so the wire format contains only comparable measurements.
type liveScope struct{ pv, grid, battery, soc bool }

func configureLiveCards(value any, enabled bool) map[string]liveScope {
	scopes := map[string]liveScope{}
	var visit func(any)
	visit = func(value any) {
		switch v := value.(type) {
		case []any:
			for _, child := range v {
				visit(child)
			}
		case map[string]any:
			if v["type"] == dashboardEnergyFlowCardType {
				v["live_data"] = map[string]any{"enabled": enabled, "schema": 1}
				policy, _ := v["source_policy"].(map[string]any)
				id, _ := policy["mapping_id"].(string)
				metrics, _ := policy["metrics"].(map[string]any)
				device := func(key string) bool { p, _ := metrics[key].(map[string]any); return p["source_kind"] == "device" }
				scopes[id] = liveScope{device("pv_power"), device("grid_power"), device("battery_power"), device("p13141")}
				return
			}
			for _, key := range []string{"views", "sections", "cards", "card"} {
				visit(v[key])
			}
		}
	}
	visit(value)
	return scopes
}
