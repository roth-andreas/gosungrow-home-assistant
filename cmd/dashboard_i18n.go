package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	dashboardLocaleDir = "dashboard-locales"
)

var dashboardLanguages = []string{"en", "de", "sv", "es"}

type dashboardLocaleBundle struct {
	Dashboard map[string]string `yaml:"dashboard"`
	FlowCard  map[string]string `yaml:"flow_card"`
}

var defaultDashboardLocaleBundle = dashboardLocaleBundle{
	Dashboard: map[string]string{
		"view_overview":                 "Overview",
		"view_aggregates":               "Energy",
		"view_trends":                   "History",
		"view_data_sources":             "Data Sources",
		"source_withheld":               "Source withheld. Review Data Sources.",
		"source_manual_unverified":      "Unverified manual source. Review Data Sources.",
		"source_unverified":             "Unverified manual source",
		"source_meaning_verified":       "Source meaning verified",
		"source_meaning_unverified":     "Source meaning could not be verified",
		"source_no_source":              "No source selected",
		"source_not_observed":           "Selected source not observed",
		"source_unit_conflict":          "Source unit conflicts with the metric",
		"source_target_conflict":        "Source belongs to another target",
		"source_meaning_conflict":       "Canonical source meaning conflicts with this metric",
		"source_unit_missing":           "Source unit not observed",
		"source_review":                 "Review Data Sources.",
		"native_fallback_source_notice": "Enhanced dashboard cards are temporarily unavailable. Live data remains available, but source editing may be unavailable until automatic recovery completes.",
		"source_automatic":              "Automatic",
		"source_manual":                 "Manual",
		"source_needs_review":           "Needs review",
		"source_configure":              "Configure",
		"source_recommended":            "Recommended",
		"source_other":                  "Other compatible entities",
		"source_search":                 "Search entities",
		"source_use":                    "Use this source",
		"source_reset":                  "Reset to automatic",
		"source_cancel":                 "Cancel",
		"source_saved":                  "Data source saved.",
		"source_match_update":           "A safer automatic source is available.",
		"source_match_unverified":       "The current automatic source could not be verified.",
		"source_adopted":                "Automatic source updated.",
		"source_unsupported_calculated": "Unsupported calculated source",
		"source_native_unavailable":     "Native source unavailable",
		"source_recommended_automatic":  "Recommended automatic source",
		"source_recommendation_help":    "Select the highlighted source below, then choose Use this source.",
		"source_readonly":               "Only Home Assistant administrators can change data sources.",
		"source_unavailable_warning":    "The selected entity is unavailable or non-numeric.",
		"source_stale_warning":          "The selected entity has not updated recently.",
		"source_physical_warning":       "Selected value ({value}) exceeds solar production ({reference}). Review this source.",
		"source_confirm_warning":        "Use this source anyway?",
		"source_stale":                  "Dashboard changed; reload and try again.",
		"source_incompatible":           "This entity is no longer an available compatible source.",
		"source_save_error":             "Could not save the data source. Check your administrator access and connection, then try again.",
		"source_compatible":             "Compatible source",
		"source_group_live":             "Live power",
		"source_group_today":            "Today's energy",
		"source_group_battery":          "Battery",
		"source_group_summary":          "Energy summary",
		"source_metric_pv_power":        "Solar power", "source_metric_load_power": "Home consumption power", "source_metric_grid_power": "Grid power", "source_metric_battery_power": "Battery power",
		"source_metric_p13141": "Battery state of charge", "source_metric_pv_to_load_power": "Solar to home power", "source_metric_pv_to_battery_power": "Solar to battery power",
		"source_metric_pv_to_grid_power": "Solar to grid power", "source_metric_grid_to_load_power": "Grid to home power", "source_metric_grid_to_battery_power": "Grid to battery power", "source_metric_battery_to_load_power": "Battery to home power",
		"source_metric_p13112": "Solar production today", "source_metric_p13116": "Direct solar consumption", "source_metric_p13174": "Solar energy to battery",
		"source_metric_p13173": "Grid export today", "source_metric_p13147": "Grid import today", "source_metric_p13199": "Home consumption today", "source_metric_p13029": "Battery discharge today",
		"heading_live_flow":        "Live Flow",
		"heading_today":            "Today",
		"heading_power_balance":    "Power Balance",
		"heading_battery":          "Battery",
		"heading_daily_energy":     "Daily Energy",
		"heading_solar_allocation": "Solar Allocation",
		"name_pv_yield":            "PV Yield",
		"name_feed_in":             "Feed-in",
		"name_grid_import":         "Grid Import",
		"name_consumption":         "Consumption",
		"today_pv_to_home":         "Direct To Home",
		"today_pv_to_battery":      "Into Battery",
		"today_from_solar":         "Direct From Solar",
		"today_from_battery":       "Out Of Battery",
		"today_battery_level":      "Battery Level",
		"today_not_assigned":       "Not assigned",
		"chart_period":             "Last 24 hours",
		"chart_last_change":        "Last change",
		"chart_unavailable":        "History unavailable",
		"period_day":               "Day",
		"period_month":             "Month",
		"period_year":              "Year",
		"unavailable":              "Unavailable",
		"statistics_unavailable":   "Statistics unavailable",
		"name_pv":                  "PV",
		"name_grid":                "Grid",
		"name_battery":             "Battery",
		"heading_home_supply":      "Home Supply",
		"period_week":              "Week",
		"period_total":             "Total",
		"period_last_days":         "Last {count} days",
		"period_last_months":       "Last 12 months",
		"period_previous":          "Previous period",
		"period_next":              "Next period",
		"period_since":             "Since {date}",
		"period_average":           "Ø {value} per day",
		"period_no_data":           "No values in this period",
		"period_incomplete":        "Some values are missing in this period.",
		"balance_consumption":      "Where did the electricity come from?",
		"balance_solar":            "Where did the solar power go?",
		"unit_per_day":             "kWh per day",
		"unit_per_month":           "kWh per month",
		"unit_per_year":            "kWh per year",
		"chart_between":            "Between {low} and {high} %",
		"chart_quarter_averages":   "15-minute averages",
		"chart_hour_averages":      "Hourly averages",
		"source_all_fine":          "All {count} sources are fine",
		"source_all_automatic":     "Assigned automatically. There is nothing to do.",
		"source_some_manual":       "Selected manually: {count}. There is nothing to do.",
		"source_check_one":         "Check 1 source",
		"source_check_many":        "Check {count} sources",
		"source_others_fine":       "Other sources in order: {count}",
		"source_count_one":         "1 source",
		"source_count_many":        "{count} sources",
		"source_choose":            "Choose source",
		"source_change":            "Change",
	},
	FlowCard: map[string]string{
		"node_pv":                    "PV",
		"node_grid":                  "Grid",
		"node_home":                  "Home",
		"node_battery":               "Battery",
		"battery_power_caption":      "Battery power",
		"battery_status_charging":    "Battery charging",
		"battery_status_discharging": "Discharging",
		"battery_status_idle":        "Idle",
		"battery_status_balanced":    "Balanced flows",
		"battery_status_unavailable": "Direction unavailable",
		"grid_status_import":         "Import",
		"grid_status_export":         "Export",
		"grid_status_idle":           "Idle",
		"grid_status_unavailable":    "No value",
	},
}

