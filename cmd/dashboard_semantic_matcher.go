package cmd

import (
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/roth-andreas/gosungrow-home-assistant/cmdHassio"
)

const dashboardSemanticMatcherVersion = 8

type dashboardSemanticSourceSpec struct {
	Identifier     string
	CanonicalPoint string
	Provenance     string
	Period         string
	Scope          string
	Score          int
}

type dashboardSemanticContract struct {
	metric          string
	aliases         []string
	requiredMeaning []string
	forbidden       []string
	allowedRoles    map[string]bool
	daily           bool
	sources         []dashboardSemanticSourceSpec
}

type dashboardSemanticMatch struct {
	Ambiguous  bool
	Entity     string
	Score      int
	Reason     string
	Confident  bool
	Candidates []dashboardMetricCandidate
}

func dashboardSemanticContractFor(metric string) (dashboardSemanticContract, bool) {
	native := func(identifier, canonical, scope string, score int) dashboardSemanticSourceSpec {
		return dashboardSemanticSourceSpec{Identifier: identifier, CanonicalPoint: canonical, Provenance: "native", Period: "day", Scope: scope, Score: score}
	}
	verifiedAlias := func(identifier, canonical, scope string, score int) dashboardSemanticSourceSpec {
		return dashboardSemanticSourceSpec{Identifier: identifier, CanonicalPoint: canonical, Provenance: "verified_alias", Period: "day", Scope: scope, Score: score}
	}
	contracts := map[string]dashboardSemanticContract{
		"pv_power": {
			metric: "pv_power", aliases: []string{"plant_active_power", "inverter_active_power", "pv_active_power"},
			requiredMeaning: []string{"pv", "solar", "generation", "active_power", "total_dc_power", "dc_power", "plant_power", "p13003", "p83076", "p83033", "p83002"},
			forbidden:       []string{"phase_a", "phase_b", "phase_c"},
			allowedRoles:    map[string]bool{"inverter": true, "ess": true, "plant": true},
		},
		"p13112": {
			metric: "p13112", daily: true,
			sources: []dashboardSemanticSourceSpec{
				native("p13112", "p13112", "plant", 1000), native("p83022", "p13112", "plant", 980),
				native("p83009", "p13112", "inverter", 920), native("p1", "p13112", "inverter", 900),
				verifiedAlias("daily_generation", "p13112", "inverter", 880), verifiedAlias("generation_today", "p13112", "inverter", 870),
			},
			forbidden: []string{"p13122", "p13173", "feed_in", "feedin", "export", "import", "purchased", "theoretical"},
		},
		"p13116": {
			metric: "p13116", daily: true,
			sources:   []dashboardSemanticSourceSpec{native("p13116", "p13116", "plant", 1000), native("p83097", "p13116", "plant", 980)},
			forbidden: []string{"pv_consumption_energy", "pv_to_load_energy"},
		},
		"p13173": {
			metric: "p13173", daily: true,
			sources: []dashboardSemanticSourceSpec{
				native("p13173", "p13173", "plant", 1000), native("p83119", "p13173", "plant", 980),
				native("p83072", "p13173", "plant", 960),
				verifiedAlias("feed_in_energy_today", "p13173", "plant", 950), verifiedAlias("export_energy_today", "p13173", "plant", 940),
				verifiedAlias("pv_to_grid_energy", "p13173", "plant", 930),
			},
			forbidden: []string{"import", "purchased", "p83102"},
		},
		"p13147": {
			metric: "p13147", daily: true,
			sources: []dashboardSemanticSourceSpec{
				native("p13147", "p13147", "plant", 1000), native("p83102", "p13147", "plant", 980),
				verifiedAlias("energy_purchased_today", "p13147", "plant", 950), verifiedAlias("import_energy_today", "p13147", "plant", 940),
				verifiedAlias("grid_to_load_energy", "p13147", "plant", 930),
			},
			forbidden: []string{"feed_in", "feedin", "export", "p13173", "p83119", "p83072"},
		},
		"p13199": {
			metric: "p13199", daily: true,
			sources: []dashboardSemanticSourceSpec{
				native("p13199", "p13199", "plant", 1000), native("p83118", "p13199", "plant", 980),
				verifiedAlias("daily_total_energy", "p13199", "plant", 960),
				verifiedAlias("total_daily_energy", "p13199", "plant", 950),
				verifiedAlias("total_load_energy", "p13199", "plant", 940),
				verifiedAlias("daily_load_consumption", "p13199", "plant", 930),
				verifiedAlias("daily_load_energy_consumption", "p13199", "plant", 920),
				verifiedAlias("daily_home_consumption", "p13199", "plant", 910),
			},
			forbidden: []string{"feed_in", "feedin", "export", "import", "purchased", "battery", "generation", "total_energy"},
		},
	}
	contract, ok := contracts[strings.ToLower(strings.TrimSpace(metric))]
	return contract, ok
}

