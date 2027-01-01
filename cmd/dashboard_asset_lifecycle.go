package cmd

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/roth-andreas/gosungrow-home-assistant/iSolarCloud"
)

const (
	dashboardAssetModeEnhanced        = "enhanced"
	dashboardAssetModeFallback        = "native-fallback"
	dashboardHTTPRouteSupervisorInfo  = "supervisor-core-info"
	dashboardHTTPRouteWebsocketOrigin = "websocket-origin"
	dashboardSupervisorCoreInfoURL    = "http://supervisor/core/info"
)

var managedDashboardBundlePattern = regexp.MustCompile(`^gosungrow-dashboard-cards\.([0-9a-f]{12})\.js$`)

type dashboardAssetClients struct {
	standard dashboardHTTPDoer
	internal dashboardHTTPDoer // Only for the static request discovered through Supervisor.
}

var dashboardAssetHTTPClients = dashboardAssetClients{
	standard: newDashboardAssetHTTPClient(http.DefaultTransport),
	internal: newDashboardAssetHTTPClient(newDashboardInternalTransport()),
}

func newDashboardAssetHTTPClient(transport http.RoundTripper) *http.Client {
	return &http.Client{
		Transport: transport,
		Timeout:   15 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// newDashboardInternalTransport accepts any certificate. Home Assistant presents
// one for the user's domain, never for the internal hostname. The fetched asset
// is only compared with its expected hash and carries no credential (REQ-DASH-035).
func newDashboardInternalTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	return transport
}

type dashboardAssetVerification struct {
	StatusCode         int
	MIMEType           string
	Route              string
	MetadataStatus     int
	MetadataOutcome    string
	DiscoveredPort     int
	DiscoveredTLS      bool
	StaticRouteOutcome string
	OperatorAction     string
}

const dashboardCoreRestartAction = "restart Home Assistant Core once; restarting the GoSungrow app is insufficient; GoSungrow reconciliation will retry automatically"

type dashboardStaticRouteUnavailableError struct{}

func (e *dashboardStaticRouteUnavailableError) Error() string {
	return "home assistant static route unavailable: staged dashboard asset returned HTTP 404; " + dashboardCoreRestartAction
}

func (e *dashboardStaticRouteUnavailableError) FailureClass() iSolarCloud.FailureClass {
	return iSolarCloud.FailureClassOperatorActionRequired
}

type dashboardResourceChange struct {
	Action    string
	Canonical haResourceMetadata
	Before    []haResourceMetadata
}

func dashboardHTTPResourceURL(websocketURL, resourceURL string) (string, string, error) {
	parsed, err := url.Parse(strings.TrimSpace(websocketURL))
	if err != nil {
		return "", "", err
	}
	path := strings.TrimSuffix(parsed.Path, "/")
	if strings.EqualFold(parsed.Hostname(), "supervisor") && strings.HasSuffix(path, "/core/websocket") {
		return "", dashboardHTTPRouteSupervisorInfo, fmt.Errorf("Supervisor websocket endpoint requires Core endpoint discovery")
	}
	switch parsed.Scheme {
	case "ws":
		parsed.Scheme = "http"
	case "wss":
		parsed.Scheme = "https"
	default:
		return "", "", fmt.Errorf("unsupported Home Assistant websocket scheme %q", parsed.Scheme)
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""
	if strings.HasSuffix(path, "/api/websocket") {
		path = strings.TrimSuffix(path, "/api/websocket")
	} else if strings.HasSuffix(path, "/websocket") {
		path = strings.TrimSuffix(path, "/websocket")
	}
	parsed.Path = strings.TrimSuffix(path, "/") + "/" + strings.TrimPrefix(resourceURL, "/")
	return parsed.String(), dashboardHTTPRouteWebsocketOrigin, nil
}

func verifyDashboardCardAsset(ctx context.Context, websocketURL, supervisorToken, resourceURL, expectedHash string) (dashboardAssetVerification, error) {
	return verifyDashboardCardAssetWithClients(ctx, dashboardAssetHTTPClients, websocketURL, supervisorToken, resourceURL, expectedHash)
}

type dashboardHTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type dashboardRequestError struct {
	operation string
	err       error
}

func (e *dashboardRequestError) Error() string {
	switch {
	case errors.Is(e.err, context.DeadlineExceeded):
		return e.operation + ": request timed out"
	case errors.Is(e.err, context.Canceled):
		return e.operation + ": request canceled"
	case errors.Is(e.err, syscall.ECONNREFUSED):
		return e.operation + ": connection refused"
	case errors.Is(e.err, syscall.ECONNRESET):
		return e.operation + ": connection reset"
	}
	if isCertificateError(e.err) {
		return e.operation + ": certificate verification failed"
	}
	var dnsErr *net.DNSError
	if errors.As(e.err, &dnsErr) {
		return e.operation + ": DNS lookup failed"
	}
	var netErr net.Error
	if errors.As(e.err, &netErr) && netErr.Timeout() {
		return e.operation + ": request timed out"
	}
	return e.operation + ": request failed"
}

func (e *dashboardRequestError) Unwrap() error {
	return e.err
}

func isCertificateError(err error) bool {
	var authority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	return errors.As(err, &authority) || errors.As(err, &hostname) || errors.As(err, &invalid)
}

func verifyDashboardCardAssetWithClients(ctx context.Context, clients dashboardAssetClients, websocketURL, supervisorToken, resourceURL, expectedHash string) (dashboardAssetVerification, error) {
	httpURL, verification, err := resolveDashboardHTTPResourceURL(ctx, clients.standard, websocketURL, supervisorToken, resourceURL)
	if err != nil {
		return verification, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, httpURL, nil)
	if err != nil {
		return verification, err
	}
	client := clients.standard
	if verification.Route == dashboardHTTPRouteSupervisorInfo {
		client = clients.internal
	}
	response, err := client.Do(req)
	if err != nil {
		return verification, &dashboardRequestError{operation: "fetch staged dashboard asset", err: err}
	}
	defer response.Body.Close()

	verification.StatusCode = response.StatusCode
	mediaType, _, parseErr := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if parseErr == nil {
		verification.MIMEType = strings.ToLower(mediaType)
	}
	if response.StatusCode != http.StatusOK {
		if response.StatusCode == http.StatusNotFound {
			verification.StaticRouteOutcome = "home-assistant-static-route-unavailable"
			verification.OperatorAction = dashboardCoreRestartAction
			return verification, &dashboardStaticRouteUnavailableError{}
		}
		verification.StaticRouteOutcome = "http-error"
		return verification, fmt.Errorf("staged dashboard asset returned HTTP %d", response.StatusCode)
	}
	verification.StaticRouteOutcome = "available"
	if !dashboardJavaScriptMIMEType(verification.MIMEType) {
		return verification, fmt.Errorf("staged dashboard asset returned non-JavaScript MIME type %q", verification.MIMEType)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 16<<20))
	if err != nil {
		return verification, fmt.Errorf("read staged dashboard asset: %w", err)
	}
	sum := sha256.Sum256(body)
	if got := hex.EncodeToString(sum[:]); !strings.EqualFold(got, expectedHash) {
		return verification, fmt.Errorf("staged dashboard asset hash mismatch: got %s", got)
	}
	return verification, nil
}

func resolveDashboardHTTPResourceURL(ctx context.Context, client dashboardHTTPDoer, websocketURL, supervisorToken, resourceURL string) (string, dashboardAssetVerification, error) {
	parsed, err := url.Parse(strings.TrimSpace(websocketURL))
	if err != nil {
		return "", dashboardAssetVerification{}, err
	}
	path := strings.TrimSuffix(parsed.Path, "/")
	if !strings.EqualFold(parsed.Hostname(), "supervisor") || !strings.HasSuffix(path, "/core/websocket") {
		httpURL, route, err := dashboardHTTPResourceURL(websocketURL, resourceURL)
		return httpURL, dashboardAssetVerification{Route: route}, err
	}

	verification := dashboardAssetVerification{
		Route:           dashboardHTTPRouteSupervisorInfo,
		MetadataOutcome: "request-failed",
	}
	discoveryCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(discoveryCtx, http.MethodGet, dashboardSupervisorCoreInfoURL, nil)
	if err != nil {
		return "", verification, fmt.Errorf("discover Home Assistant Core endpoint: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+supervisorToken)
	response, err := client.Do(req)
	if err != nil {
		return "", verification, &dashboardRequestError{operation: "discover Home Assistant Core endpoint", err: err}
	}
	defer response.Body.Close()
	verification.MetadataStatus = response.StatusCode
	if response.StatusCode != http.StatusOK {
		verification.MetadataOutcome = "http-error"
		return "", verification, fmt.Errorf("discover Home Assistant Core endpoint: Supervisor returned HTTP %d", response.StatusCode)
	}

	var envelope struct {
		Result string `json:"result"`
		Data   struct {
			Port json.RawMessage `json:"port"`
			SSL  json.RawMessage `json:"ssl"`
		} `json:"data"`
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 1<<20))
	if err := decoder.Decode(&envelope); err != nil {
		verification.MetadataOutcome = "invalid-json"
		return "", verification, fmt.Errorf("discover Home Assistant Core endpoint: decode Supervisor response: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		verification.MetadataOutcome = "invalid-json"
		return "", verification, fmt.Errorf("discover Home Assistant Core endpoint: Supervisor response contains trailing JSON")
	}
	if envelope.Result != "ok" {
		verification.MetadataOutcome = "unsuccessful"
		return "", verification, fmt.Errorf("discover Home Assistant Core endpoint: Supervisor result was not ok")
	}
	var port int
	if len(envelope.Data.Port) == 0 || json.Unmarshal(envelope.Data.Port, &port) != nil || port < 1 || port > 65535 {
		verification.MetadataOutcome = "invalid-port"
		return "", verification, fmt.Errorf("discover Home Assistant Core endpoint: Supervisor port is missing or invalid")
	}
	var ssl bool
	if len(envelope.Data.SSL) == 0 || json.Unmarshal(envelope.Data.SSL, &ssl) != nil {
		verification.MetadataOutcome = "invalid-ssl"
		return "", verification, fmt.Errorf("discover Home Assistant Core endpoint: Supervisor ssl is missing or invalid")
	}

	verification.MetadataOutcome = "ok"
	verification.DiscoveredPort = port
	verification.DiscoveredTLS = ssl
	scheme := "http"
	if ssl {
		scheme = "https"
	}
	resource := &url.URL{
		Scheme: scheme,
		Host:   "homeassistant:" + strconv.Itoa(port),
		Path:   "/" + strings.TrimPrefix(resourceURL, "/"),
	}
	return resource.String(), verification, nil
}

func dashboardJavaScriptMIMEType(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "text/javascript", "application/javascript", "text/ecmascript", "application/ecmascript", "application/x-javascript":
		return true
	default:
		return false
	}
}

func resourceType(resource haResourceMetadata) string {
	if value := strings.TrimSpace(resource.ResourceType); value != "" {
		return value
	}
	return strings.TrimSpace(resource.ResType)
}

func (c *haWSClient) ActivateManagedResource(ctx context.Context, resourceURL string) (*dashboardResourceChange, error) {
	resources, err := c.ListResources(ctx)
	if err != nil {
		return nil, err
	}
	change := &dashboardResourceChange{Before: managedDashboardResources(resources)}
	if len(change.Before) == 0 {
		if err := c.CreateResource(ctx, resourceURL, dashboardCardResourceType); err != nil {
			return nil, err
		}
		change.Action = "created"
	} else {
		primary := change.Before[0]
		if primary.URL == resourceURL && resourceType(primary) == dashboardCardResourceType {
			change.Action = "unchanged"
		} else {
			if err := c.UpdateResource(ctx, primary.ID, resourceURL, dashboardCardResourceType); err != nil {
				return nil, err
			}
			change.Action = "updated"
		}
	}

	resources, err = c.ListResources(ctx)
	if err != nil {
		return change, err
	}
	for _, resource := range resources {
		if resource.URL == resourceURL && resourceType(resource) == dashboardCardResourceType {
			change.Canonical = resource
			return change, nil
		}
	}
	return change, fmt.Errorf("managed dashboard resource did not re-read as %q type %q", resourceURL, dashboardCardResourceType)
}

func managedDashboardResources(resources []haResourceMetadata) []haResourceMetadata {
	managed := make([]haResourceMetadata, 0)
	for _, resource := range resources {
		if matchesManagedDashboardCardResource(resource.URL) {
			managed = append(managed, resource)
		}
	}
	return managed
}

func resourceIDKey(value any) string {
	return fmt.Sprint(value)
}

func (c *haWSClient) RemoveDuplicateManagedResources(ctx context.Context, canonicalID any) error {
	resources, err := c.ListResources(ctx)
	if err != nil {
		return err
	}
	canonicalKey := resourceIDKey(canonicalID)
	for _, resource := range managedDashboardResources(resources) {
		if resourceIDKey(resource.ID) == canonicalKey {
			continue
		}
		if err := c.DeleteResource(ctx, resource.ID); err != nil {
			return err
		}
	}
	resources, err = c.ListResources(ctx)
	if err != nil {
		return err
	}
	if got := len(managedDashboardResources(resources)); got != 1 {
		return fmt.Errorf("expected one managed dashboard resource after cleanup, got %d", got)
	}
	return nil
}

func (c *haWSClient) RestoreManagedResources(ctx context.Context, before []haResourceMetadata) error {
	current, err := c.ListResources(ctx)
	if err != nil {
		return err
	}
	currentManaged := managedDashboardResources(current)
	beforeByID := make(map[string]haResourceMetadata, len(before))
	currentByID := make(map[string]haResourceMetadata, len(currentManaged))
	for _, resource := range before {
		beforeByID[resourceIDKey(resource.ID)] = resource
	}
	for _, resource := range currentManaged {
		currentByID[resourceIDKey(resource.ID)] = resource
	}
	for key, resource := range currentByID {
		if _, ok := beforeByID[key]; ok {
			continue
		}
		if err := c.DeleteResource(ctx, resource.ID); err != nil {
			return err
		}
	}
	for key, resource := range beforeByID {
		if currentResource, ok := currentByID[key]; ok {
			if currentResource.URL != resource.URL || resourceType(currentResource) != resourceType(resource) {
				if err := c.UpdateResource(ctx, resource.ID, resource.URL, resourceType(resource)); err != nil {
					return err
				}
			}
			continue
		}
		if err := c.CreateResource(ctx, resource.URL, resourceType(resource)); err != nil {
			return err
		}
	}
	return nil
}

func (c *haWSClient) DeleteResource(_ context.Context, resourceID any) error {
	return c.call(map[string]any{"type": "lovelace/resources/delete", "resource_id": resourceID}, nil)
}

func cleanupDashboardAssetFiles(assetRoots []string, keepHashes ...string) error {
	keep := make(map[string]struct{}, len(keepHashes))
	for _, hash := range keepHashes {
		if len(hash) >= 12 {
			keep[strings.ToLower(hash[:12])] = struct{}{}
		}
	}
	var failures []string
	for _, root := range assetRoots {
		dir := filepath.Join(root, "www", dashboardCardResourceDir)
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			failures = append(failures, err.Error())
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			match := managedDashboardBundlePattern.FindStringSubmatch(entry.Name())
			legacy := entry.Name() == dashboardCardSourceFile
			if match == nil && !legacy {
				continue
			}
			if match != nil {
				if _, retained := keep[match[1]]; retained {
					continue
				}
			}
			if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !os.IsNotExist(err) {
				failures = append(failures, err.Error())
			}
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("dashboard asset cleanup failed: %s", strings.Join(failures, "; "))
	}
	return nil
}

func removeDashboardAssetVersion(assetRoots []string, hash string) error {
	if len(hash) < 12 {
		return nil
	}
	name := dashboardCardFilePrefix + strings.ToLower(hash[:12]) + ".js"
	var failures []string
	for _, root := range assetRoots {
		path := filepath.Join(root, "www", dashboardCardResourceDir, name)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			failures = append(failures, err.Error())
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("remove failed dashboard asset version: %s", strings.Join(failures, "; "))
	}
	return nil
}

func nativeDashboardFallback(config map[string]any, locale dashboardLocaleBundle) (map[string]any, error) {
	copied, err := deepCopyJSONValue(config)
	if err != nil {
		return nil, err
	}
	converted, err := convertDashboardCardsToNative(copied, locale)
	if err != nil {
		return nil, err
	}
	ret, ok := converted.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("native dashboard fallback has unexpected type %T", converted)
	}
	// Only the page cards link to the Data Sources subview.
	views, _ := ret["views"].([]any)
	for _, raw := range views {
		if view, ok := raw.(map[string]any); ok {
			delete(view, "subview")
		}
	}
	return ret, nil
}

func convertDashboardCardsToNative(value any, locale dashboardLocaleBundle) (any, error) {
	switch typed := value.(type) {
	case []any:
		ret := make([]any, 0, len(typed))
		for _, entry := range typed {
			converted, err := convertDashboardCardsToNative(entry, locale)
			if err != nil {
				return nil, err
			}
			ret = append(ret, converted)
		}
		return ret, nil
	case map[string]any:
		if source, ok := typed["source_policy"].(map[string]any); ok {
			template, _ := source["native_template"].(map[string]any)
			if stringValue(template["type"]) == dashboardHistoryChartCardType {
				native := make(map[string]any, len(source))
				for key, entry := range source {
					native[key] = entry
				}
				native["native_template"] = nativeDashboardHistoryGraph(template)
				rendered, _, err := renderDashboardNativeProjection(native)
				return rendered, err
			}
		}
		cardType := stringValue(typed["type"])
		switch cardType {
		case dashboardHistoryChartCardType:
			return nativeDashboardHistoryGraph(typed), nil
		case dashboardTodayCardType:
			return nativeDashboardEntitiesCard(typed, dashboardNativeTodayEntityOrder, localeText(locale, "heading_today", "Today"), locale)
		case dashboardEnergyFlowCardType:
			return nativeDashboardEntitiesCard(typed, dashboardNativeFlowEntityOrder, localeText(locale, "heading_live_flow", "Live Flow"), locale)
		case dashboardHistoryPageCardType:
			return nativeDashboardHistoryPage(typed, locale)
		case dashboardEnergyPageCardType:
			return nativeDashboardEntitiesCard(typed, dashboardNativeTodayEntityOrder, localeText(locale, "view_aggregates", "Energy"), locale)
		case dashboardSourceMappingCardType:
			retained := make(map[string]any)
			for _, key := range []string{"schema_version", "matcher_version", "mapping_id", "dashboard_url_path", "defaults", "pinned_defaults", "overrides"} {
				retained[key] = typed[key]
			}
			metrics := []any{}
			if sourceMetrics, ok := typed["metrics"].([]any); ok {
				for _, raw := range sourceMetrics {
					metric, ok := raw.(map[string]any)
					if !ok {
						continue
					}
					policy := make(map[string]any)
					for _, key := range []string{"key", "entity_id", "selection_origin", "source_kind", "verification", "display_decision", "reason"} {
						if key == "source_kind" && metric[key] == nil {
							continue
						}
						policy[key] = metric[key]
					}
					metrics = append(metrics, policy)
				}
			}
			retained["metrics"] = metrics
			return map[string]any{
				"type":                     "markdown",
				"content":                  localeText(locale, "native_fallback_source_notice", "Enhanced dashboard cards are temporarily unavailable. Live data remains available, but source editing may be unavailable until automatic recovery completes."),
				"gosungrow_source_mapping": retained,
			}, nil
		default:
			ret := make(map[string]any, len(typed))
			for key, entry := range typed {
				if key == "source_policy" {
					ret[key] = entry
					continue
				}
				converted, err := convertDashboardCardsToNative(entry, locale)
				if err != nil {
					return nil, err
				}
				ret[key] = converted
			}
			return ret, nil
		}
	default:
		return value, nil
	}
}

var dashboardNativeFlowEntityOrder = []string{
	"solar_power", "load_power", "grid_power", "battery_power", "pv_to_load_power",
	"pv_to_battery_power", "pv_to_grid_power", "grid_to_load_power", "grid_to_battery_power", "battery_to_load_power", "battery_soc",
}

var dashboardNativeEntityLabels = map[string]string{
	"solar_power": "source_metric_pv_power", "load_power": "source_metric_load_power", "grid_power": "source_metric_grid_power",
	"battery_power": "source_metric_battery_power", "pv_to_load_power": "source_metric_pv_to_load_power",
	"pv_to_battery_power": "source_metric_pv_to_battery_power", "pv_to_grid_power": "source_metric_pv_to_grid_power",
	"grid_to_load_power": "source_metric_grid_to_load_power", "grid_to_battery_power": "source_metric_grid_to_battery_power", "battery_to_load_power": "source_metric_battery_to_load_power",
	"battery_soc": "source_metric_p13141", "production": "name_pv_yield", "consumption": "name_consumption",
	"pv_to_home": "today_pv_to_home", "pv_to_battery": "today_pv_to_battery", "feed_in": "name_feed_in",
	"battery_discharge": "today_from_battery", "grid_import": "name_grid_import",
}

var dashboardNativeTodayEntityOrder = []string{
	"production", "pv_to_home", "pv_to_battery", "feed_in", "consumption", "battery_discharge", "grid_import", "battery_soc",
}

var dashboardTodayEntityMetrics = map[string]string{
	"production": "p13112", "pv_to_home": "p13116", "pv_to_battery": "p13174", "feed_in": "p13173",
	"consumption": "p13199", "battery_discharge": "p13029", "grid_import": "p13147", "battery_soc": "p13141",
}

// nativeDashboardHistoryGraph keeps the options a native history graph knows.
func nativeDashboardHistoryGraph(card map[string]any) map[string]any {
	ret := map[string]any{"type": "history-graph"}
	for key, value := range card {
		if key != "type" && key != "labels" && key != "day_marker" {
			ret[key] = value
		}
	}
	entities, _ := card["entities"].([]any)
	rows := make([]any, 0, len(entities))
	for _, entry := range entities {
		row, ok := entry.(map[string]any)
		if !ok {
			rows = append(rows, entry)
			continue
		}
		native := make(map[string]any)
		for _, key := range []string{"entity", "name", "color"} {
			if value, ok := row[key]; ok {
				native[key] = value
			}
		}
		rows = append(rows, native)
	}
	ret["entities"] = rows
	return ret
}

func nativeDashboardEntitiesCard(card map[string]any, order []string, title string, locale dashboardLocaleBundle) (map[string]any, error) {
	ret := map[string]any{"type": "entities", "title": title}
	for _, key := range []string{"layout_options", "grid_options"} {
		if layout, ok := card[key]; ok {
			ret[key] = layout
		}
	}
	entities, _ := card["entities"].(map[string]any)
	rows := make([]any, 0, len(order))
	owned := make(map[string]any)
	source, hasPolicy := card["source_policy"].(map[string]any)
	metrics, _ := source["metrics"].(map[string]any)
	for _, key := range order {
		entity := strings.TrimSpace(stringValue(entities[key]))
		if entity == "" {
			continue
		}
		fallback := strings.ReplaceAll(key, "_", " ")
		metric := dashboardTodayEntityMetrics[key]
		if stringValue(card["type"]) == dashboardEnergyFlowCardType {
			metric = dashboardFlowEntityMetrics[key]
		}
		if _, ok := metrics[metric]; ok {
			owned[metric] = []any{"/entities/" + strconv.Itoa(len(rows)) + "/entity"}
		}
		rows = append(rows, map[string]any{"entity": entity, "name": localeText(locale, dashboardNativeEntityLabels[key], fallback)})
	}
	ret["entities"] = rows
	if !hasPolicy {
		return ret, nil
	}
	projectionSource := map[string]any{"mapping_id": source["mapping_id"], "metrics": metrics, "native_template": ret, "native_bindings": owned}
	rendered, _, err := renderDashboardNativeProjection(projectionSource)
	return rendered, err
}

func dashboardConfigContainsCustomGoSungrow(value any) bool {
	switch typed := value.(type) {
	case map[string]any:
		if strings.HasPrefix(stringValue(typed["type"]), "custom:gosungrow-") {
			return true
		}
		for _, entry := range typed {
			if dashboardConfigContainsCustomGoSungrow(entry) {
				return true
			}
		}
	case []any:
		for _, entry := range typed {
			if dashboardConfigContainsCustomGoSungrow(entry) {
				return true
			}
		}
	}
	return false
}
