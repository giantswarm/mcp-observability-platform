package grafana

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

var tracer = otel.Tracer("github.com/giantswarm/mcp-observability-platform/internal/grafana")

// maxResponseBytes caps every upstream response read so a pathological
// body can't OOM the MCP pod. 16 MiB is well above any realistic
// query payload and far below pod RSS.
const maxResponseBytes = 16 << 20

// defaultDatasourceCacheTTL bounds how stale a cached ListDatasources
// response may be. 30s matches the cadence at which observability-operator
// reconciles datasources, so a freshly added/removed DS surfaces within
// one TTL without paying a Grafana RTT on every alerting fanout or
// single-DS resolve.
const defaultDatasourceCacheTTL = 30 * time.Second

// redactedHeader wraps a secret header value (auth token) so that %v / %#v
// prints of the Client never leak the credential. Use string(r) to get the
// raw value when setting the HTTP header.
type redactedHeader string

func (r redactedHeader) String() string   { return "[REDACTED]" }
func (r redactedHeader) GoString() string { return "[REDACTED]" }

// errInvalidDatasourceProxyPath is returned by DatasourceProxy when the
// caller supplies a path that could escape the
// /api/datasources/proxy/{id}/ prefix (SSRF defence).
var errInvalidDatasourceProxyPath = errors.New("grafana: invalid datasource proxy path")

// ErrNoUserToken is returned in JWT auth mode when ctx carries no caller
// token (see WithUserToken). The request is not sent: there is no shared
// credential to fall back to.
var ErrNoUserToken = errors.New("grafana: no caller token to forward")

// ErrUnauthorized is returned in JWT auth mode when Grafana answers 401,
// i.e. it rejected the caller's own token.
var ErrUnauthorized = errors.New("grafana: unauthorized")

// Config holds the connection parameters for Grafana. Exactly one of
// Token, BasicAuth or JWTHeader must be set.
type Config struct {
	URL string
	// Token is a Grafana server-admin service-account token (preferred).
	Token string
	// BasicAuth is "user:password" for the built-in admin user. Used
	// when the Grafana version doesn't allow promoting SAs to Grafana
	// Server Admin via API. Mutually exclusive with Token.
	BasicAuth string
	// JWTHeader selects JWT auth mode: every request carries the
	// caller's own token (UserTokenFromContext) in this header, and no
	// shared credential is sent. Grafana validates it via [auth.jwt].
	// Mutually exclusive with Token and BasicAuth.
	JWTHeader  string
	HTTPClient *http.Client
}

// User is Grafana's projection of one user account, as returned by
// /api/users/lookup.
type User struct {
	ID int64 `json:"id"`
}

// Client carries the Grafana operations not delegated to upstream's
// per-call GrafanaClient: server-admin lookups (which need OrgID=0 to
// use the SA's global context) and a generic datasource proxy.
type Client interface {
	VerifyServerAdmin(ctx context.Context) error
	LookupUser(ctx context.Context, loginOrEmail string) (*User, error)
	LookupDatasourceByUID(ctx context.Context, opts RequestOpts, uid string) (Datasource, error)
	ListDatasources(ctx context.Context, opts RequestOpts) ([]Datasource, error)
	UserOrgs(ctx context.Context, userID int64) ([]UserOrgMembership, error)
	CurrentUserOrgs(ctx context.Context) ([]UserOrgMembership, error)
	DatasourceProxy(ctx context.Context, opts RequestOpts, dsID int64, path string, query url.Values) (json.RawMessage, error)
}

type client struct {
	base       *url.URL
	authHeader redactedHeader
	// jwtHeader, when set, replaces authHeader with the caller's own
	// token from ctx (JWT auth mode).
	jwtHeader string
	http      *http.Client

	// dsCache caches ListDatasources by OrgID, plus a hash of the
	// caller's token in JWT auth mode so a per-user result never serves
	// another caller. ListDatasources drops expired entries on every store, so the map
	// holds only what was fetched within one TTL. now/dsCacheTTL are
	// pluggable for tests; defaults are set in New.
	dsCache    sync.Map
	dsCacheTTL time.Duration
	now        func() time.Time
}