func dashboardSemanticProfile(metric string, contract dashboardSemanticContract) dashboardMetricProfile {
	profile := dashboardMetricProfileFor(metric)
	profile.Aliases = append(append([]string{}, contract.aliases...), profile.Aliases...)
	return profile
}

func dashboardSemanticRecommendation(target haDashboardTarget, metric string, states []haState, singleTarget bool) dashboardSemanticMatch {
	return dashboardSemanticRecommendationAt(target, metric, states, singleTarget, time.Now())
}

func dashboardSemanticRecommendationAt(target haDashboardTarget, metric string, states []haState, singleTarget bool, now time.Time) dashboardSemanticMatch {
	if strings.EqualFold(metric, "pv_power") {
		if match := dashboardPlantPVRecommendation(target, states, now); match.Entity != "" {
			return match
		}
	}
	if match := dashboardDirectRecommendation(target, metric, states, now); match.Entity != "" {
		return match
	}
	if metric == "grid_power" {
		for _, key := range []string{target.PsKey, target.PsID} {
			if key == "" {
				continue
			}
			id := cmdHassio.JoinStringsForId("GoSungrow", "virtual."+key+".grid_power")
			if match := dashboardVerifiedTotalMatch(target, metric, id, "", "virtual", "Verified net grid power", states, now); match.Entity != "" {
				return match
			}
		}
	}
	contract, ok := dashboardSemanticContractFor(metric)
	if !ok {
		return dashboardSemanticMatch{}
	}
	if len(contract.sources) > 0 {
		return dashboardCanonicalRecommendationAt(target, metric, contract, states, singleTarget, now)
	}
	return dashboardLegacySemanticRecommendation(target, metric, contract, states, singleTarget)
}

func dashboardCanonicalRecommendation(target haDashboardTarget, metric string, contract dashboardSemanticContract, states []haState, singleTarget bool) dashboardSemanticMatch {
	return dashboardCanonicalRecommendationAt(target, metric, contract, states, singleTarget, time.Now())
}

func dashboardCanonicalRecommendationAt(target haDashboardTarget, metric string, contract dashboardSemanticContract, states []haState, singleTarget bool, now time.Time) dashboardSemanticMatch {
	values := make([]dashboardMetricCandidate, 0)
	registryAvailable := dashboardRegistryMetadataAvailable(states)
	for _, state := range states {
		candidate, ok := dashboardCanonicalSourceCandidate(target, metric, contract, state, singleTarget, registryAvailable, now)
		if !ok {
			continue
		}
		values = append(values, candidate)
	}
	dashboardSortSemanticCandidates(values)
	if len(values) == 0 {
		reason := "No eligible canonical daily source"
		if !registryAvailable {
			reason = "Canonical registry verification unavailable"
		}
		return dashboardSemanticMatch{Reason: reason, Candidates: values}
	}
	confident := true
	for _, next := range values[1:] {
		if dashboardPlantCopies(values[0], next) || dashboardEquivalentDuplicate(values[0], next) {
			continue
		}
		confident = values[0].Score-next.Score >= 20
		break
	}
	if metric == "p13112" && values[0].Scope == "inverter" && dashboardTargetInverterCount(target) != 1 {
		confident = false
	}
	if !registryAvailable {
		confident = false
	}
	reason := values[0].Reason
	if !confident {
		reason = "Ambiguous canonical daily candidates"
		if !registryAvailable {
			reason = "Canonical registry verification unavailable"
		}
	}
	return dashboardSemanticMatch{Entity: values[0].Entity, Score: values[0].Score, Confident: confident, Candidates: values, Reason: reason}
}

