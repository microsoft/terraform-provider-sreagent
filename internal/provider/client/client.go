// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/auth"
	providerconfig "github.com/microsoft/terraform-provider-sreagent/internal/provider/config"
)

// ErrNotFound is returned when the SRE Agent data plane responds with a non-HTML HTTP 404.
var ErrNotFound = errors.New("SRE Agent resource not found")

// ErrAlreadyExists is returned when Create detects an existing resource via pre-flight GET.
var ErrAlreadyExists = errors.New("SRE Agent resource already exists")

// ErrRouteUnavailable is returned when the data-plane endpoint responds with an HTML
// document instead of a JSON API payload (including HTML 404 pages).
var ErrRouteUnavailable = errors.New("SRE Agent data-plane route unavailable")

// DefaultRetryBackoffs defines the default backoff intervals for transient gateway errors
// (HTTP 502, 503, 504) on idempotent HTTP methods.
var DefaultRetryBackoffs = []time.Duration{
	5 * time.Second,
	10 * time.Second,
	20 * time.Second,
}

// APIError represents a non-2xx HTTP response returned by the SRE Agent data plane or ARM.
type APIError struct {
	StatusCode           int
	Method               string
	URL                  string
	Body                 string
	RequestID            string
	CorrelationRequestID string
}

func (e *APIError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "SRE Agent API %s %s failed with status %d", e.Method, e.URL, e.StatusCode)
	if e.RequestID != "" {
		fmt.Fprintf(&b, " (x-ms-request-id: %s)", e.RequestID)
	}
	if e.CorrelationRequestID != "" && e.CorrelationRequestID != e.RequestID {
		fmt.Fprintf(&b, " (x-ms-correlation-request-id: %s)", e.CorrelationRequestID)
	}
	if e.Body != "" {
		fmt.Fprintf(&b, ": %s", e.Body)
	}
	return b.String()
}

func (e *APIError) Unwrap() error {
	if e.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	return nil
}

// IsAlreadyExists reports whether err indicates that a resource already existed before Create.
func IsAlreadyExists(err error) bool {
	return errors.Is(err, ErrAlreadyExists)
}

// RouteUnavailableError indicates that a data-plane request received an HTML response
// rather than JSON, signaling that the requested route is not served by the endpoint.
type RouteUnavailableError struct {
	StatusCode  int
	Method      string
	URL         string
	ContentType string
}

func (e *RouteUnavailableError) Error() string {
	if e.ContentType != "" {
		return fmt.Sprintf("%s: %s %s returned HTML (status %d, Content-Type: %s) instead of JSON",
			ErrRouteUnavailable.Error(), e.Method, e.URL, e.StatusCode, e.ContentType)
	}
	return fmt.Sprintf("%s: %s %s returned HTML (status %d) instead of JSON",
		ErrRouteUnavailable.Error(), e.Method, e.URL, e.StatusCode)
}

func (e *RouteUnavailableError) Unwrap() error {
	return ErrRouteUnavailable
}

// IsNotFound reports whether err represents a confirmed non-HTML HTTP 404 Not Found response.
func IsNotFound(err error) bool {
	if errors.Is(err, ErrNotFound) {
		return true
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == http.StatusNotFound
	}
	return false
}

// IsEmptyNotFound reports whether err is a non-HTML HTTP 404 Not Found response with an empty body,
// which the SRE Agent data plane returns when a feature-gated route is disabled on the target agent.
func IsEmptyNotFound(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == http.StatusNotFound && strings.TrimSpace(apiErr.Body) == ""
	}
	return false
}

// ClientConfig holds non-secret resolved provider metadata exposed by data.sreagent_client_config.
type ClientConfig struct {
	Endpoint          string
	AgentResourceID   string
	SubscriptionID    string
	ResourceGroupName string
	AgentName         string
	TenantID          string
	TokenScope        string
	Preview           bool
}

// Options configures a new SRE Agent data-plane HTTP client.
type Options struct {
	Endpoint          string
	AgentResourceID   string
	SubscriptionID    string
	ResourceGroupName string
	AgentName         string
	TenantID          string
	TokenScope        string
	ProviderVersion   string
	Timeout           time.Duration
	RetryBackoffs     []time.Duration
	Credential        auth.TokenCredential
	HTTPClient        *http.Client
	Preview           bool
}

// Client is a thin typed HTTP client for the SRE Agent data plane.
type Client struct {
	endpoint          string
	baseURL           *url.URL
	agentResourceID   string
	subscriptionID    string
	resourceGroupName string
	agentName         string
	tenantID          string
	tokenScope        string
	userAgent         string
	retryBackoffs     []time.Duration
	credential        auth.TokenCredential
	httpClient        *http.Client
	preview           bool
}

