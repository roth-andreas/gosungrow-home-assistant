package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	dashboardEnergyFlowCardType     = "custom:gosungrow-energy-flow-card-v2"
	dashboardSourceMappingCardType  = "custom:gosungrow-source-mapping-card-v1"
	dashboardSourceMappingSchema    = 1
	dashboardSourceValidationSchema = 2
	dashboardSourceRecommendedLimit = 5
	dashboardSourceAdditionalLimit  = 15
	dashboardSourceTargetLimit      = 340
)

type dashboardSourceMetricDefinition struct {
	Metric string
	Group  string
	Icon   string
	Label  string
}

var dashboardSourceMetricDefinitions = []dashboardSourceMetricDefinition{
	{Metric: "pv_power", Group: "live_power", Icon: "mdi:solar-power", Label: "Solar power"},
	{Metric: "load_power", Group: "live_power", Icon: "mdi:home-lightning-bolt-outline", Label: "Home consumption power"},
	{Metric: "grid_power", Group: "live_power", Icon: "mdi:transmission-tower", Label: "Grid power"},
	{Metric: "battery_power", Group: "battery", Icon: "mdi:battery-charging", Label: "Battery power"},
	{Metric: "p13141", Group: "battery", Icon: "mdi:battery-medium", Label: "Battery state of charge"},
	{Metric: "pv_to_load_power", Group: "live_power", Icon: "mdi:home-import-outline", Label: "Solar to home power"},
	{Metric: "pv_to_battery_power", Group: "live_power", Icon: "mdi:battery-arrow-up", Label: "Solar to battery power"},
	{Metric: "pv_to_grid_power", Group: "live_power", Icon: "mdi:transmission-tower-export", Label: "Solar to grid power"},
	{Metric: "grid_to_load_power", Group: "live_power", Icon: "mdi:transmission-tower-import", Label: "Grid to home power"},
	{Metric: "battery_to_load_power", Group: "live_power", Icon: "mdi:battery-arrow-down", Label: "Battery to home power"},
	{Metric: "p13112", Group: "today_energy", Icon: "mdi:white-balance-sunny", Label: "Solar production today"},
	{Metric: "p13116", Group: "today_energy", Icon: "mdi:home-lightning-bolt-outline", Label: "Direct solar consumption"},
	{Metric: "p13174", Group: "today_energy", Icon: "mdi:battery-charging-medium", Label: "Solar energy to battery"},
	{Metric: "p13173", Group: "today_energy", Icon: "mdi:upload-network-outline", Label: "Grid export today"},
	{Metric: "p13147", Group: "today_energy", Icon: "mdi:download-network-outline", Label: "Grid import today"},
	{Metric: "p13199", Group: "energy_summary", Icon: "mdi:home-lightning-bolt", Label: "Home consumption today"},
	{Metric: "p13029", Group: "energy_summary", Icon: "mdi:battery-arrow-down-outline", Label: "Battery discharge today"},
}

var dashboardFlowEntityMetrics = map[string]string{
	"solar_power":           "pv_power",
	"load_power":            "load_power",
	"grid_power":            "grid_power",
	"battery_power":         "battery_power",
	"battery_soc":           "p13141",
	"pv_to_load_power":      "pv_to_load_power",
	"pv_to_battery_power":   "pv_to_battery_power",
	"pv_to_grid_power":      "pv_to_grid_power",
	"grid_to_load_power":    "grid_to_load_power",
	"battery_to_load_power": "battery_to_load_power",
}

func applyDashboardSourceMappings(config map[string]any, current map[string]any, persisted map[string]map[string]string, targets []haDashboardTarget, states []haState, traces []dashboardMetricTrace, dashboardURL string, locale dashboardLocaleBundle) (map[string]any, map[string]map[string]string, error) {
	traces, accepted := prepareDashboardSourceTraces(traces, targets, states, extractDashboardSourceDefaults(current), extractDashboardSourceOverrides(current), acceptedDashboardSourceOverrides(current, persisted))
	return applyDashboardSourceMappingsWithTraces(config, current, targets, states, traces, accepted, dashboardURL, locale)
}