func dashboardLocaleCandidates(language string) []string {
	normalized := strings.ToLower(strings.TrimSpace(language))
	normalized = strings.ReplaceAll(normalized, "_", "-")
	if normalized == "" {
		return []string{"en"}
	}

	seen := map[string]struct{}{}
	candidates := make([]string, 0, 4)
	appendCandidate := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		if _, ok := seen[value]; ok {
			return
		}
		seen[value] = struct{}{}
		candidates = append(candidates, value)
	}

	appendCandidate(normalized)
	if idx := strings.Index(normalized, "-"); idx > 0 {
		appendCandidate(normalized[:idx])
	}
	appendCandidate("en")
	return candidates
}

func localizedDashboardBundle(assetDir string, language string) (dashboardLocaleBundle, string, error) {
	candidates := dashboardLocaleCandidates(language)
	for _, candidate := range candidates {
		path := filepath.Join(assetDir, dashboardLocaleDir, candidate+".yaml")
		content, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return dashboardLocaleBundle{}, "", err
		}

		var bundle dashboardLocaleBundle
		if err := yaml.Unmarshal(content, &bundle); err != nil {
			return dashboardLocaleBundle{}, "", fmt.Errorf("parse dashboard locale %q: %w", candidate, err)
		}

		merged := mergeDashboardLocale(defaultDashboardLocaleBundle, bundle)
		return merged, candidate, nil
	}

	return defaultDashboardLocaleBundle, "en", nil
}

