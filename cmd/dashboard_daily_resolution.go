package cmd

import (
	"strings"
	"time"
)

// composeDashboardSources keeps placeholders until the final capability
// decision, then builds bindings at their post-pruning positions.
func composeDashboardSources(config, current map[string]any, persisted map[string]map[string]string, targets []haDashboardTarget, states []haState, dashboardURL string, locale dashboardLocaleBundle) (map[string]any, map[string]map[string]string, dashboardRemapReport) {
	_, report := remapDashboardEntitiesWithReport(config, targets, states)
	traces, accepted := prepareDashboardSourceTraces(report.Traces, targets, states, extractDashboardSourceDefaults(current), extractDashboardSourceOverrides(current), acceptedDashboardSourceOverrides(current, persisted))
	config = pruneDashboardForUnavailableMetricsWithTraces(config, targets, states, traces)
	config, accepted, err := applyDashboardSourceMappingsWithTraces(config, current, targets, states, traces, accepted, dashboardURL, locale)
	finalReport := dashboardReportFromTraces(traces)
	finalReport.SourcePolicyError = err
	return config, accepted, finalReport
}

func prepareDashboardSourceTraces(traces []dashboardMetricTrace, targets []haDashboardTarget, states []haState, pinned, requested, persisted map[string]map[string]string) ([]dashboardMetricTrace, map[string]map[string]string) {
	now := time.Now()
	ret := append([]dashboardMetricTrace(nil), traces...)
	accepted := make(map[string]map[string]string)
	stateByID := dashboardStateByEntityID(states)
	singleTarget := len(targets) == 1
	for _, target := range targets {
		key := strings.ToLower(strings.TrimSpace(target.PsKey))
		mappingID := dashboardSourceMappingID(target)
		defaults := make(map[string]string)
		matches := make(map[string]dashboardSemanticMatch)
		for i := range ret {
			trace := &ret[i]
			if !strings.EqualFold(strings.TrimSpace(trace.TargetPsKey), key) {
				continue
			}
			metric := strings.ToLower(strings.TrimSpace(trace.Metric))
			if trace.Placeholder == "" {
				trace.Placeholder = trace.Resolved
			}
			if !dashboardIsCanonicalDailyMetric(metric) && dashboardPlantFields[metric] == "" {
				if trace.Resolved != "" {
					defaults[metric] = trace.Resolved
					if existing := strings.TrimSpace(pinned[mappingID][metric]); existing != "" {
						defaults[metric] = existing
					}
				}
				continue
			}
			match := dashboardSemanticMatch{}
			if trace.Resolution != nil {
				match = trace.Resolution.Match
			} else {
				match = dashboardSemanticRecommendationAt(target, metric, states, singleTarget, now)
			}
			existing := strings.TrimSpace(pinned[mappingID][metric])
			if match.Confident && existing != "" {
				match = match.keepingPlantCopy(existing)
			}
			resolution := &dashboardDailyResolution{Match: match}
			if match.Confident {
				resolution.Default = match.Entity
			}
			if (metric == "load_power" || metric == "p13141") && match.Entity == "" {
				resolution.Default = trace.Resolved
			}
			if existing != "" {
				resolution.Pinned = true
				if !shouldReplaceDashboardPin(target, metric, existing, match, states, stateByID[strings.ToLower(existing)], now) {
					resolution.Default = existing
					// A lower fallback can be available while the preferred pin is stale.
					// Keep it out of the upgrade notice without changing candidate eligibility.
					if dashboardPlantFields[metric] != "" && match.Confident && !strings.EqualFold(existing, match.Entity) {
						prior := stateByID[strings.ToLower(existing)]
						if (metric == "pv_power" && strings.EqualFold(prior.RegistryUniqueID, dashboardPlantPVUniqueID(target))) ||
							strings.EqualFold(prior.RegistryUniqueID, plantDetailIdentity(target, metric)) {
							resolution.Match.Confident = false
						}
					}
				}
			}
			trace.Resolution = resolution
			defaults[metric] = resolution.Default // The metric is known even without an automatic entity.
			matches[metric] = match
		}
		valid := validateDashboardSourceOverridesWithMatches(mappingID, defaults, requested[mappingID], persisted[mappingID], target, singleTarget, states, matches)
		if len(valid) > 0 {
			accepted[mappingID] = valid
		}
		for i := range ret {
			trace := &ret[i]
			if !strings.EqualFold(strings.TrimSpace(trace.TargetPsKey), key) || trace.Resolution == nil {
				continue
			}
			resolution := trace.Resolution
			resolution.Override = valid[trace.Metric]
			trace.Resolved, trace.Source = resolution.Default, "canonical"
			if resolution.Pinned {
				trace.Source = "pinned"
			}
			if resolution.Override != "" {
				trace.Resolved, trace.Source = resolution.Override, "manual"
			}
			resolution.Policy = assessDashboardSource(target, trace.Metric, trace.Resolved, resolution.Override != "", states, now)
			resolution.NeedsReview = resolution.Match.Ambiguous || resolution.Policy.Verification != "verified" || (resolution.Match.Confident && !strings.EqualFold(resolution.Match.Entity, resolution.Default))
			if state, ok := stateByID[strings.ToLower(trace.Resolved)]; !ok || !dashboardStateHasUsableNumericValue(state) || !dashboardSourceStateRecent(state, trace.Metric, now) {
				resolution.NeedsReview = true
			}
			if state, ok := stateByID[strings.ToLower(trace.Resolved)]; ok && trace.Metric == "p13116" && dashboardIsUnsupportedCalculatedDirectSolar(state) {
				resolution.UnsupportedCalculated, resolution.NeedsReview = true, true
			}
			if trace.Resolved == "" {
				trace.Source = "unavailable"
			}
			trace.Candidates = append([]dashboardMetricCandidate(nil), resolution.Match.Candidates...)
			if len(trace.Candidates) > dashboardSourceRecommendedLimit {
				trace.Candidates = trace.Candidates[:dashboardSourceRecommendedLimit]
			}
		}
	}
	return ret, accepted
}