// dsCacheKey is the key half of client.dsCache.
type dsCacheKey struct {
	orgID      int64
	credential [sha256.Size]byte
}

// dsCacheEntry is the value half of client.dsCache. dss is shared
// across callers — Datasource fields are value types, so mutation via
// one caller's slice would be visible to another's. Treat the slice as
// read-only at every call site (current call sites only iterate).
type dsCacheEntry struct {
	dss      []Datasource
	deadline time.Time
}

// New validates cfg and returns a Client. Token, BasicAuth and
// JWTHeader are mutually exclusive; one of them is required.
func New(cfg Config) (Client, error) {
	if cfg.URL == "" {
		return nil, errors.New("grafana: URL is required")
	}
	set := 0
	for _, v := range []string{cfg.Token, cfg.BasicAuth, cfg.JWTHeader} {
		if v != "" {
			set++
		}
	}
	if set == 0 {
		return nil, errors.New("grafana: Token, BasicAuth or JWTHeader is required")
	}
	if set > 1 {
		return nil, errors.New("grafana: set only one of Token, BasicAuth or JWTHeader")
	}
	u, err := url.Parse(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("grafana: parse URL: %w", err)
	}
	hc := cfg.HTTPClient
	if hc == nil {
		base := &http.Transport{
			MaxIdleConns:        32,
			MaxIdleConnsPerHost: 16,
			// Cap concurrent connections per host so a tool-timeout
			// storm can't fan out unbounded sockets at one Grafana.
			MaxConnsPerHost: 32,
			IdleConnTimeout: 90 * time.Second,
		}
		// otelhttp.NewTransport emits a client span per request and
		// injects the W3C traceparent header so downstream Grafana
		// spans attach to our trace.
		hc = &http.Client{
			Timeout: 30 * time.Second,
			Transport: otelhttp.NewTransport(base,
				otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
					return "grafana " + r.Method + " " + r.URL.Path
				}),
			),
		}
	}
	authHeader := redactedHeader("Bearer " + cfg.Token)
	if cfg.BasicAuth != "" {
		authHeader = redactedHeader("Basic " + base64.StdEncoding.EncodeToString([]byte(cfg.BasicAuth)))
	}
	if cfg.JWTHeader != "" {
		// net/http copies custom headers to every redirect target, so
		// the caller's token would follow a 3xx off the Grafana origin.
		noRedirect := *hc
		noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
		hc = &noRedirect
	}
	return &client{
		base:       u,
		authHeader: authHeader,
		jwtHeader:  cfg.JWTHeader,
		http:       hc,
		dsCacheTTL: defaultDatasourceCacheTTL,
		now:        time.Now,
	}, nil
}

// RequestOpts controls org scoping and audit attribution on a single request.
// Caller is propagated to Grafana via X-Grafana-User so audit logs record
// the OIDC subject instead of the server-admin SA.
type RequestOpts struct {
	OrgID  int64
	Caller string // subject/email; forwarded as X-Grafana-User if non-empty
}

// UserOrgMembership is Grafana's projection of one org a user belongs to.
// Role is Grafana's computed role ("Admin" | "Editor" | "Viewer" | "None")
// evaluated against the SSO org_mapping setting.
type UserOrgMembership struct {
	OrgID int64  `json:"orgId"`
	Role  string `json:"role"`
}