func applyDashboardSourceMappingsWithTraces(config map[string]any, current map[string]any, targets []haDashboardTarget, states []haState, traces []dashboardMetricTrace, acceptedOverrides map[string]map[string]string, dashboardURL string, locale dashboardLocaleBundle) (map[string]any, map[string]map[string]string, error) {
	currentDefaults := extractDashboardSourceDefaults(current)
	singleTarget := len(targets) == 1

	defaultsByTarget := make(map[string]map[string]string, len(targets))
	placeholdersByTarget := make(map[string]map[string]string, len(targets))
	resolutionsByTarget := make(map[string]map[string]*dashboardDailyResolution)
	for _, trace := range traces {
		key := strings.ToLower(strings.TrimSpace(trace.TargetPsKey))
		metric := strings.ToLower(strings.TrimSpace(trace.Metric))
		if key == "" || metric == "" || (trace.Resolved == "" && trace.Resolution == nil) {
			continue
		}
		if defaultsByTarget[key] == nil {
			defaultsByTarget[key] = make(map[string]string)
			placeholdersByTarget[key] = make(map[string]string)
			resolutionsByTarget[key] = make(map[string]*dashboardDailyResolution)
		}
		defaultsByTarget[key][metric] = trace.Resolved
		if trace.Resolution != nil {
			defaultsByTarget[key][metric] = trace.Resolution.Default
			resolutionsByTarget[key][metric] = trace.Resolution
		}
		placeholdersByTarget[key][metric] = trace.Placeholder
	}

	for _, target := range targets {
		key := strings.ToLower(strings.TrimSpace(target.PsKey))
		mappingID := dashboardSourceMappingID(target)
		generatedDefaults := defaultsByTarget[key]
		defaults := copyDashboardSourceMap(generatedDefaults)
		card := findDashboardSourceMappingCard(config, target.PsKey)
		if card == nil {
			continue
		}
		card["schema_version"] = dashboardSourceMappingSchema
		card["mapping_id"] = mappingID
		card["matcher_version"] = dashboardSemanticMatcherVersion
		card["dashboard_url_path"] = dashboardURL
		card["labels"] = dashboardSourceMappingLabels(locale)
		if len(generatedDefaults) == 0 {
			card["defaults"] = map[string]any{}
			card["pinned_defaults"] = map[string]any{}
			card["recommendations"] = map[string]any{}
			card["overrides"] = map[string]any{}
			card["metrics"] = []any{}
			card["candidates"] = map[string]any{}
			card["bindings"] = map[string]any{}
			continue
		}

		recommendations := make(map[string]string)
		recommendationReasons := make(map[string]string)
		needsReview := make(map[string]bool)
		unsupportedCalculated := make(map[string]bool)
		pinned := currentDefaults[mappingID]
		stateByID := dashboardStateByEntityID(states)
		for metric, generated := range generatedDefaults {
			if resolution := resolutionsByTarget[key][metric]; resolution != nil {
				defaults[metric] = resolution.Default
				needsReview[metric] = resolution.NeedsReview
				unsupportedCalculated[metric] = resolution.UnsupportedCalculated
				if match := resolution.Match; match.Confident && match.Entity != "" && !strings.EqualFold(match.Entity, resolution.Default) {
					recommendations[metric], recommendationReasons[metric] = match.Entity, match.Reason
				}
				continue
			}
			match := dashboardSemanticRecommendation(target, metric, states, singleTarget)
			if existing := strings.TrimSpace(pinned[metric]); existing != "" {
				defaults[metric] = existing
			} else if match.Confident && match.Entity != "" {
				defaults[metric] = match.Entity
			}
			if _, contracted := dashboardSemanticContractFor(metric); contracted || (metric == "load_power" && match.Confident) {
				if match.Confident && match.Entity != "" && !strings.EqualFold(match.Entity, defaults[metric]) {
					recommendations[metric] = match.Entity
					recommendationReasons[metric] = match.Reason
					needsReview[metric] = true
				} else if !match.Confident {
					existing := strings.TrimSpace(pinned[metric])
					if existing != "" {
						if state, ok := dashboardStateByEntityID(states)[strings.ToLower(existing)]; !ok || !dashboardSemanticCandidateAllowed(target, mustDashboardSemanticContract(metric), state) {
							needsReview[metric] = true
						}
					}
				}
			}
			if defaults[metric] == "" {
				defaults[metric] = generated
			}
		}
		viewIndexes := dashboardTargetViewIndexes(config, target, targets)
		bindingSources := copyDashboardSourceMap(placeholdersByTarget[key])
		// New reconciliations retain unique template placeholders until bindings are
		// built. Older dashboards and unit-test fixtures only have resolved entities,
		// so fall back to their generated defaults without weakening target scoping.
		for metric, generated := range generatedDefaults {
			if strings.TrimSpace(bindingSources[metric]) == "" {
				bindingSources[metric] = generated
			}
		}
		bindings := dashboardSourceBindingPaths(config, viewIndexes, bindingSources)
		for metric, rawPaths := range bindings {
			paths, _ := rawPaths.([]any)
			for _, rawPath := range paths {
				_ = setDashboardJSONPointer(config, stringValue(rawPath), defaults[metric])
			}
		}
		setDashboardFlowAutomaticEntities(config, viewIndexes, defaults)
		candidatesByMetric := make(map[string][]any, len(defaults))
		validOverrides := acceptedOverrides[mappingID]
		remainingCandidates := dashboardSourceTargetLimit
		for _, def := range dashboardSourceMetricDefinitions {
			defaultEntity := defaults[def.Metric]
			if _, known := defaults[def.Metric]; !known || remainingCandidates <= 0 {
				continue
			}
			var candidates []any
			if resolution := resolutionsByTarget[key][def.Metric]; resolution != nil {
				candidates = dashboardSourceCandidatesWithSemantic(target, def.Metric, defaultEntity, states, singleTarget, resolution.Match)
			} else {
				candidates = dashboardSourceCandidates(target, def.Metric, defaultEntity, states, singleTarget)
			}
			if recommendation := recommendations[def.Metric]; recommendation != "" {
				candidates = ensureDashboardRecommendedCandidate(candidates, def.Metric, recommendation, recommendationReasons[def.Metric], states)
			}
			if len(candidates) > remainingCandidates {
				candidates = candidates[:remainingCandidates]
			}
			remainingCandidates -= len(candidates)
			candidatesByMetric[def.Metric] = candidates
		}

		for metric, entity := range validOverrides {
			candidatesByMetric[metric] = ensureDashboardSourceCandidate(candidatesByMetric[metric], metric, entity)
			if metric == "p13116" {
				if state, ok := stateByID[strings.ToLower(strings.TrimSpace(entity))]; ok && dashboardIsUnsupportedCalculatedDirectSolar(state) {
					unsupportedCalculated[metric] = true
					needsReview[metric] = true
					markDashboardCalculatedCandidateUnsupported(candidatesByMetric[metric], entity)
				}
			}
		}
		for metric, candidates := range candidatesByMetric {
			for _, raw := range candidates {
				candidate := raw.(map[string]any)
				policy := assessDashboardSource(target, metric, stringValue(candidate["entity_id"]), false, states, time.Now())
				candidate["verification"] = policy.Verification
				candidate["source_kind"] = policy.SourceKind
				if policy.Verification == "verified" && stringValue(candidate["compatibility"]) == "" {
					candidate["compatibility"] = "compatible"
				} else if policy.Verification == "unverified" && stringValue(candidate["compatibility"]) != "unsupported" {
					candidate["compatibility"] = "unverified"
				}
				if policy.Verification != "verified" {
					candidate["recommended"] = false
				}
				if policy.Verification == "incompatible" {
					candidate["compatibility"] = "incompatible"
					candidate["selectable"] = false
				}
			}
		}
		for metric, rawPaths := range bindings {
			paths, _ := rawPaths.([]any)
			next := defaults[metric]
			if override := validOverrides[metric]; override != "" {
				next = override
			}
			for _, rawPath := range paths {
				_ = setDashboardJSONPointer(config, stringValue(rawPath), next)
			}
		}
		for metric, entity := range recommendations {
			if assessDashboardSource(target, metric, entity, false, states, time.Now()).Verification != "verified" {
				delete(recommendations, metric)
				delete(recommendationReasons, metric)
			}
		}
		card["defaults"] = stringMapToAny(defaults)
		card["pinned_defaults"] = stringMapToAny(defaults)
		card["recommendations"] = stringMapToAny(recommendations)
		card["overrides"] = stringMapToAny(validOverrides)
		card["metrics"] = dashboardSourceMetricConfigs(defaults, validOverrides, candidatesByMetric, recommendations, recommendationReasons, needsReview, unsupportedCalculated, locale)
		policies := make(map[string]dashboardSourcePolicy, len(defaults))
		for metric, entity := range defaults {
			manual := validOverrides[metric] != ""
			if manual {
				entity = validOverrides[metric]
			}
			policies[metric] = localizeDashboardSourcePolicy(assessDashboardSource(target, metric, entity, manual, states, time.Now()), locale)
		}
		for _, raw := range card["metrics"].([]any) {
			metric, _ := raw.(map[string]any)
			for key, value := range policies[stringValue(metric["key"])].fields() {
				metric[key] = value
			}
		}
		if err := attachDashboardSourcePolicies(config, mappingID, bindings, policies, locale); err != nil {
			return nil, nil, err
		}
		card["candidates"] = candidateMapToAny(candidatesByMetric)
		card["bindings"] = bindings
		for i := range traces {
			if strings.EqualFold(traces[i].TargetPsKey, target.PsKey) {
				paths, _ := bindings[traces[i].Metric].([]any)
				traces[i].BindingCount = len(paths)
			}
		}
	}

	return config, acceptedOverrides, nil
}