// keepingPlantCopy recommends the pinned entity when it is a usable copy of the
// recommended plant measurement, so equal sources cause no review.
func (match dashboardSemanticMatch) keepingPlantCopy(pinned string) dashboardSemanticMatch {
	for _, candidate := range match.Candidates {
		if strings.EqualFold(candidate.Entity, pinned) && dashboardPlantCopies(match.Candidates[0], candidate) {
			match.Entity, match.Score, match.Reason = candidate.Entity, candidate.Score, candidate.Reason
			break
		}
	}
	return match
}

func dashboardIsCanonicalDailyMetric(metric string) bool {
	contract, ok := dashboardSemanticContractFor(metric)
	return ok && contract.daily && len(contract.sources) > 0
}

// Canonical matching and new override validation share this eligibility gate.
// Entity and friendly names are presentation; only the selected stable identity
// establishes meaning when the registry is available.
func dashboardCanonicalSourceCandidate(target haDashboardTarget, metric string, contract dashboardSemanticContract, state haState, singleTarget, registryAvailable bool, now time.Time) (dashboardMetricCandidate, bool) {
	if dashboardMetricStateRejectionReason(state, dashboardMetricProfileFor(metric)) != "" || !dashboardSourceStateRecent(state, metric, now) {
		return dashboardMetricCandidate{}, false
	}
	return dashboardCanonicalMeaningCandidate(target, metric, contract, state, registryAvailable, now)
}

func dashboardCanonicalMeaningCandidate(target haDashboardTarget, metric string, contract dashboardSemanticContract, state haState, registryAvailable bool, now time.Time) (dashboardMetricCandidate, bool) {
	identity := state.EntityID
	if registryAvailable {
		identity = state.RegistryUniqueID
	}
	identity = strings.ToLower(strings.TrimSpace(identity))
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(state.EntityID)), "sensor.") || !strings.Contains(identity, "gosungrow") {
		return dashboardMetricCandidate{}, false
	}
	// A canonical counter's declared plant/device scope must be verified. The
	// weak single-target legacy name fallback cannot establish that scope.
	if !dashboardCanonicalTargetAffinity(identity, target, false) {
		return dashboardMetricCandidate{}, false
	}
	source, ok := dashboardSemanticSource(identity, contract.sources)
	if !ok || dashboardMetricUnitRejectionReason(state, dashboardMetricProfileFor(metric)) != "" {
		return dashboardMetricCandidate{}, false
	}
	// The approved terminal point establishes meaning; opaque plant/device
	// identifiers and presentation names do not establish direction or period.
	role := dashboardCanonicalDeviceRole(target, identity)
	if source.Scope == "inverter" && role != "inverter" {
		if (role != "unknown" && role != "plant") || !dashboardCandidateHasInverterContext("sensor."+strings.TrimPrefix(dashboardSemanticNormalize(identity), "sensor_")) {
			return dashboardMetricCandidate{}, false
		}
		role = "inverter"
	}
	if source.Provenance != "native" && !dashboardCandidateIsDailyIdentity(dashboardSemanticNormalize(identity), state, now) {
		return dashboardMetricCandidate{}, false
	}
	scope := source.Scope
	if metric == "p13112" && role == "inverter" {
		scope = "inverter"
	}
	score := source.Score
	if scope == "plant" {
		score += 80
	} else if role == "inverter" {
		score += 30
	}
	compatibility, reason := "compatible", "Canonical Sungrow point with compatible daily semantics"
	if !registryAvailable {
		compatibility, reason = "unverified", "Canonical-looking entity; registry metadata unavailable, review before selecting"
	}
	plantPoint := ""
	if registryAvailable && source.Provenance == "native" && dashboardPlantOwnsPoint(target, identity, source.Identifier) {
		plantPoint = source.Identifier
	}
	return dashboardMetricCandidate{
		Entity: strings.TrimSpace(state.EntityID), Metric: metric, Score: score, State: state.State,
		Unit: dashboardStateUnit(state), Source: "canonical", Reason: reason,
		PointID: source.CanonicalPoint, Provenance: source.Provenance, Period: source.Period,
		Scope: scope, Role: role, Compatibility: compatibility,
		PlantPoint: plantPoint,
		PlantPath:  plantPoint != "" && strings.EqualFold(identity, cmdHassio.JoinStringsForId("GoSungrow", "virtual."+strings.TrimSpace(target.PsID)+"."+plantPoint)),
	}, true
}

