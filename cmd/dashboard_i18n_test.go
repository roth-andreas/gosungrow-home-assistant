package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestLocalizedDashboardBundleFallbackToEnglish(t *testing.T) {
	assetDir := filepath.Join("..", "addon", "gosungrow", "assets")

	bundle, locale, err := localizedDashboardBundle(assetDir, "fr-FR")
	if err != nil {
		t.Fatalf("localizedDashboardBundle: %v", err)
	}
	if locale != "en" {
		t.Fatalf("expected english fallback locale, got %q", locale)
	}
	if bundle.Dashboard["heading_live_flow"] != defaultDashboardLocaleBundle.Dashboard["heading_live_flow"] {
		t.Fatalf("unexpected fallback heading: %q", bundle.Dashboard["heading_live_flow"])
	}
}

func TestLocalizedDashboardBundleSwedish(t *testing.T) {
	assetDir := filepath.Join("..", "addon", "gosungrow", "assets")

	bundle, locale, err := localizedDashboardBundle(assetDir, "sv-SE")
	if err != nil {
		t.Fatalf("localizedDashboardBundle: %v", err)
	}
	if locale != "sv" {
		t.Fatalf("expected swedish locale, got %q", locale)
	}
	if bundle.Dashboard["heading_live_flow"] == defaultDashboardLocaleBundle.Dashboard["heading_live_flow"] {
		t.Fatal("expected localized swedish heading")
	}
}

func TestDashboardInjectsLocalizedBatteryChargingLabel(t *testing.T) {
	assetDir := filepath.Join("..", "addon", "gosungrow", "assets")
	emptyAssetDir := t.TempDir()
	tests := []struct {
		name, language, dir, locale, label string
	}{
		{"English", "en-US", assetDir, "en", "Battery charging"},
		{"German", "de-DE", assetDir, "de", "Batterie wird geladen"},
		{"Swedish", "sv-SE", assetDir, "sv", "Batteriet laddas"},
		{"Spanish", "es-ES", assetDir, "es", "Cargando la batería"},
		{"unsupported locale", "fr-FR", assetDir, "en", "Battery charging"},
		{"missing locale files", "fr-FR", emptyAssetDir, "en", "Battery charging"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			bundle, locale, err := localizedDashboardBundle(test.dir, test.language)
			if err != nil {
				t.Fatalf("localizedDashboardBundle: %v", err)
			}
			if locale != test.locale {
				t.Fatalf("locale = %q, want %q", locale, test.locale)
			}

			flowCard := map[string]any{"cards": []any{map[string]any{"type": "custom:gosungrow-energy-flow-card-v2", "entities": map[string]any{"solar_power": "sensor.pv"}}}}
			generated := injectFlowCardLabels(flowCard, bundle.FlowCard).(map[string]any)
			if err := attachDashboardSourcePolicies(generated, "source-test",
				map[string]any{"pv_power": []any{"/cards/0/entities/solar_power"}},
				map[string]dashboardSourcePolicy{"pv_power": {EntityID: "sensor.pv"}}, bundle); err != nil {
				t.Fatal(err)
			}
			labels := generated["cards"].([]any)[0].(map[string]any)["labels"].(map[string]any)
			if labels["node_home"] != bundle.FlowCard["node_home"] || labels["source_withheld"] != bundle.Dashboard["source_withheld"] {
				t.Fatalf("labels were lost: %#v", labels)
			}
			if got := labels["battery_status_charging"]; got != test.label {
				t.Fatalf("generated battery charging label = %q, want %q", got, test.label)
			}
		})
	}
}

func TestDashboardLocaleParity(t *testing.T) {
	assetDir := filepath.Join("..", "addon", "gosungrow", "assets", dashboardLocaleDir)
	entries, err := os.ReadDir(assetDir)
	if err != nil {
		t.Fatalf("read locale dir: %v", err)
	}

	base := defaultDashboardLocaleBundle
	baseDashboardKeys := sortedStringKeys(base.Dashboard)
	baseFlowCardKeys := sortedStringKeys(base.FlowCard)

	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".yaml" {
			continue
		}
		content, err := os.ReadFile(filepath.Join(assetDir, entry.Name()))
		if err != nil {
			t.Fatalf("read locale file %q: %v", entry.Name(), err)
		}
		var locale dashboardLocaleBundle
		if err := yaml.Unmarshal(content, &locale); err != nil {
			t.Fatalf("parse locale file %q: %v", entry.Name(), err)
		}

		if got := sortedStringKeys(locale.Dashboard); len(got) != len(baseDashboardKeys) {
			t.Fatalf("locale %q dashboard key count mismatch: got %d want %d", entry.Name(), len(got), len(baseDashboardKeys))
		}
		if got := sortedStringKeys(locale.FlowCard); len(got) != len(baseFlowCardKeys) {
			t.Fatalf("locale %q flow_card key count mismatch: got %d want %d", entry.Name(), len(got), len(baseFlowCardKeys))
		}

		for _, key := range baseDashboardKeys {
			if _, ok := locale.Dashboard[key]; !ok {
				t.Fatalf("locale %q missing dashboard key %q", entry.Name(), key)
			}
		}
		for _, key := range baseFlowCardKeys {
			if _, ok := locale.FlowCard[key]; !ok {
				t.Fatalf("locale %q missing flow_card key %q", entry.Name(), key)
			}
		}
	}
}