func copyDashboardSourceMap(values map[string]string) map[string]string {
	ret := make(map[string]string, len(values))
	for key, value := range values {
		ret[key] = value
	}
	return ret
}

func mustDashboardSemanticContract(metric string) dashboardSemanticContract {
	contract, _ := dashboardSemanticContractFor(metric)
	return contract
}

func extractDashboardSourceDefaults(config map[string]any) map[string]map[string]string {
	ret := make(map[string]map[string]string)
	var walk func(any)
	walk = func(value any) {
		switch typed := value.(type) {
		case map[string]any:
			if source, ok := dashboardRetainedSourceMapping(typed); ok {
				mappingID := strings.ToLower(strings.TrimSpace(stringValue(source["mapping_id"])))
				if mappingID != "" {
					ret[mappingID] = anyMapToStringMap(source["pinned_defaults"])
					if len(ret[mappingID]) == 0 {
						ret[mappingID] = anyMapToStringMap(source["defaults"])
					}
				}
			}
			for _, entry := range typed {
				walk(entry)
			}
		case []any:
			for _, entry := range typed {
				walk(entry)
			}
		}
	}
	if config != nil {
		walk(config)
	}
	return ret
}

func extractDashboardSourceOverrides(config map[string]any) map[string]map[string]string {
	ret := make(map[string]map[string]string)
	var walk func(any)
	walk = func(value any) {
		switch typed := value.(type) {
		case map[string]any:
			if source, ok := dashboardRetainedSourceMapping(typed); ok {
				mappingID := strings.ToLower(strings.TrimSpace(stringValue(source["mapping_id"])))
				if mappingID != "" {
					values := make(map[string]string)
					if raw, ok := source["overrides"].(map[string]any); ok {
						for metric, entity := range raw {
							if text := strings.TrimSpace(stringValue(entity)); text != "" {
								values[strings.ToLower(strings.TrimSpace(metric))] = text
							}
						}
					}
					if len(values) > 0 {
						ret[mappingID] = values
					}
				}
			}
			for _, entry := range typed {
				walk(entry)
			}
		case []any:
			for _, entry := range typed {
				walk(entry)
			}
		}
	}
	if config != nil {
		walk(config)
	}
	return ret
}