func mergeDashboardLocale(base dashboardLocaleBundle, override dashboardLocaleBundle) dashboardLocaleBundle {
	ret := dashboardLocaleBundle{
		Dashboard: make(map[string]string, len(base.Dashboard)),
		FlowCard:  make(map[string]string, len(base.FlowCard)),
	}
	for key, value := range base.Dashboard {
		ret.Dashboard[key] = value
	}
	for key, value := range base.FlowCard {
		ret.FlowCard[key] = value
	}
	for key, value := range override.Dashboard {
		value = strings.TrimSpace(value)
		if value != "" {
			ret.Dashboard[key] = value
		}
	}
	for key, value := range override.FlowCard {
		value = strings.TrimSpace(value)
		if value != "" {
			ret.FlowCard[key] = value
		}
	}
	return ret
}

// dashboardFormerViewTitles lists the titles of renamed views in all languages.
var dashboardFormerViewTitles = map[string][]string{
	"view_aggregates": {"Aggregates", "Aggregate", "Aggregat", "Acumulados"},
	"view_trends":     {"Trends", "Trender", "Tendencias"},
}

// dashboardViewTitles maps every supported translation of a prototype view
// title to its translation in the current bundle.
func dashboardViewTitles(assetDir string, current dashboardLocaleBundle) (map[string]string, error) {
	ret := make(map[string]string)
	for _, language := range dashboardLanguages {
		bundle, _, err := localizedDashboardBundle(assetDir, language)
		if err != nil {
			return nil, err
		}
		for key, title := range bundle.Dashboard {
			if strings.HasPrefix(key, "view_") {
				ret[title] = current.Dashboard[key]
			}
		}
	}
	for key, titles := range dashboardFormerViewTitles {
		for _, title := range titles {
			ret[title] = current.Dashboard[key]
		}
	}
	return ret, nil
}

// relocalizeDashboardViewTitle updates the prototype part of a saved title.
// With several targets the plant name precedes it.
func relocalizeDashboardViewTitle(saved string, viewTitles map[string]string) string {
	for title, localized := range viewTitles {
		if saved == title {
			return localized
		}
		if strings.HasSuffix(saved, " "+title) {
			return strings.TrimSuffix(saved, title) + localized
		}
	}
	return saved
}

func dashboardReplacementMap(bundle dashboardLocaleBundle) map[string]string {
	ret := make(map[string]string, len(defaultDashboardLocaleBundle.Dashboard))
	for key, english := range defaultDashboardLocaleBundle.Dashboard {
		localized := strings.TrimSpace(bundle.Dashboard[key])
		if localized == "" {
			localized = english
		}
		ret[english] = localized
	}
	return ret
}

func localizeDashboardValue(value any, replacements map[string]string) any {
	switch typed := value.(type) {
	case map[string]any:
		ret := make(map[string]any, len(typed))
		for key, entry := range typed {
			ret[key] = localizeDashboardValue(entry, replacements)
		}
		return ret
	case []any:
		ret := make([]any, 0, len(typed))
		for _, entry := range typed {
			ret = append(ret, localizeDashboardValue(entry, replacements))
		}
		return ret
	case string:
		if replacement, ok := replacements[typed]; ok {
			return replacement
		}
		return typed
	default:
		return value
	}
}

func injectFlowCardLabels(value any, labels map[string]string) any {
	switch typed := value.(type) {
	case map[string]any:
		ret := make(map[string]any, len(typed))
		for key, entry := range typed {
			ret[key] = injectFlowCardLabels(entry, labels)
		}
		if cardType, ok := ret["type"].(string); ok && cardType == "custom:gosungrow-energy-flow-card-v2" {
			// Later generation steps extend card labels as generic JSON objects.
			cardLabels := make(map[string]any, len(labels))
			for key, label := range labels {
				cardLabels[key] = label
			}
			ret["labels"] = cardLabels
		}
		return ret
	case []any:
		ret := make([]any, 0, len(typed))
		for _, entry := range typed {
			ret = append(ret, injectFlowCardLabels(entry, labels))
		}
		return ret
	default:
		return value
	}
}

func sortedStringKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
