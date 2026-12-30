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
		{"German", "de-DE", assetDir, "de", "Akku wird geladen"},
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
		"Power Balance":    {solar, neutral, gridImport, battery},
		"Battery":          {battery},
		"Daily Energy":     {solar, solarDetail, battery, export, gridImport},
		"Solar Allocation": {solar, battery, export},
		"Load Sources":     {solar, battery, gridImport},
		"Grid Exchange":    {neutral, gridImport, export},
		"Battery Flow":     {neutral, battery, gridImport, discharge},
		"Battery SOC":      {battery},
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