func dashboardSourceMetricConfigs(defaults, overrides map[string]string, candidatesByMetric map[string][]any, recommendations, recommendationReasons map[string]string, needsReview, unsupportedCalculated map[string]bool, locale dashboardLocaleBundle) []any {
	ret := make([]any, 0, len(defaults))
	for _, def := range dashboardSourceMetricDefinitions {
		defaultEntity := defaults[def.Metric]
		if _, known := defaults[def.Metric]; !known {
			continue
		}
		metric := map[string]any{
			"key": def.Metric, "group": def.Group, "icon": def.Icon, "label": localeText(locale, "source_metric_"+def.Metric, def.Label),
			"default": defaultEntity,
		}
		if recommendation := recommendations[def.Metric]; recommendation != "" {
			metric["recommendation"] = recommendation
			metric["recommendation_reason"] = recommendationReasons[def.Metric]
		}
		if needsReview[def.Metric] {
			metric["needs_review"] = true
		}
		if unsupportedCalculated[def.Metric] {
			metric["unsupported_calculated"] = true
		}
		if def.Metric == "p13116" && defaultEntity == "" {
			metric["native_unavailable"] = true
			metric["confidence"] = "low"
			metric["reason"] = "Native direct-solar source unavailable"
		}
		rules := []any{map[string]any{"type": "freshness", "max_age_seconds": int(dashboardSourceFreshness(def.Metric).Seconds())}}
		selected := defaultEntity
		if override := overrides[def.Metric]; override != "" {
			selected = override
		}
		for _, raw := range candidatesByMetric[def.Metric] {
			candidate, _ := raw.(map[string]any)
			if strings.EqualFold(stringValue(candidate["entity_id"]), selected) {
				metric["confidence"] = candidate["confidence"]
				metric["reason"] = candidate["reason"]
				break
			}
		}
		if def.Metric == "p13116" && defaults["p13112"] != "" {
			rules = append(rules, map[string]any{"type": "not_materially_greater_than", "metric": "p13112", "relative_tolerance": 0.05, "absolute_tolerance": 0.1})
		}
		metric["validation"] = map[string]any{"schema_version": dashboardSourceValidationSchema, "rules": rules}
		ret = append(ret, metric)
	}
	return ret
}

func dashboardSourceCandidates(target haDashboardTarget, metric, defaultEntity string, states []haState, singleTarget bool) []any {
	return dashboardSourceCandidatesWithSemantic(target, metric, defaultEntity, states, singleTarget, dashboardSemanticRecommendation(target, metric, states, singleTarget))
}

func dashboardSourceCandidatesWithSemantic(target haDashboardTarget, metric, defaultEntity string, states []haState, singleTarget bool, semantic dashboardSemanticMatch) []any {
	profile := dashboardMetricProfileFor(metric)
	values := make([]dashboardMetricCandidate, 0)
	values = append(values, semantic.Candidates...)
	contract, contracted := dashboardSemanticContractFor(metric)
	canonicalContract := contracted && len(contract.sources) > 0
	for _, state := range states {
		legacyCalculated := metric == "p13116" && dashboardIsUnsupportedCalculatedDirectSolar(state)
		if legacyCalculated && !strings.EqualFold(state.EntityID, defaultEntity) {
			continue
		}
		// All new canonical candidates already passed the shared gate. Only a
		// saved default may additionally remain visible for compatibility.
		if canonicalContract && !strings.EqualFold(state.EntityID, defaultEntity) {
			continue
		}
		entity, score, reason, ok := dashboardScoreMetricCandidate(target, metric, profile, state, singleTarget)
		if !ok || entity == "" {
			if !dashboardManualCandidateCompatible(target, metric, state, singleTarget) {
				continue
			}
			entity = strings.ToLower(strings.TrimSpace(state.EntityID))
			score = 1
			reason = "Compatible plant and unit; verify meaning before selecting"
		}
		recent := dashboardSourceStateRecent(state, metric, time.Now())
		if !recent && !strings.EqualFold(entity, defaultEntity) {
			continue
		}
		if strings.EqualFold(entity, defaultEntity) {
			reason = "Current automatic match"
			if legacyCalculated {
				reason = "Unsupported calculated legacy source"
				score = 0
			}
			if !recent {
				reason += " (state is stale)"
				score = 0
			}
		}
		candidate := dashboardMetricCandidate{Entity: entity, Metric: metric, Score: score, State: state.State, Unit: dashboardStateUnit(state), Source: dashboardMetricSourceCategory(target, metric, entity), Reason: reason}
		if canonicalContract {
			eligible := false
			for _, accepted := range semantic.Candidates {
				if strings.EqualFold(accepted.Entity, entity) {
					eligible = true
					break
				}
			}
			if !eligible {
				candidate.Score, candidate.Compatibility, candidate.Reason = 0, "unsupported", "Preserved unverified daily source"
			}
		}
		if legacyCalculated {
			candidate.Provenance = "calculated_legacy"
			candidate.Period = "day"
			candidate.Compatibility = "unsupported"
		}
		found := false
		for index := range values {
			if strings.EqualFold(values[index].Entity, entity) {
				if values[index].Provenance == "" && candidate.Score > values[index].Score {
					values[index] = candidate
				}
				found = true
				break
			}
		}
		if !found {
			values = append(values, candidate)
		}
	}
	sort.SliceStable(values, func(i, j int) bool {
		iDefault := strings.EqualFold(values[i].Entity, defaultEntity)
		jDefault := strings.EqualFold(values[j].Entity, defaultEntity)
		if iDefault != jDefault {
			return iDefault
		}
		if values[i].Score == values[j].Score {
			return values[i].Entity < values[j].Entity
		}
		return values[i].Score > values[j].Score
	})
	limit := dashboardSourceRecommendedLimit + dashboardSourceAdditionalLimit
	if len(values) > limit {
		values = values[:limit]
	}
	stateByID := dashboardStateByEntityID(states)
	ret := make([]any, 0, len(values)+1)
	foundDefault := false
	for _, value := range values {
		if strings.EqualFold(value.Entity, defaultEntity) {
			foundDefault = true
		}
		state := stateByID[strings.ToLower(value.Entity)]
		device := ""
		if state.Attributes != nil {
			device = strings.TrimSpace(stringValue(state.Attributes["device_name"]))
		}
		recommended := value.Compatibility != "unsupported" && value.Compatibility != "unverified" && (semantic.Confident || (!canonicalContract && metric != "pv_power" && value.Score >= 200))
		if recommended {
			count := 0
			for _, previous := range ret {
				entry, _ := previous.(map[string]any)
				if entry["recommended"] == true {
					count++
				}
			}
			recommended = count < dashboardSourceRecommendedLimit
		}
		candidate := map[string]any{"entity_id": value.Entity, "device": device, "point_id": metric, "score": value.Score, "confidence": dashboardSourceConfidence(value.Score), "reason": value.Reason, "source": value.Source, "recommended": recommended}
		if value.PointID != "" {
			candidate["canonical_point"] = value.PointID
		}
		if value.Provenance != "" {
			candidate["provenance"] = value.Provenance
		}
		if value.Period != "" {
			candidate["period"] = value.Period
		}
		if value.Scope != "" {
			candidate["scope"] = value.Scope
		}
		if value.Role != "" {
			candidate["role"] = value.Role
		}
		if value.Compatibility != "" {
			candidate["compatibility"] = value.Compatibility
		}
		if value.Compatibility == "unsupported" {
			candidate["selectable"] = false
		}
		ret = append(ret, candidate)
	}
	if !foundDefault && defaultEntity != "" {
		fallback := map[string]any{"entity_id": defaultEntity, "point_id": metric, "score": 0, "confidence": "low", "reason": "Current automatic match", "recommended": false}
		if canonicalContract {
			fallback["reason"], fallback["compatibility"], fallback["selectable"] = "Preserved unverified daily source", "unsupported", false
		}
		if state, ok := stateByID[strings.ToLower(defaultEntity)]; ok && metric == "p13116" && dashboardIsUnsupportedCalculatedDirectSolar(state) {
			fallback["reason"] = "Unsupported calculated legacy source"
			fallback["provenance"] = "calculated_legacy"
			fallback["compatibility"] = "unsupported"
			fallback["selectable"] = false
		}
		ret = append([]any{fallback}, ret...)
		if len(ret) > limit {
			ret = ret[:limit]
		}
	}
	return ret
}