func TestAddonOptionTranslationParity(t *testing.T) {
	type optionName struct {
		Name string `yaml:"name"`
	}
	type addonTranslation struct {
		Configuration map[string]optionName `yaml:"configuration"`
	}

	basePath := filepath.Join("..", "addon", "gosungrow", "translations", "en.yaml")
	baseContent, err := os.ReadFile(basePath)
	if err != nil {
		t.Fatalf("read base translation: %v", err)
	}
	var base addonTranslation
	if err := yaml.Unmarshal(baseContent, &base); err != nil {
		t.Fatalf("parse base translation: %v", err)
	}

	dir := filepath.Join("..", "addon", "gosungrow", "translations")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read translations dir: %v", err)
	}

	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".yaml" || entry.Name() == "en.yaml" {
			continue
		}
		content, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatalf("read translation %q: %v", entry.Name(), err)
		}
		var candidate addonTranslation
		if err := yaml.Unmarshal(content, &candidate); err != nil {
			t.Fatalf("parse translation %q: %v", entry.Name(), err)
		}
		if len(candidate.Configuration) != len(base.Configuration) {
			t.Fatalf("translation %q key count mismatch: got %d want %d", entry.Name(), len(candidate.Configuration), len(base.Configuration))
		}
		for key := range base.Configuration {
			if _, ok := candidate.Configuration[key]; !ok {
				t.Fatalf("translation %q missing configuration key %q", entry.Name(), key)
			}
		}
	}
}