// New validates options and returns an initialized Client.
func New(opts Options) (*Client, error) {
	endpoint, err := normalizeEndpoint(opts.Endpoint)
	if err != nil {
		return nil, err
	}
	parsedBase, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("invalid endpoint %q: %w", opts.Endpoint, err)
	}
	if opts.Credential == nil {
		return nil, errors.New("credential is required")
	}
	scope := strings.TrimSpace(opts.TokenScope)
	if scope == "" {
		return nil, errors.New("token scope is required")
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = providerconfig.DefaultTimeout
	}

	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: timeout}
	}

	var retryBackoffs []time.Duration
	if opts.RetryBackoffs == nil {
		retryBackoffs = append([]time.Duration(nil), DefaultRetryBackoffs...)
	} else {
		retryBackoffs = append([]time.Duration(nil), opts.RetryBackoffs...)
	}

	return &Client{
		endpoint:          endpoint,
		baseURL:           parsedBase,
		agentResourceID:   strings.TrimSpace(opts.AgentResourceID),
		subscriptionID:    strings.TrimSpace(opts.SubscriptionID),
		resourceGroupName: strings.TrimSpace(opts.ResourceGroupName),
		agentName:         strings.TrimSpace(opts.AgentName),
		tenantID:          strings.TrimSpace(opts.TenantID),
		tokenScope:        scope,
		userAgent:         buildUserAgent(opts.ProviderVersion),
		retryBackoffs:     retryBackoffs,
		credential:        opts.Credential,
		httpClient:        httpClient,
		preview:           opts.Preview,
	}, nil
}

// Endpoint returns the normalized data-plane base URL.
func (c *Client) Endpoint() string {
	return c.endpoint
}

// ClientConfig returns the resolved non-secret provider metadata.
func (c *Client) ClientConfig() ClientConfig {
	return ClientConfig{
		Endpoint:          c.endpoint,
		AgentResourceID:   c.agentResourceID,
		SubscriptionID:    c.subscriptionID,
		ResourceGroupName: c.resourceGroupName,
		AgentName:         c.agentName,
		TenantID:          c.tenantID,
		TokenScope:        c.tokenScope,
		Preview:           c.preview,
	}
}

// UserAgent returns the User-Agent header sent on data-plane requests.
func (c *Client) UserAgent() string {
	return c.userAgent
}

// PreviewEnabled reports whether provider-level preview opt-in is enabled.
func (c *Client) PreviewEnabled() bool {
	return c.preview
}

// DoJSON executes an authenticated JSON HTTP request against the data-plane endpoint.
func (c *Client) DoJSON(ctx context.Context, method, path string, reqBody, respBody any) error {
	rawBody, err := c.doRaw(ctx, method, path, reqBody)
	if err != nil {
		return err
	}

	if respBody != nil && len(bytes.TrimSpace(rawBody)) > 0 {
		targetURL := c.endpoint + "/" + strings.TrimLeft(path, "/")
		if err := json.Unmarshal(rawBody, respBody); err != nil {
			return fmt.Errorf("decoding response from %s %s: %w", method, targetURL, err)
		}
	}

	return nil
}

func (c *Client) doRaw(ctx context.Context, method, path string, reqBody any) ([]byte, error) {
	targetURL := c.endpoint + "/" + strings.TrimLeft(path, "/")
	return c.doRawURL(ctx, method, targetURL, reqBody)
}

func (c *Client) resolveNextURL(currentURL, rawRef string) (string, error) {
	ref, err := url.Parse(strings.TrimSpace(rawRef))
	if err != nil {
		return "", fmt.Errorf("parsing nextLink %q: %w", rawRef, err)
	}
	current, err := url.Parse(currentURL)
	if err != nil {
		return "", fmt.Errorf("parsing current URL %q: %w", currentURL, err)
	}
	resolved := current.ResolveReference(ref)
	if !strings.EqualFold(resolved.Scheme, c.baseURL.Scheme) || !strings.EqualFold(resolved.Host, c.baseURL.Host) {
		return "", fmt.Errorf("nextLink %q targets a different origin than endpoint %q", rawRef, c.endpoint)
	}
	return resolved.String(), nil
}