func ensureDashboardRecommendedCandidate(candidates []any, metric, entity, reason string, states []haState) []any {
	for index, raw := range candidates {
		candidate, _ := raw.(map[string]any)
		if strings.EqualFold(stringValue(candidate["entity_id"]), entity) {
			candidate["recommended"] = true
			candidate["reason"] = reason
			if index > 0 {
				ret := append([]any{candidate}, candidates[:index]...)
				ret = append(ret, candidates[index+1:]...)
				return ret
			}
			return candidates
		}
	}
	state := dashboardStateByEntityID(states)[strings.ToLower(strings.TrimSpace(entity))]
	candidate := map[string]any{
		"entity_id": entity, "point_id": metric, "score": 10000, "confidence": "high",
		"reason": reason, "source": "semantic", "recommended": true,
	}
	if state.Attributes != nil {
		candidate["device"] = strings.TrimSpace(stringValue(state.Attributes["device_name"]))
	}
	ret := append([]any{candidate}, candidates...)
	limit := dashboardSourceRecommendedLimit + dashboardSourceAdditionalLimit
	if len(ret) > limit {
		ret = ret[:limit]
	}
	return ret
}

func dashboardSourceConfidence(score int) string {
	if score >= 200 {
		return "high"
	}
	if score >= 100 {
		return "medium"
	}
	return "low"
}

func findDashboardSourceMappingCard(config map[string]any, mappingID string) map[string]any {
	var found map[string]any
	var walk func(any)
	walk = func(value any) {
		if found != nil {
			return
		}
		switch typed := value.(type) {
		case map[string]any:
			if stringValue(typed["type"]) == dashboardSourceMappingCardType && strings.EqualFold(stringValue(typed["mapping_id"]), mappingID) {
				found = typed
				return
			}
			for _, entry := range typed {
				walk(entry)
			}
		case []any:
			for _, entry := range typed {
				walk(entry)
			}
		}
	}
	walk(config)
	return found
}

func dashboardTargetViewIndexes(config map[string]any, target haDashboardTarget, targets []haDashboardTarget) []int {
	views, _ := config["views"].([]any)
	ret := make([]int, 0)
	for index, raw := range views {
		view, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if len(targets) == 1 {
			ret = append(ret, index)
			continue
		}
		matched, ok := dashboardTargetForView(view, targets)
		if ok && strings.EqualFold(matched.PsKey, target.PsKey) {
			ret = append(ret, index)
			continue
		}
		path := strings.ToLower(strings.TrimSpace(stringValue(view["path"])))
		prefix := strings.ToLower(strings.TrimSpace(target.ViewPath))
		if prefix != "" && (path == prefix || strings.HasPrefix(path, prefix+"-")) {
			ret = append(ret, index)
		}
	}
	return ret
}

func dashboardSourceBindingPaths(config map[string]any, viewIndexes []int, defaults map[string]string) map[string]any {
	ret := make(map[string]any)
	views, _ := config["views"].([]any)
	for metric, defaultEntity := range defaults {
		paths := make([]any, 0)
		for _, index := range viewIndexes {
			if index < 0 || index >= len(views) {
				continue
			}
			collectDashboardEntityPaths(views[index], defaultEntity, "/views/"+strconv.Itoa(index), &paths)
		}
		ret[metric] = paths
	}
	return ret
}

func setDashboardFlowAutomaticEntities(config map[string]any, viewIndexes []int, defaults map[string]string) {
	views, _ := config["views"].([]any)
	var walk func(any)
	walk = func(value any) {
		switch typed := value.(type) {
		case map[string]any:
			if stringValue(typed["type"]) == dashboardEnergyFlowCardType {
				entities, _ := typed["entities"].(map[string]any)
				automatic := make(map[string]any)
				for key, metric := range dashboardFlowEntityMetrics {
					defaultEntity := defaults[metric]
					if defaultEntity != "" && strings.EqualFold(stringValue(entities[key]), defaultEntity) {
						automatic[key] = defaultEntity
					}
				}
				if len(automatic) > 0 {
					typed["automatic_entities"] = automatic
				} else {
					delete(typed, "automatic_entities")
				}
				return
			}
			for _, entry := range typed {
				walk(entry)
			}
		case []any:
			for _, entry := range typed {
				walk(entry)
			}
		}
	}
	for _, index := range viewIndexes {
		if index >= 0 && index < len(views) {
			walk(views[index])
		}
	}
}