// fetch is the sole HTTP entry point in this package. URL is built from
// c.base.JoinPath(path) locally — no caller can construct a *http.Request
// and hand it in, so the SA-token-bearing request cannot be directed
// off-origin from inside this package. In JWT auth mode a missing
// caller token fails with ErrNoUserToken before any request is built.
func (c *client) fetch(ctx context.Context, path string, query url.Values, opts RequestOpts) (status int, respBody []byte, contentType string, err error) {
	userToken := UserTokenFromContext(ctx)
	if c.jwtHeader != "" && userToken == "" {
		return 0, nil, "", ErrNoUserToken
	}
	u := c.base.JoinPath(path)
	if len(query) > 0 {
		u.RawQuery = query.Encode()
	}

	ctx, span := tracer.Start(ctx, "grafana."+strings.TrimPrefix(path, "/api/"),
		trace.WithAttributes(attribute.String("grafana.path", path)),
	)
	defer span.End()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
		return 0, nil, "", fmt.Errorf("grafana: new request: %w", err)
	}
	if c.jwtHeader != "" {
		req.Header.Set(c.jwtHeader, userToken)
	} else {
		req.Header.Set("Authorization", string(c.authHeader))
	}
	req.Header.Set("Accept", "application/json")
	// OrgID==0 is the no-switch sentinel: server-admin calls and
	// /api/health run in the SA's global context, not a per-org one.
	if opts.OrgID > 0 {
		req.Header.Set("X-Grafana-Org-Id", strconv.FormatInt(opts.OrgID, 10))
	}
	if opts.Caller != "" {
		req.Header.Set("X-Grafana-User", opts.Caller)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
		return 0, nil, "", fmt.Errorf("grafana: GET %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err = readLimited(resp)
	if err != nil {
		span.SetStatus(codes.Error, err.Error())
		return 0, nil, "", fmt.Errorf("grafana: GET %s: %w", path, err)
	}

	span.SetAttributes(attribute.Int("http.status_code", resp.StatusCode))
	if resp.StatusCode >= 300 {
		span.SetStatus(codes.Error, fmt.Sprintf("http %d", resp.StatusCode))
	}
	return resp.StatusCode, respBody, resp.Header.Get("Content-Type"), nil
}

// fetchJSON wraps fetch for JSON endpoints: HTTP >= 300 becomes an error
// (a 401 in JWT auth mode wraps ErrUnauthorized),
// Prometheus-family `{"status":"error"}` in a 200 body is translated
// into an error with the errorType/error message, and an explicitly
// non-JSON content-type (HTML from a misconfigured sidecar) surfaces
// as an error instead of a confusing parse failure downstream.
func (c *client) fetchJSON(ctx context.Context, path string, query url.Values, opts RequestOpts) (json.RawMessage, error) {
	status, respBody, contentType, err := c.fetch(ctx, path, query, opts)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized && c.jwtHeader != "" {
		return nil, fmt.Errorf("%w: GET %s: %s", ErrUnauthorized, path, string(respBody))
	}
	if status >= 300 {
		return nil, fmt.Errorf("grafana: GET %s: status %d: %s", path, status, string(respBody))
	}
	if !isJSONContentType(contentType) {
		return nil, fmt.Errorf("grafana: GET %s: unexpected content-type %q (want application/json) — check that no sidecar is intercepting /api calls", path, contentType)
	}
	if err := detectPromError(respBody); err != nil {
		return nil, fmt.Errorf("grafana: GET %s: %w", path, err)
	}
	return json.RawMessage(respBody), nil
}

// isJSONContentType returns false only when a content-type is set AND
// recognisably not JSON. Missing/empty is permitted (no info → fall
// through to the JSON parse).
func isJSONContentType(ct string) bool {
	if ct == "" {
		return true
	}
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return false
	}
	return mt == "application/json" || strings.HasSuffix(mt, "+json")
}

// VerifyServerAdmin calls GET /api/orgs, which requires the server-admin
// role. 401/403 means the SA is not server-admin and cannot switch org
// via X-Grafana-Org-Id.
func (c *client) VerifyServerAdmin(ctx context.Context) error {
	status, body, _, err := c.fetch(ctx, "/api/orgs", nil, RequestOpts{})
	if err != nil {
		return err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return fmt.Errorf("grafana: SA is not server-admin (status %d)", status)
	}
	if status >= 300 {
		return fmt.Errorf("grafana: GET /api/orgs: status %d: %s", status, string(body))
	}
	return nil
}