func (c *Client) doRawURL(ctx context.Context, method, targetURL string, reqBody any) ([]byte, error) {
	var encoded []byte
	if reqBody != nil {
		var marshalErr error
		encoded, marshalErr = json.Marshal(reqBody)
		if marshalErr != nil {
			return nil, fmt.Errorf("encoding request body: %w", marshalErr)
		}
	}

	for attempt := 0; ; attempt++ {
		token, err := c.credential.GetToken(ctx, policy.TokenRequestOptions{
			Scopes: []string{c.tokenScope},
		})
		if err != nil {
			return nil, fmt.Errorf("acquiring Microsoft Entra access token for scope %q: %w", c.tokenScope, err)
		}

		var bodyReader io.Reader
		if encoded != nil {
			bodyReader = bytes.NewReader(encoded)
		}

		req, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
		if err != nil {
			return nil, fmt.Errorf("creating request %s %s: %w", method, targetURL, err)
		}

		req.Header.Set("Authorization", "Bearer "+token.Token)
		req.Header.Set("User-Agent", c.userAgent)
		req.Header.Set("Accept", "application/json")
		if encoded != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("sending request %s %s: %w", method, targetURL, err)
		}

		rawBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("reading response from %s %s: %w", method, targetURL, readErr)
		}

		requestID := strings.TrimSpace(resp.Header.Get("x-ms-request-id"))
		correlationID := strings.TrimSpace(resp.Header.Get("x-ms-correlation-request-id"))
		logFields := map[string]any{
			"method":     method,
			"path":       req.URL.Path,
			"status":     resp.StatusCode,
			"request_id": requestID,
		}
		if correlationID != "" {
			logFields["correlation_request_id"] = correlationID
		}
		tflog.Debug(ctx, "SRE Agent HTTP request completed", logFields)

		if isRetryableMethod(method) && isRetryableStatus(resp.StatusCode) && attempt < len(c.retryBackoffs) {
			if err := sleepWithContext(ctx, c.retryBackoffs[attempt]); err != nil {
				return nil, err
			}
			continue
		}

		// Classify HTML responses before HTTP 404 so an HTML 404 page from a gateway
		// or SPA fallback is treated as ErrRouteUnavailable rather than ErrNotFound.
		if isHTMLResponse(resp.Header.Get("Content-Type"), rawBody) {
			return nil, &RouteUnavailableError{
				StatusCode:  resp.StatusCode,
				Method:      method,
				URL:         targetURL,
				ContentType: strings.TrimSpace(resp.Header.Get("Content-Type")),
			}
		}

		// If a previous DELETE attempt succeeded upstream before a gateway error was returned,
		// the retried DELETE receives 404 Not Found and should be treated as idempotent success.
		if method == http.MethodDelete && attempt > 0 && resp.StatusCode == http.StatusNotFound {
			return nil, nil
		}

		if resp.StatusCode >= 400 {
			return nil, &APIError{
				StatusCode:           resp.StatusCode,
				Method:               method,
				URL:                  targetURL,
				Body:                 strings.TrimSpace(string(rawBody)),
				RequestID:            requestID,
				CorrelationRequestID: correlationID,
			}
		}

		return rawBody, nil
	}
}

func isRetryableMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodPut, http.MethodDelete:
		return true
	default:
		return false
	}
}

func isRetryableStatus(statusCode int) bool {
	switch statusCode {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

func isHTMLResponse(contentType string, body []byte) bool {
	if strings.Contains(strings.ToLower(contentType), "text/html") {
		return true
	}
	trimmed := strings.TrimSpace(string(body))
	if len(trimmed) == 0 {
		return false
	}
	prefix := strings.ToLower(trimmed)
	if len(prefix) > 15 {
		prefix = prefix[:15]
	}
	return strings.HasPrefix(prefix, "<!doctype") || strings.HasPrefix(prefix, "<html")
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func normalizeEndpoint(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("endpoint is required")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid endpoint %q: %w", raw, err)
	}
	if (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return "", fmt.Errorf("invalid endpoint %q: must be an absolute http or https URL", raw)
	}
	if parsed.Scheme == "http" && !isLoopbackHost(parsed.Hostname()) {
		return "", fmt.Errorf("invalid endpoint %q: cleartext http:// is only allowed for loopback hosts (localhost, 127.0.0.1, ::1)", raw)
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

func isLoopbackHost(host string) bool {
	return strings.EqualFold(host, "localhost") || host == "127.0.0.1" || host == "::1"
}

func buildUserAgent(providerVersion string) string {
	ver := strings.TrimSpace(providerVersion)
	if ver == "" {
		ver = "dev"
	}
	return fmt.Sprintf("terraform-provider-sreagent/%s", ver)
}