func validateDashboardSourceOverrides(mappingID string, defaults, requested, persisted map[string]string, target haDashboardTarget, singleTarget bool, states []haState) map[string]string {
	return validateDashboardSourceOverridesWithMatches(mappingID, defaults, requested, persisted, target, singleTarget, states, nil)
}

func validateDashboardSourceOverridesWithMatches(mappingID string, defaults, requested, persisted map[string]string, target haDashboardTarget, singleTarget bool, states []haState, matches map[string]dashboardSemanticMatch) map[string]string {
	ret := make(map[string]string)
	stateByID := dashboardStateByEntityID(states)
	registryAvailable := dashboardRegistryMetadataAvailable(states)
	for metric, rawEntity := range requested {
		entity := strings.TrimSpace(rawEntity)
		if _, known := defaults[metric]; !known || entity == "" {
			fmtDashboardSourceWarning(mappingID, metric, entity, "unknown metric or empty entity")
			continue
		}
		entityKey := strings.ToLower(entity)
		state, currentlyPresent := stateByID[entityKey]
		currentlyCompatible := false
		structurallyCompatible := false
		if currentlyPresent {
			resolved, _, _, ok := dashboardScoreMetricCandidate(target, metric, dashboardMetricProfileFor(metric), state, singleTarget)
			structurallyCompatible = (ok && strings.EqualFold(resolved, entity)) || dashboardManualCandidateCompatible(target, metric, state, singleTarget)
			if dashboardIsCanonicalDailyMetric(metric) {
				structurallyCompatible = dashboardManualCandidateCompatible(target, metric, state, singleTarget)
			}
			currentlyCompatible = structurallyCompatible
			if contract, contracted := dashboardSemanticContractFor(metric); contracted && len(contract.sources) > 0 {
				if match, shared := matches[metric]; shared {
					currentlyCompatible = false
					for _, candidate := range match.Candidates {
						if strings.EqualFold(candidate.Entity, entity) {
							currentlyCompatible = true
							break
						}
					}
				} else {
					currentlyCompatible = dashboardCanonicalCandidateCompatible(target, metric, state, singleTarget, registryAvailable)
				}
			}
			if _, shared := matches[metric]; !shared {
				currentlyCompatible = currentlyCompatible && dashboardSourceStateRecent(state, metric, time.Now())
			}
		}
		previouslyAccepted := strings.EqualFold(strings.TrimSpace(persisted[metric]), entity)
		if previouslyAccepted {
			// Preservation is not permission to render a measurement. A formerly
			// accepted incompatible source remains inspectable under its identity.
			ret[metric] = entity
			continue
		}
		if currentlyCompatible && assessDashboardSource(target, metric, entity, true, states, time.Now()).Verification != "incompatible" {
			ret[metric] = entity
			continue
		}
		fmtDashboardSourceWarning(mappingID, metric, entity, "entity is not a compatible candidate for this target")
	}
	return ret
}

func dashboardSourceFreshness(metric string) time.Duration {
	if dashboardMetricProfileFor(metric).Kind == dashboardMetricKindEnergy {
		return 36 * time.Hour
	}
	return 30 * time.Minute
}

func dashboardSourceStateRecent(state haState, metric string, now time.Time) bool {
	raw := strings.TrimSpace(state.LastUpdated)
	if raw == "" {
		raw = strings.TrimSpace(state.LastChanged)
	}
	if raw == "" {
		return true
	}
	updated, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return false
	}
	return !updated.After(now.Add(5*time.Minute)) && now.Sub(updated) <= dashboardSourceFreshness(metric)
}

func ensureDashboardSourceCandidate(candidates []any, metric, entity string) []any {
	for _, raw := range candidates {
		candidate, _ := raw.(map[string]any)
		if strings.EqualFold(stringValue(candidate["entity_id"]), entity) {
			return candidates
		}
	}
	manual := map[string]any{"entity_id": entity, "point_id": metric, "score": 10000, "confidence": "manual", "reason": "Current manual selection", "source": "manual", "recommended": true}
	ret := make([]any, 0, len(candidates)+1)
	if len(candidates) > 0 {
		ret = append(ret, candidates[0], manual)
		ret = append(ret, candidates[1:]...)
	} else {
		ret = append(ret, manual)
	}
	limit := dashboardSourceRecommendedLimit + dashboardSourceAdditionalLimit
	if len(ret) > limit {
		ret = ret[:limit]
	}
	for index, raw := range ret {
		if candidate, ok := raw.(map[string]any); ok {
			candidate["recommended"] = index < dashboardSourceRecommendedLimit
		}
	}
	return ret
}

func markDashboardCalculatedCandidateUnsupported(candidates []any, entity string) {
	for _, raw := range candidates {
		candidate, _ := raw.(map[string]any)
		if !strings.EqualFold(stringValue(candidate["entity_id"]), entity) {
			continue
		}
		candidate["reason"] = "Unsupported calculated legacy source"
		candidate["provenance"] = "calculated_legacy"
		candidate["compatibility"] = "unsupported"
		candidate["selectable"] = false
		candidate["confidence"] = "low"
		return
	}
}