// LookupUser resolves a caller identity (email or login) to a Grafana
// user. Returns (nil, nil) when the user doesn't exist yet — Grafana
// only provisions users on first login, so a never-seen caller is a
// valid state. Server-admin only.
func (c *client) LookupUser(ctx context.Context, loginOrEmail string) (*User, error) {
	if loginOrEmail == "" {
		return nil, errors.New("grafana: loginOrEmail is required")
	}
	q := url.Values{"loginOrEmail": []string{loginOrEmail}}
	status, body, _, err := c.fetch(ctx, "/api/users/lookup", q, RequestOpts{})
	if err != nil {
		return nil, fmt.Errorf("grafana: lookup %q: %w", loginOrEmail, err)
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	if status >= 300 {
		return nil, fmt.Errorf("grafana: lookup %q: status %d: %s", loginOrEmail, status, string(body))
	}
	var out User
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("grafana: lookup unmarshal: %w", err)
	}
	return &out, nil
}

// LookupDatasourceByUID returns the org's datasource with the given UID.
// Implicit org-scope check: ListDatasources is called with the resolved
// org's RequestOpts, so a UID forged from another org won't match.
func (c *client) LookupDatasourceByUID(ctx context.Context, opts RequestOpts, uid string) (Datasource, error) {
	if uid == "" {
		return Datasource{}, errors.New("grafana: datasource uid is required")
	}
	list, err := c.ListDatasources(ctx, opts)
	if err != nil {
		return Datasource{}, err
	}
	for _, ds := range list {
		if ds.UID == uid {
			return ds, nil
		}
	}
	return Datasource{}, fmt.Errorf("grafana: datasource %q not found in org", uid)
}

// ListDatasources returns every datasource visible to the SA in the
// given org, with the jsonData.manageAlerts flag parsed. Grafana
// defaults manageAlerts to true and omits it when true; absent ⇒ true.
//
// Results are cached for dsCacheTTL (30s by default): per OrgID with a
// shared credential, per (OrgID, caller token) in JWT auth mode. Errors
// are not cached.
func (c *client) ListDatasources(ctx context.Context, opts RequestOpts) ([]Datasource, error) {
	key := dsCacheKey{orgID: opts.OrgID}
	if c.jwtHeader != "" {
		providerToken := UserTokenFromContext(ctx)
		if providerToken == "" {
			return nil, ErrNoUserToken
		}
		key.credential = sha256.Sum256([]byte(providerToken))
	}
	if v, ok := c.dsCache.Load(key); ok {
		if entry := v.(dsCacheEntry); c.now().Before(entry.deadline) {
			return entry.dss, nil
		}
	}
	dss, err := c.fetchDatasources(ctx, opts)
	if err != nil {
		return nil, err
	}
	now := c.now()
	// Drop expired entries: in JWT mode a key includes the token hash,
	// so a rotated token's entries are never read again.
	c.dsCache.Range(func(k, v any) bool {
		if !now.Before(v.(dsCacheEntry).deadline) {
			c.dsCache.Delete(k)
		}
		return true
	})
	c.dsCache.Store(key, dsCacheEntry{dss: dss, deadline: now.Add(c.dsCacheTTL)})
	return dss, nil
}

