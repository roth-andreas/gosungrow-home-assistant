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
	dashboardSupervisorCoreConfigURL  = "http://supervisor/core/api/config"
	dashboardCoreHost                 = "homeassistant"
	dashboardAssetRequestTimeout      = 15 * time.Second
)

var managedDashboardBundlePattern = regexp.MustCompile(`^gosungrow-dashboard-cards\.([0-9a-f]{12})\.js$`)

var dashboardAssetHTTPClient = &http.Client{
	Timeout: dashboardAssetRequestTimeout,
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

var dashboardCoreConfigHTTPClient = func() *http.Client {
	client := *dashboardAssetHTTPClient
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	client.Transport = transport
	return &client
}()

type dashboardAssetVerification struct {
	StatusCode         int
	MIMEType           string
	Route              string
	MetadataStatus     int
	MetadataOutcome    string
	DiscoveredPort     int
	DiscoveredTLS      bool
	StaticRouteOutcome string
	CoreConfigStatus   int
	InitialFailure     string
	FailureOutcome     string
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

func (*dashboardStaticRouteUnavailableError) OperatorAction() string {
	return dashboardCoreRestartAction
}

type dashboardAssetVerificationError struct {
	detail string
	action string
	class  iSolarCloud.FailureClass
	cause  error
}

func (e *dashboardAssetVerificationError) Error() string {
	return e.detail + ". " + e.action
}

func (e *dashboardAssetVerificationError) Unwrap() error { return e.cause }

func (e *dashboardAssetVerificationError) FailureClass() iSolarCloud.FailureClass { return e.class }

func (e *dashboardAssetVerificationError) OperatorAction() string { return e.action }

func dashboardAssetOperatorAction(err error) string {
	var actionable interface{ OperatorAction() string }
	if errors.As(err, &actionable) {
		return actionable.OperatorAction()
	}
	return ""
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
	clients := dashboardAssetHTTPClients{
		standard:   dashboardAssetHTTPClient,
		coreConfig: dashboardCoreConfigHTTPClient,
		coreTLS: func(serverName string) dashboardHTTPDoer {
			return newDashboardCoreTLSClient(http.DefaultTransport.(*http.Transport), serverName)
		},
	}
	return verifyDashboardCardAssetWithClients(ctx, clients, websocketURL, supervisorToken, resourceURL, expectedHash)
}

type dashboardHTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type dashboardAssetHTTPClients struct {
	standard   dashboardHTTPDoer
	coreConfig dashboardHTTPDoer
	coreTLS    func(serverName string) dashboardHTTPDoer
}

func newDashboardCoreTLSClient(base *http.Transport, serverName string) *http.Client {
	transport := base.Clone()
	transport.Proxy = nil
	transport.DisableKeepAlives = true
	if transport.TLSClientConfig == nil {
		transport.TLSClientConfig = &tls.Config{}
	}
	transport.TLSClientConfig.ServerName = serverName
	transport.TLSClientConfig.InsecureSkipVerify = false

	client := *dashboardAssetHTTPClient
	client.Transport = transport
	return &client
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

func verifyDashboardCardAssetWithClients(ctx context.Context, clients dashboardAssetHTTPClients, websocketURL, supervisorToken, resourceURL, expectedHash string) (dashboardAssetVerification, error) {
	httpURL, verification, err := resolveDashboardHTTPResourceURL(ctx, clients.standard, websocketURL, supervisorToken, resourceURL)
	if err != nil {
		return verification, err
	}

	var response *http.Response
	if verification.Route == dashboardHTTPRouteSupervisorInfo && verification.DiscoveredTLS {
		assetCtx, cancel := context.WithTimeout(ctx, dashboardAssetRequestTimeout)
		defer cancel()
		response, err = fetchDashboardCoreTLSAsset(assetCtx, clients, supervisorToken, httpURL, &verification)
	} else {
		response, err = fetchDashboardAsset(ctx, clients.standard, httpURL)
	}
	if err != nil {
		verification.OperatorAction = dashboardAssetOperatorAction(err)
		return verification, err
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

func fetchDashboardAsset(ctx context.Context, client dashboardHTTPDoer, httpURL string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, httpURL, nil)
	if err != nil {
		return nil, &dashboardRequestError{operation: "create staged dashboard asset request", err: err}
	}
	response, err := client.Do(req)
	if err != nil {
		return nil, &dashboardRequestError{operation: "fetch staged dashboard asset", err: err}
	}
	return response, nil
}

func fetchDashboardCoreTLSAsset(ctx context.Context, clients dashboardAssetHTTPClients, supervisorToken, httpURL string, verification *dashboardAssetVerification) (*http.Response, error) {
	response, err := fetchDashboardAsset(ctx, clients.coreTLS(dashboardCoreHost), httpURL)
	outcome := dashboardTLSFailureOutcome(err)
	if outcome == "tls-hostname-mismatch" {
		verification.InitialFailure = outcome
		names, status, lookupErr := dashboardCoreTLSNames(ctx, clients.coreConfig, supervisorToken)
		verification.CoreConfigStatus = status
		if lookupErr != nil {
			verification.FailureOutcome = "tls-config-lookup-failed"
			return nil, lookupErr
		}
		if len(names) == 0 {
			outcome = "tls-no-configured-name"
		}
		for _, name := range names {
			response, err = fetchDashboardAsset(ctx, clients.coreTLS(name), httpURL)
			outcome = dashboardTLSFailureOutcome(err)
			if outcome != "tls-hostname-mismatch" {
				break
			}
		}
	}
	if outcome == "" {
		return response, err
	}
	verification.FailureOutcome = outcome
	return nil, dashboardTLSOperatorError(outcome, err)
}

func dashboardTLSFailureOutcome(err error) string {
	var hostname x509.HostnameError
	var issuer x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var roots x509.SystemRootsError
	var constraints x509.ConstraintViolationError
	var criticalExtension x509.UnhandledCriticalExtension
	var insecureAlgorithm x509.InsecureAlgorithmError
	switch {
	case errors.As(err, &hostname):
		return "tls-hostname-mismatch"
	case errors.As(err, &issuer):
		return "tls-untrusted-issuer"
	case errors.As(err, &invalid):
		if invalid.Reason == x509.Expired {
			return "tls-invalid-certificate-dates"
		}
		return "tls-certificate-invalid"
	case errors.As(err, &roots), errors.As(err, &constraints), errors.As(err, &criticalExtension), errors.As(err, &insecureAlgorithm):
		return "tls-certificate-invalid"
	default:
		return ""
	}
}

func dashboardTLSOperatorError(outcome string, cause error) error {
	action := "check the certificate served by Home Assistant Core"
	switch outcome {
	case "tls-no-configured-name", "tls-hostname-mismatch":
		action = "in Home Assistant Settings > System > Network, check that a configured HTTPS hostname matches Core's certificate"
	case "tls-untrusted-issuer":
		action = "check Home Assistant Core's certificate chain and trust"
	case "tls-invalid-certificate-dates":
		action = "check Home Assistant Core's certificate validity period and system time"
	}
	return &dashboardAssetVerificationError{
		detail: "verify staged dashboard asset TLS: " + outcome,
		action: action,
		class:  iSolarCloud.FailureClassOperatorActionRequired,
		cause:  cause,
	}
}

func dashboardCoreTLSNames(ctx context.Context, client dashboardHTTPDoer, supervisorToken string) ([]string, int, error) {
	const operation = "read Home Assistant configuration through Supervisor"
	const action = "check Home Assistant API availability or access through Supervisor"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dashboardSupervisorCoreConfigURL, nil)
	if err != nil {
		return nil, 0, &dashboardAssetVerificationError{
			detail: operation + ": could not create request", action: action,
			class: iSolarCloud.FailureClassNonRecoverable, cause: err,
		}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+supervisorToken)
	response, err := client.Do(req)
	if err != nil {
		safe := &dashboardRequestError{operation: operation, err: err}
		return nil, 0, &dashboardAssetVerificationError{
			detail: safe.Error(), action: action, class: iSolarCloud.ClassifyFailure(err), cause: safe,
		}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		class := iSolarCloud.FailureClassNonRecoverable
		if response.StatusCode >= 500 && response.StatusCode <= 599 {
			class = iSolarCloud.FailureClassRecoverableRemote
		}
		return nil, response.StatusCode, &dashboardAssetVerificationError{
			detail: fmt.Sprintf("%s: HTTP %d", operation, response.StatusCode), action: action, class: class,
		}
	}

	const maxConfigBytes = 1 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, maxConfigBytes+1))
	if err != nil {
		safe := &dashboardRequestError{operation: operation, err: err}
		return nil, response.StatusCode, &dashboardAssetVerificationError{
			detail: safe.Error(), action: action, class: iSolarCloud.ClassifyFailure(err), cause: safe,
		}
	}
	var config map[string]json.RawMessage
	if len(body) <= maxConfigBytes {
		err = json.Unmarshal(body, &config)
	}
	if err != nil || config == nil {
		return nil, response.StatusCode, &dashboardAssetVerificationError{
			detail: operation + ": invalid configuration response", action: action,
			class: iSolarCloud.FailureClassNonRecoverable, cause: err,
		}
	}

	names := make([]string, 0, 2)
	for _, key := range []string{"internal_url", "external_url"} {
		var value string
		if json.Unmarshal(config[key], &value) != nil {
			continue
		}
		name := dashboardCoreTLSName(value)
		if name != "" && name != dashboardCoreHost && (len(names) == 0 || names[0] != name) {
			names = append(names, name)
		}
	}
	return names, response.StatusCode, nil
}

var dashboardDNSLabel = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func dashboardCoreTLSName(value string) string {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") {
		return ""
	}
	name := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	if len(name) > 253 || net.ParseIP(name) != nil {
		return ""
	}
	for _, label := range strings.Split(name, ".") {
		if !dashboardDNSLabel.MatchString(label) {
			return ""
		}
	}
	return name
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
	discoveryCtx, cancel := context.WithTimeout(ctx, dashboardAssetRequestTimeout)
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
		Host:   net.JoinHostPort(dashboardCoreHost, strconv.Itoa(port)),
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
		cardType := stringValue(typed["type"])
		switch cardType {
		case dashboardEnergyFlowCardType:
			return nativeDashboardEntitiesCard(typed, dashboardNativeFlowEntityOrder, localeText(locale, "heading_live_flow", "Live Flow"), locale)
		case "custom:gosungrow-energy-summary-card-v1":
			return nativeDashboardEntitiesCard(typed, dashboardNativeSummaryEntityOrder, localeText(locale, "heading_energy_summary", "Energy Summary"), locale)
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
					for _, key := range []string{"key", "entity_id", "selection_origin", "verification", "display_decision", "reason"} {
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
	"pv_to_battery_power", "pv_to_grid_power", "grid_to_load_power", "battery_to_load_power", "battery_soc",
}

var dashboardNativeSummaryEntityOrder = []string{
	"production", "consumption", "to_grid", "from_grid", "to_battery", "from_battery",
}

var dashboardNativeEntityLabels = map[string]string{
	"solar_power": "source_metric_pv_power", "load_power": "source_metric_load_power", "grid_power": "source_metric_grid_power",
	"battery_power": "source_metric_battery_power", "pv_to_load_power": "source_metric_pv_to_load_power",
	"pv_to_battery_power": "source_metric_pv_to_battery_power", "pv_to_grid_power": "source_metric_pv_to_grid_power",
	"grid_to_load_power": "source_metric_grid_to_load_power", "battery_to_load_power": "source_metric_battery_to_load_power",
	"battery_soc": "source_metric_p13141", "production": "name_production", "consumption": "name_consumption",
	"to_grid": "name_to_grid", "from_grid": "name_from_grid", "to_battery": "name_to_battery", "from_battery": "name_from_battery",
}

func nativeDashboardEntitiesCard(card map[string]any, order []string, title string, locale dashboardLocaleBundle) (map[string]any, error) {
	ret := map[string]any{"type": "entities", "title": title}
	if layout, ok := card["layout_options"]; ok {
		ret["layout_options"] = layout
	}
	entities, _ := card["entities"].(map[string]any)
	rows := make([]any, 0, len(order))
	owned := make(map[string]any)
	source, hasPolicy := card["source_policy"].(map[string]any)
	metrics, _ := source["metrics"].(map[string]any)
	summaryMetrics := map[string]string{"production": "p13112", "consumption": "p13199", "to_grid": "p13173", "from_grid": "p13147", "to_battery": "p13174", "from_battery": "p13029"}
	for _, key := range order {
		entity := strings.TrimSpace(stringValue(entities[key]))
		if entity == "" {
			continue
		}
		fallback := strings.ReplaceAll(key, "_", " ")
		metric := dashboardFlowEntityMetrics[key]
		if stringValue(card["type"]) != dashboardEnergyFlowCardType {
			metric = summaryMetrics[key]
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