func fmtDashboardSourceWarning(mappingID, metric, entity, reason string) {
	// Entity IDs are safe diagnostics; credentials and state values are intentionally excluded.
	fmt.Printf("Warning: ignoring dashboard source override mapping=%s metric=%s entity=%s: %s.\n", mappingID, metric, entity, reason)
}

func setDashboardJSONPointer(root any, path string, next any) bool {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if path == "" || len(parts) == 0 {
		return false
	}
	var current any = root
	for index, escaped := range parts {
		part := strings.ReplaceAll(strings.ReplaceAll(escaped, "~1", "/"), "~0", "~")
		last := index == len(parts)-1
		switch typed := current.(type) {
		case map[string]any:
			if last {
				if _, ok := typed[part]; !ok {
					return false
				}
				typed[part] = next
				return true
			}
			current = typed[part]
		case []any:
			position, err := strconv.Atoi(part)
			if err != nil || position < 0 || position >= len(typed) {
				return false
			}
			if last {
				typed[position] = next
				return true
			}
			current = typed[position]
		default:
			return false
		}
	}
	return false
}

func collectDashboardEntityPaths(value any, entity, path string, paths *[]any) {
	switch typed := value.(type) {
	case map[string]any:
		if typed == nil || (stringValue(typed["type"]) == dashboardSourceMappingCardType) {
			return
		}
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			collectDashboardEntityPaths(typed[key], entity, path+"/"+escapeJSONPointer(key), paths)
		}
	case []any:
		for index, entry := range typed {
			collectDashboardEntityPaths(entry, entity, path+"/"+strconv.Itoa(index), paths)
		}
	case string:
		if strings.EqualFold(typed, entity) {
			*paths = append(*paths, path)
		}
	}
}

func normalizeDashboardStructure(config map[string]any) (map[string]any, error) {
	if config == nil {
		return nil, nil
	}
	data, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	var normalized map[string]any
	if err := json.Unmarshal(data, &normalized); err != nil {
		return nil, err
	}
	if err := normalizeDashboardNativeProjections(normalized); err != nil {
		return nil, &dashboardNativeOwnershipError{cause: err}
	}
	var walk func(any)
	walk = func(value any) {
		switch typed := value.(type) {
		case map[string]any:
			if source, ok := dashboardRetainedSourceMapping(typed); ok {
				typed = source
				mappingID := strings.ToLower(strings.TrimSpace(stringValue(typed["mapping_id"])))
				defaults := anyMapToStringMap(typed["defaults"])
				overrides := anyMapToStringMap(typed["overrides"])
				bindings, _ := typed["bindings"].(map[string]any)
				for metric, defaultEntity := range defaults {
					effective := defaultEntity
					if override := overrides[metric]; override != "" {
						effective = override
					}
					paths, _ := bindings[metric].([]any)
					for _, rawPath := range paths {
						path := stringValue(rawPath)
						if current, ok := getDashboardJSONPointer(normalized, path); ok && strings.EqualFold(stringValue(current), effective) {
							setDashboardJSONPointer(normalized, path, "__gosungrow_source__"+mappingID+"__"+metric)
						}
					}
				}
				delete(typed, "overrides")
				delete(typed, "bindings")
				delete(typed, "candidates")
				delete(typed, "recommendations")
				delete(typed, "pinned_defaults")
				delete(typed, "defaults")
				delete(typed, "matcher_version")
				if metrics, ok := typed["metrics"].([]any); ok {
					for _, rawMetric := range metrics {
						if metric, ok := rawMetric.(map[string]any); ok {
							for _, key := range []string{"entity_id", "selection_origin", "source_kind", "verification", "display_decision", "validation_schema", "default", "candidates", "selected", "status", "warning", "value", "unit", "live_status", "confidence", "reason", "recommendation", "recommendation_reason", "needs_review", "unsupported_calculated", "native_unavailable"} {
								delete(metric, key)
							}
						}
					}
				}
			}
			delete(typed, "source_policy")
			delete(typed, "automatic_entities")
			for _, entry := range typed {
				walk(entry)
			}
		case []any:
			for _, entry := range typed {
				walk(entry)
			}
		}
	}
	walk(normalized)
	return normalized, nil
}

func getDashboardJSONPointer(root any, path string) (any, bool) {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if path == "" || len(parts) == 0 {
		return nil, false
	}
	current := root
	for _, escaped := range parts {
		part := strings.ReplaceAll(strings.ReplaceAll(escaped, "~1", "/"), "~0", "~")
		switch typed := current.(type) {
		case map[string]any:
			var ok bool
			current, ok = typed[part]
			if !ok {
				return nil, false
			}
		case []any:
			position, err := strconv.Atoi(part)
			if err != nil || position < 0 || position >= len(typed) {
				return nil, false
			}
			current = typed[position]
		default:
			return nil, false
		}
	}
	return current, true
}

func hashDashboardStructure(config map[string]any) (string, error) {
	normalized, err := normalizeDashboardStructure(config)
	if err != nil {
		return "", err
	}
	return hashCanonicalJSON(normalized)
}

func dashboardModifiedOutsideGoSungrow(current, desired map[string]any, state *haDashboardState) (bool, error) {
	if current == nil || state == nil {
		return false, nil
	}
	currentHash, err := hashCanonicalJSON(current)
	if err != nil {
		return false, err
	}
	if state.DashboardHash != "" && currentHash == state.DashboardHash {
		return false, nil
	}
	currentStructureHash, err := hashDashboardStructure(current)
	if err != nil {
		var ownership *dashboardNativeOwnershipError
		if errors.As(err, &ownership) {
			return true, nil
		}
		return false, err
	}
	if state.DashboardStructureHash != "" {
		return currentStructureHash != state.DashboardStructureHash, nil
	}
	// State files written before 3.2.0 have no structure hash. Only accept a
	// source-only difference when the normalized current and desired structures match.
	desiredStructureHash, err := hashDashboardStructure(desired)
	if err != nil {
		return false, err
	}
	return currentStructureHash != desiredStructureHash, nil
}