func TestDashboardHistoryChartColors(t *testing.T) {
	assetDir := filepath.Join("..", "addon", "gosungrow", "assets")
	raw, err := os.ReadFile(filepath.Join(assetDir, "home-assistant-sungrow-flow.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var dashboard struct {
		Views []struct {
			Path     string `yaml:"path"`
			Sections []struct {
				Cards []struct {
					Type     string `yaml:"type"`
					Heading  string `yaml:"heading"`
					Entities any    `yaml:"entities"`
				} `yaml:"cards"`
			} `yaml:"sections"`
		} `yaml:"views"`
	}
	if err := yaml.Unmarshal(raw, &dashboard); err != nil {
		t.Fatal(err)
	}
	const solar, solarDetail, battery, discharge, gridImport, export, neutral = "#e8a200", "#b86e00", "#16a765", "#0e7c7b", "#3b86f0", "#8b67e0", "#87919a"
	expected := map[string][]string{
		"Power Balance":       {solar, neutral, gridImport, battery},
		"Battery":             {battery},
		"Daily Energy":        {solar, solarDetail, battery, export, gridImport},
		"Solar Allocation":    {solar, battery, export},
		"Consumption Sources": {solar, battery, gridImport},
		"Grid Exchange":       {neutral, gridImport, export},
		"Battery Flow":        {neutral, battery, gridImport, discharge},
		"Battery SOC":         {battery},
	}
	charts := 0
	for _, view := range dashboard.Views {
		for _, section := range view.Sections {
			heading := ""
			for _, card := range section.Cards {
				if card.Type == "heading" {
					heading = card.Heading
				}
				if want := map[bool]string{true: dashboardHistoryChartCardType, false: "history-graph"}[view.Path == "overview"]; card.Type != want {
					continue
				}
				charts++
				var colors []string
				for _, row := range card.Entities.([]any) {
					colors = append(colors, stringValue(row.(map[string]any)["color"]))
				}
				if got, want := strings.Join(colors, " "), strings.Join(expected[heading], " "); got != want {
					t.Errorf("%s colors = %q, want %q", heading, got, want)
				}
			}
		}
	}
	if charts != 10 {
		t.Fatalf("checked %d history charts, want 10", charts)
	}

	card, err := os.ReadFile(filepath.Join(assetDir, "gosungrow-energy-flow-card-v2.js"))
	if err != nil {
		t.Fatal(err)
	}
	for name, color := range map[string]string{"solar": solar, "battery": battery, "gridImport": gridImport, "gridExport": export, "home": neutral} {
		if !strings.Contains(string(card), name+`: "`+color+`"`) {
			t.Errorf("Live Flow does not use %s for %s", color, name)
		}
	}
}

func TestDashboardTemplateTextsAreTranslated(t *testing.T) {
	assetDir := filepath.Join("..", "addon", "gosungrow", "assets")
	raw, err := os.ReadFile(filepath.Join(assetDir, dashboardTemplateFile))
	if err != nil {
		t.Fatal(err)
	}
	var template map[string]any
	if err := yaml.Unmarshal(raw, &template); err != nil {
		t.Fatal(err)
	}
	english := make(map[string]string)
	for key, text := range defaultDashboardLocaleBundle.Dashboard {
		english[text] = key
	}
	var visit func(value any, labels bool)
	visit = func(value any, labels bool) {
		switch typed := value.(type) {
		case []any:
			for _, entry := range typed {
				visit(entry, false)
			}
		case map[string]any:
			for key, entry := range typed {
				if text, ok := entry.(string); ok && (labels || key == "title" || key == "heading" || key == "name") && english[text] == "" {
					t.Errorf("%s %q has no translation key", key, text)
				}
				visit(entry, key == "labels")
			}
		}
	}
	visit(template["views"], false)

	for _, language := range dashboardLanguages {
		bundle, locale, err := localizedDashboardBundle(assetDir, language)
		if err != nil || locale != language {
			t.Fatalf("locale %q = %q, %v", language, locale, err)
		}
		translated := make(map[string]string)
		for key, text := range defaultDashboardLocaleBundle.Dashboard {
			got := bundle.Dashboard[key]
			if previous, ok := translated[text]; ok && previous != got {
				t.Errorf("%s: %q has the translations %q and %q", language, text, previous, got)
			}
			translated[text] = got
		}
	}
}

func TestDashboardViewTitlesFollowTheLanguage(t *testing.T) {
	assetDir := filepath.Join("..", "addon", "gosungrow", "assets")
	german, _, err := localizedDashboardBundle(assetDir, "de")
	if err != nil {
		t.Fatal(err)
	}
	titles, err := dashboardViewTitles(assetDir, german)
	if err != nil {
		t.Fatal(err)
	}
	for saved, want := range map[string]string{
		"Overview": "Übersicht", "Agregat": "Agregat", "Aggregat": "Aggregate", "Fuentes de datos": "Datenquellen", "Trends": "Trends",
		"Roof Data Sources": "Roof Datenquellen", "My view": "My view", "RoofOverview": "RoofOverview",
	} {
		if got := relocalizeDashboardViewTitle(saved, titles); got != want {
			t.Errorf("title %q = %q, want %q", saved, got, want)
		}
	}

	targets := []haDashboardTarget{{PsKey: "1_14_1_1", ViewTitle: "Roof", ViewPath: "roof"}, {PsKey: "2_14_1_1", ViewTitle: "Barn", ViewPath: "barn"}}
	template := filepath.Join(assetDir, dashboardTemplateFile)
	old, err := renderDashboardConfig(template, defaultDashboardTitle, targets, defaultDashboardLocaleBundle)
	if err != nil {
		t.Fatal(err)
	}
	desired, err := renderDashboardConfig(template, defaultDashboardTitle, targets, german)
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := hashCanonicalJSON(old)
	state := &haDashboardState{TargetPsKeys: []string{"1_14_1_1", "2_14_1_1"}, DashboardHash: hash}
	for _, stage := range []string{"rendered", "preserved"} {
		if stage == "preserved" && !preserveDashboardViews(desired, old, state, targets, titles) {
			t.Fatal("saved views were not preserved")
		}
		first, last := desired["views"].([]any)[0].(map[string]any), desired["views"].([]any)[7].(map[string]any)
		if first["title"] != "Roof Übersicht" || first["path"] != "roof-overview" || last["title"] != "Barn Datenquellen" || last["path"] != "barn-data-sources" {
			t.Errorf("%s views: %v %v, %v %v", stage, first["title"], first["path"], last["title"], last["path"])
		}
	}
}