// dashboardPlantOwnsPoint reports whether a registry identity names the plant
// itself, not one of its devices, as the owner of a terminal point.
func dashboardPlantOwnsPoint(target haDashboardTarget, identity, point string) bool {
	owner := strings.TrimSuffix(identity, "-"+point)
	if owner == identity {
		return false
	}
	keys := []string{target.PsID}
	for _, device := range target.PlantDevices {
		if device.DeviceType == 11 {
			keys = append(keys, device.PsKey)
		}
	}
	for _, key := range keys {
		if key = strings.ToLower(cmdHassio.JoinStringsForId(key)); key != "" && strings.HasSuffix(owner, "-"+key) {
			return true
		}
	}
	return false
}

// dashboardPlantCopies reports whether two candidates publish the same plant
// measurement from different endpoints. Their refresh times may differ.
func dashboardPlantCopies(a, b dashboardMetricCandidate) bool {
	return a.PlantPoint != "" && a.PlantPoint == b.PlantPoint
}

// Registry IDs use MQTT wire separators, while entity IDs use underscores.
// Compare the opaque identifier itself before any semantic normalization.
func dashboardCanonicalIdentityContains(identity, identifier string) bool {
	identifier = strings.ToLower(strings.TrimSpace(identifier))
	if identifier == "" {
		return false
	}
	for start := 0; start < len(identity); {
		index := strings.Index(identity[start:], identifier)
		if index < 0 {
			return false
		}
		index += start
		end := index + len(identifier)
		if (index == 0 || strings.ContainsRune("_.-", rune(identity[index-1]))) && (end == len(identity) || strings.ContainsRune("_.-", rune(identity[end]))) {
			return true
		}
		start = index + 1
	}
	return false
}

func dashboardCanonicalTargetAffinity(identity string, target haDashboardTarget, singleTarget bool) bool {
	return dashboardCanonicalIdentityContains(identity, target.PsKey) || dashboardCanonicalIdentityContains(identity, target.PsID) || singleTarget
}

func dashboardCanonicalDeviceRole(target haDashboardTarget, identity string) string {
	role, longest := "unknown", 0
	for _, device := range target.PlantDevices {
		key := strings.TrimSpace(device.PsKey)
		if len(key) > longest && dashboardCanonicalIdentityContains(identity, key) {
			role, longest = dashboardDeviceRole(device.DeviceType), len(key)
		}
	}
	if longest == 0 && dashboardCanonicalIdentityContains(identity, target.PsID) {
		role = "plant"
	}
	return role
}

func dashboardLegacySemanticRecommendation(target haDashboardTarget, metric string, contract dashboardSemanticContract, states []haState, singleTarget bool) dashboardSemanticMatch {
	profile := dashboardSemanticProfile(metric, contract)
	values := make([]dashboardMetricCandidate, 0)
	for _, state := range states {
		if reservedPlantDetail(state) {
			continue
		}
		if metric == "pv_power" && strings.EqualFold(state.EntityID, "sensor.gosungrow_virtual_"+target.PsID+"_pv_power") {
			// A missing/mismatched canonical registry identity must not regain
			// confident plant-total status through legacy name scoring.
			continue
		}
		entity, score, reason, compatible := dashboardScoreMetricCandidate(target, metric, profile, state, singleTarget)
		if !compatible || entity == "" || !dashboardSemanticCandidateAllowed(target, contract, state) {
			continue
		}
		score += 300
		values = append(values, dashboardMetricCandidate{Entity: entity, Metric: metric, Score: score, State: state.State, Unit: dashboardStateUnit(state), Source: dashboardMetricSourceCategory(target, metric, entity), Reason: reason})
	}
	dashboardSortSemanticCandidates(values)
	if len(values) == 0 {
		return dashboardSemanticMatch{}
	}
	confident := len(values) == 1 || values[0].Score-values[1].Score >= 20 || dashboardEquivalentDuplicate(values[0], values[1])
	if strings.EqualFold(metric, "pv_power") && dashboardDistinctProducerCandidates(target, values) > 1 {
		confident = false
	}
	return dashboardSemanticMatch{Entity: values[0].Entity, Score: values[0].Score, Confident: confident, Candidates: values, Reason: "Semantic match: compatible device role, direction and measurement period"}
}