// Compare the saved default independently of the active manual override.
// The resolver already checked freshness, units, ownership and uniqueness.
func shouldReplaceDashboardPin(target haDashboardTarget, metric, pinned string, match dashboardSemanticMatch, states []haState, prior haState, now time.Time) bool {
	if dashboardPlantFields[metric] == "" || !match.Confident || match.Entity == "" || strings.EqualFold(match.Entity, pinned) {
		return false
	}
	next := assessDashboardSource(target, metric, match.Entity, false, states, now)
	if next.Verification != "verified" {
		return false
	}
	current := assessDashboardSource(target, metric, pinned, false, states, now)
	if current.Verification == "incompatible" {
		return true
	}
	identity := strings.TrimSpace(prior.RegistryUniqueID)
	if identity == "" || current.SourceKind == "plant_canonical" {
		return false
	}
	if current.SourceKind == "plant_direct" {
		return next.SourceKind == "plant_canonical"
	}
	if next.SourceKind != "plant_direct" && next.SourceKind != "plant_canonical" {
		return false
	}
	// A known inverter is lower priority even when it cannot represent a multi-inverter total.
	if current.Verification == "verified" {
		return true
	}
	if metric != "pv_power" || reservedPlantDetail(prior) {
		return false
	}
	contract, _ := dashboardSemanticContractFor(metric)
	return dashboardSemanticCandidateAllowed(target, contract, prior)
}

func dashboardReportFromTraces(traces []dashboardMetricTrace) dashboardRemapReport {
	report := dashboardRemapReport{TotalRefs: len(traces), Traces: traces}
	for _, trace := range traces {
		if trace.Resolved == "" {
			reason := trace.Reason
			if reason == "" {
				reason = "No usable source"
			}
			if trace.Resolution != nil {
				reason = trace.Resolution.Match.Reason
			}
			report.Unresolved = append(report.Unresolved, dashboardUnresolvedEntityRef{Entity: trace.Placeholder, Metric: trace.Metric, Reason: reason})
		} else if trace.Placeholder != "" && !strings.EqualFold(trace.Placeholder, trace.Resolved) {
			report.Remapped = append(report.Remapped, dashboardEntityRemap{From: trace.Placeholder, To: trace.Resolved, Metric: trace.Metric, Source: trace.Source})
		}
	}
	return report
}