func (c *client) fetchDatasources(ctx context.Context, opts RequestOpts) ([]Datasource, error) {
	body, err := c.fetchJSON(ctx, "/api/datasources", nil, opts)
	if err != nil {
		return nil, err
	}
	var raw []struct {
		ID       int64  `json:"id"`
		UID      string `json:"uid"`
		Name     string `json:"name"`
		Type     string `json:"type"`
		JSONData struct {
			ManageAlerts *bool `json:"manageAlerts"`
		} `json:"jsonData"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("grafana: list datasources: %w", err)
	}
	out := make([]Datasource, len(raw))
	for i, r := range raw {
		manageAlerts := true
		if r.JSONData.ManageAlerts != nil {
			manageAlerts = *r.JSONData.ManageAlerts
		}
		out[i] = Datasource{
			ID:           r.ID,
			Name:         r.Name,
			UID:          r.UID,
			Type:         r.Type,
			ManageAlerts: manageAlerts,
		}
	}
	return out, nil
}

// UserOrgs returns the per-org roles Grafana has computed for the given
// user id (Admin/Editor/Viewer per org, as resolved from SSO org_mapping
// at the user's last login). Server-admin only.
func (c *client) UserOrgs(ctx context.Context, userID int64) ([]UserOrgMembership, error) {
	if userID <= 0 {
		return nil, errors.New("grafana: userID is required")
	}
	body, err := c.fetchJSON(ctx, fmt.Sprintf("/api/users/%d/orgs", userID), nil, RequestOpts{})
	if err != nil {
		return nil, err
	}
	var out []UserOrgMembership
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("grafana: user orgs unmarshal: %w", err)
	}
	return out, nil
}

// CurrentUserOrgs returns the per-org roles of the user the request
// authenticates as (GET /api/user/orgs). Used in JWT auth mode, where
// that user is the caller. A 401 wraps ErrUnauthorized.
func (c *client) CurrentUserOrgs(ctx context.Context) ([]UserOrgMembership, error) {
	status, body, _, err := c.fetch(ctx, "/api/user/orgs", nil, RequestOpts{})
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized {
		return nil, fmt.Errorf("%w: GET /api/user/orgs: %s", ErrUnauthorized, string(body))
	}
	if status >= 300 {
		return nil, fmt.Errorf("grafana: GET /api/user/orgs: status %d: %s", status, string(body))
	}
	var out []UserOrgMembership
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("grafana: current user orgs unmarshal: %w", err)
	}
	return out, nil
}

// DatasourceProxy forwards a GET to /api/datasources/proxy/{dsID}/{path}
// in the given org. Grafana applies the datasource's provisioned tenant
// headers.
//
// path is caller-controlled (e.g. "api/v2/alerts", "api/search") and
// must be treated as untrusted; validateDatasourceProxyPath rejects
// anything that could escape the proxy prefix.
func (c *client) DatasourceProxy(ctx context.Context, opts RequestOpts, dsID int64, path string, query url.Values) (json.RawMessage, error) {
	if err := validateDatasourceProxyPath(path); err != nil {
		return nil, err
	}
	return c.fetchJSON(ctx, fmt.Sprintf("/api/datasources/proxy/%d/%s", dsID, path), query, opts)
}

// detectPromError scans the first few hundred bytes for a JSON object
// with {"status":"error"}; if present, returns an error carrying the
// message. Bounded-size scan so we don't regex-walk multi-MiB responses.
func detectPromError(body []byte) error {
	if len(body) == 0 || body[0] != '{' {
		return nil
	}
	head := body
	if len(head) > 1024 {
		head = head[:1024]
	}
	if !bytes.Contains(head, []byte(`"status":"error"`)) &&
		!bytes.Contains(head, []byte(`"status": "error"`)) {
		return nil
	}
	var peek struct {
		Status    string `json:"status"`
		ErrorType string `json:"errorType"`
		Error     string `json:"error"`
	}
	if err := json.Unmarshal(body, &peek); err != nil {
		return nil
	}
	if peek.Status != "error" {
		return nil
	}
	if peek.ErrorType != "" {
		return fmt.Errorf("upstream error (%s): %s", peek.ErrorType, peek.Error)
	}
	return fmt.Errorf("upstream error: %s", peek.Error)
}

// validateDatasourceProxyPath is defence-in-depth against a future
// caller forgetting to url.PathEscape its input before passing the
// path to DatasourceProxy. Single-pass unescape.
func validateDatasourceProxyPath(p string) error {
	if p == "" {
		return fmt.Errorf("%w: empty", errInvalidDatasourceProxyPath)
	}
	if len(p) > 1024 {
		return fmt.Errorf("%w: too long (%d bytes)", errInvalidDatasourceProxyPath, len(p))
	}
	if strings.HasPrefix(p, "/") {
		return fmt.Errorf("%w: leading slash", errInvalidDatasourceProxyPath)
	}
	decoded, err := url.PathUnescape(p)
	if err != nil {
		return fmt.Errorf("%w: invalid URL escape: %v", errInvalidDatasourceProxyPath, err)
	}
	if strings.Contains(decoded, "..") {
		return fmt.Errorf("%w: contains dot-dot traversal", errInvalidDatasourceProxyPath)
	}
	return nil
}

func readLimited(resp *http.Response) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("grafana: read body: %w", err)
	}
	if len(body) > maxResponseBytes {
		return nil, fmt.Errorf("grafana: response exceeded %d bytes", maxResponseBytes)
	}
	return body, nil
}