func dashboardSortSemanticCandidates(values []dashboardMetricCandidate) {
	sort.SliceStable(values, func(i, j int) bool {
		if values[i].Score != values[j].Score {
			return values[i].Score > values[j].Score
		}
		if values[i].PlantPath != values[j].PlantPath {
			return values[i].PlantPath
		}
		return values[i].Entity < values[j].Entity
	})
}

func dashboardSemanticCandidateAllowed(target haDashboardTarget, contract dashboardSemanticContract, state haState) bool {
	identity := dashboardSemanticStateIdentity(state)
	role := dashboardCandidateDeviceRoleState(target, state)
	if len(contract.allowedRoles) > 0 && !contract.allowedRoles[role] {
		return false
	}
	if dashboardSemanticHasForbidden(identity, contract.forbidden) {
		return false
	}
	meaning := false
	if contract.metric == "pv_power" && dashboardSemanticTerminalIdentifier(identity, "p24") && (role == "inverter" || dashboardCandidateHasInverterContext(strings.ToLower(state.EntityID))) {
		meaning = true
	}
	for _, required := range contract.requiredMeaning {
		if dashboardSemanticContains(identity, required) {
			meaning = true
			break
		}
	}
	if !meaning {
		return false
	}
	return !contract.daily || dashboardCandidateIsDaily(state)
}

func dashboardCandidateDeviceRoleState(target haDashboardTarget, state haState) string {
	for _, identity := range []string{state.RegistryUniqueID, state.EntityID} {
		if role := dashboardCandidateDeviceRole(target, strings.ToLower(strings.TrimSpace(identity))); role != "unknown" {
			return role
		}
	}
	return "unknown"
}

func dashboardCandidateDeviceRole(target haDashboardTarget, entity string) string {
	role, length := "unknown", 0
	for _, device := range target.PlantDevices {
		key := strings.ToLower(strings.TrimSpace(device.PsKey))
		if len(key) > length && dashboardEntityContainsIdentifier(entity, key) {
			role, length = dashboardDeviceRole(device.DeviceType), len(key)
		}
	}
	if length > 0 {
		return role
	}
	if dashboardEntityContainsIdentifier(entity, strings.ToLower(strings.TrimSpace(target.PsID))) {
		return "plant"
	}
	return "unknown"
}

func dashboardDeviceRole(deviceType int64) string {
	switch deviceType {
	case 1, 55:
		return "inverter"
	case 7:
		return "meter"
	case 14:
		return "ess"
	case 11:
		return "plant"
	case 22:
		return "communication"
	default:
		return "unknown"
	}
}

func dashboardCandidateIsDaily(state haState) bool {
	return dashboardCandidateIsDailyIdentity(dashboardSemanticStateIdentity(state), state, time.Now())
}

func dashboardCandidateIsDailyIdentity(identity string, state haState, now time.Time) bool {
	for _, marker := range []string{"_today", "today_", "_daily", "daily_", "_p13112", "_p13116", "_p13147", "_p13173", "_p13199"} {
		if strings.Contains(identity, marker) {
			return true
		}
	}
	reset := strings.TrimSpace(stringValue(state.Attributes["last_reset"]))
	when, err := time.Parse(time.RFC3339, reset)
	if reset == "" || err != nil {
		return false
	}
	age := now.Sub(when)
	return age >= -6*time.Hour && age <= 48*time.Hour
}

func dashboardSemanticStateIdentity(state haState) string {
	return dashboardSemanticNormalize(strings.TrimSpace(state.RegistryUniqueID) + " " + strings.TrimSpace(state.EntityID))
}

func dashboardSemanticNormalize(value string) string {
	var b strings.Builder
	lastSeparator := false
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSeparator = false
		} else if !lastSeparator {
			b.WriteByte('_')
			lastSeparator = true
		}
	}
	return strings.Trim(b.String(), "_")
}

func dashboardSemanticSource(identity string, sources []dashboardSemanticSourceSpec) (dashboardSemanticSourceSpec, bool) {
	for _, source := range sources {
		if dashboardSemanticTerminalIdentifier(identity, source.Identifier) {
			return source, true
		}
	}
	return dashboardSemanticSourceSpec{}, false
}

