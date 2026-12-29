package cmd

func configureLiveCards(value any, enabled bool) {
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
				return
			}
			for _, key := range []string{"views", "sections", "cards", "card"} {
				visit(v[key])
			}
		}
	}
	visit(value)
}