func anyMapToStringMap(value any) map[string]string {
	raw, _ := value.(map[string]any)
	ret := make(map[string]string, len(raw))
	for key, entry := range raw {
		if text := strings.TrimSpace(stringValue(entry)); text != "" {
			ret[strings.ToLower(strings.TrimSpace(key))] = text
		}
	}
	return ret
}

func dashboardSourceMappingLabels(locale dashboardLocaleBundle) map[string]any {
	return map[string]any{
		"title": localeText(locale, "source_title", "Data Sources"), "subtitle": localeText(locale, "source_subtitle", "Review automatic matches or choose a dashboard override."),
		"automatic": localeText(locale, "source_automatic", "Automatic"), "manual": localeText(locale, "source_manual", "Manual"), "needs_review": localeText(locale, "source_needs_review", "Needs review"), "unavailable": localeText(locale, "unavailable", "Unavailable"),
		"configure": localeText(locale, "source_configure", "Configure"), "recommended": localeText(locale, "source_recommended", "Recommended"), "other": localeText(locale, "source_other", "Other compatible entities"),
		"search": localeText(locale, "source_search", "Search entities"), "use_source": localeText(locale, "source_use", "Use this source"), "reset": localeText(locale, "source_reset", "Reset to automatic"), "cancel": localeText(locale, "source_cancel", "Cancel"),
		"saved": localeText(locale, "source_saved", "Data source saved."), "readonly": localeText(locale, "source_readonly", "Only Home Assistant administrators can change data sources."),
		"source_match_update":           localeText(locale, "source_match_update", "A safer automatic source is available."),
		"source_withheld":               localeText(locale, "source_withheld", "Source withheld. Review Data Sources."),
		"source_manual_unverified":      localeText(locale, "source_manual_unverified", "Unverified manual source. Review Data Sources."),
		"source_unverified":             localeText(locale, "source_unverified", "Unverified manual source"),
		"source_meaning_verified":       localeText(locale, "source_meaning_verified", "Source meaning verified"),
		"source_meaning_unverified":     localeText(locale, "source_meaning_unverified", "Source meaning could not be verified"),
		"source_match_unverified":       localeText(locale, "source_match_unverified", "The current automatic source could not be verified."),
		"source_adopted":                localeText(locale, "source_adopted", "Automatic source updated."),
		"source_legacy_automatic":       localeText(locale, "source_legacy_automatic", "Legacy automatic — review required"),
		"source_unsupported_calculated": localeText(locale, "source_unsupported_calculated", "Unsupported calculated source"),
		"source_native_unavailable":     localeText(locale, "source_native_unavailable", "Native source unavailable"),
		"source_recommended_automatic":  localeText(locale, "source_recommended_automatic", "Recommended automatic source"),
		"source_recommendation_help":    localeText(locale, "source_recommendation_help", "Select the highlighted source below, then choose Use this source."),
		"source_unavailable_warning":    localeText(locale, "source_unavailable_warning", "The selected entity is unavailable or non-numeric."),
		"source_stale_warning":          localeText(locale, "source_stale_warning", "The selected entity has not updated recently."),
		"source_physical_warning":       localeText(locale, "source_physical_warning", "Selected value ({value}) exceeds solar production ({reference}). Review this source."),
		"source_confirm_warning":        localeText(locale, "source_confirm_warning", "Use this source anyway?"),
		"source_stale":                  localeText(locale, "source_stale", "Dashboard changed; reload and try again."),
		"source_incompatible":           localeText(locale, "source_incompatible", "This entity is no longer an available compatible source."),
		"source_save_error":             localeText(locale, "source_save_error", "Could not save the data source. Check your administrator access and connection, then try again."),
		"confidence_high":               localeText(locale, "source_confidence_high", "High confidence"),
		"confidence_medium":             localeText(locale, "source_confidence_medium", "Medium confidence"),
		"confidence_low":                localeText(locale, "source_confidence_low", "Low confidence"),
		"confidence_manual":             localeText(locale, "source_confidence_manual", "User selected"),
		"confidence_unknown":            localeText(locale, "source_confidence_unknown", "Confidence unavailable"),
		"source_compatible":             localeText(locale, "source_compatible", "Compatible source"),
		"groups":                        map[string]any{"live_power": localeText(locale, "source_group_live", "Live power"), "today_energy": localeText(locale, "source_group_today", "Today's energy"), "battery": localeText(locale, "source_group_battery", "Battery"), "energy_summary": localeText(locale, "source_group_summary", "Energy summary")},
	}
}

func localeText(locale dashboardLocaleBundle, key, fallback string) string {
	if text := strings.TrimSpace(locale.Dashboard[key]); text != "" {
		return text
	}
	return fallback
}
func dashboardSourceMappingID(target haDashboardTarget) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(target.PsID) + "\x00" + strings.TrimSpace(target.PsKey)))
	return "source-" + hex.EncodeToString(sum[:6])
}
func stringMapToAny(values map[string]string) map[string]any {
	ret := make(map[string]any, len(values))
	for key, value := range values {
		ret[key] = value
	}
	return ret
}
func candidateMapToAny(values map[string][]any) map[string]any {
	ret := make(map[string]any, len(values))
	for key, value := range values {
		ret[key] = value
	}
	return ret
}
func intValue(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case float64:
		return int(typed)
	default:
		return 0
	}
}
func escapeJSONPointer(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, "~", "~0"), "/", "~1")
}