func dashboardSemanticTerminalIdentifier(identity, identifier string) bool {
	identity = dashboardSemanticNormalize(identity)
	identifier = dashboardSemanticNormalize(identifier)
	return identifier != "" && (strings.HasSuffix(identity, "_"+identifier) || strings.HasSuffix(identity, "_"+identifier+"_2") || identity == identifier)
}

func dashboardSemanticHasForbidden(identity string, forbidden []string) bool {
	for _, value := range forbidden {
		if dashboardSemanticContains(identity, value) {
			return true
		}
	}
	return false
}

func dashboardSemanticContains(entity, phrase string) bool {
	entity = "_" + dashboardSemanticNormalize(entity) + "_"
	phrase = dashboardSemanticNormalize(phrase)
	return phrase != "" && strings.Contains(entity, "_"+phrase+"_")
}

func dashboardSemanticStateMatchesTarget(target haDashboardTarget, state haState, singleTarget bool) bool {
	for _, identity := range []string{strings.ToLower(state.RegistryUniqueID), strings.ToLower(state.EntityID)} {
		if _, ok := dashboardEntityPlantAffinity(identity, target, singleTarget); ok {
			return true
		}
	}
	return false
}

func dashboardRegistryMetadataAvailable(states []haState) bool {
	for _, state := range states {
		if state.RegistryObserved || strings.TrimSpace(state.RegistryUniqueID) != "" {
			return true
		}
	}
	return false
}

func dashboardTargetInverterCount(target haDashboardTarget) int {
	count := 0
	for _, device := range target.PlantDevices {
		if dashboardPlantDeviceLooksInverterLike(device) {
			count++
		}
	}
	return count
}

func dashboardEquivalentDuplicate(a, b dashboardMetricCandidate) bool {
	normalize := func(value string) string { return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(value)), "_2") }
	return normalize(a.Entity) == normalize(b.Entity) && a.State == b.State && a.Unit == b.Unit
}

func dashboardIsUnsupportedCalculatedDirectSolar(state haState) bool {
	identities := []string{state.EntityID}
	if strings.TrimSpace(state.RegistryUniqueID) != "" {
		identities = []string{state.RegistryUniqueID}
	}
	for _, identity := range identities {
		if dashboardSemanticTerminalIdentifier(identity, "pv_consumption_energy") || dashboardSemanticTerminalIdentifier(identity, "pv_to_load_energy") {
			return true
		}
	}
	return false
}

func dashboardManualCandidateCompatible(target haDashboardTarget, metric string, state haState, singleTarget bool) bool {
	if !dashboardSOCValid(metric, state) {
		return false
	}
	if reservedPlantDetail(state) {
		return state.RegistryUniqueID != "" && strings.EqualFold(state.RegistryUniqueID, plantDetailIdentity(target, metric)) && dashboardMetricStateRejectionReason(state, dashboardMetricProfileFor(metric)) == ""
	}
	if metric == "p13116" && dashboardIsUnsupportedCalculatedDirectSolar(state) {
		return false
	}
	if dashboardIsCanonicalDailyMetric(metric) {
		identity := strings.ToLower(strings.TrimSpace(state.RegistryUniqueID))
		allowLegacyAffinity := false
		if identity == "" {
			identity = strings.ToLower(strings.TrimSpace(state.EntityID))
			allowLegacyAffinity = singleTarget
		}
		return strings.HasPrefix(strings.ToLower(strings.TrimSpace(state.EntityID)), "sensor.") && strings.Contains(identity, "gosungrow") && dashboardCanonicalTargetAffinity(identity, target, allowLegacyAffinity) && dashboardMetricStateRejectionReason(state, dashboardMetricProfileFor(metric)) == ""
	}
	identity := strings.ToLower(strings.TrimSpace(state.RegistryUniqueID + " " + state.EntityID))
	if !strings.Contains(identity, "gosungrow") || !dashboardSemanticStateMatchesTarget(target, state, singleTarget) {
		return false
	}
	return dashboardMetricStateRejectionReason(state, dashboardMetricProfileFor(metric)) == ""
}

func dashboardCanonicalCandidateCompatible(target haDashboardTarget, metric string, state haState, singleTarget, registryAvailable bool) bool {
	contract, ok := dashboardSemanticContractFor(metric)
	if !ok || len(contract.sources) == 0 {
		return false
	}
	_, ok = dashboardCanonicalSourceCandidate(target, metric, contract, state, singleTarget, registryAvailable, time.Now())
	return ok
}
