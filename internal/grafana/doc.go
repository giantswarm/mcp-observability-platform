// Package grafana is the Grafana adapter for this MCP. It carries:
//
//   - A thin HTTP client (client.go) for operations not delegated to
//     upstream's per-call GrafanaClient: user / org-role lookups
//     (LookupUser, UserOrgs, CurrentUserOrgs); the live datasource list
//     (ListDatasources, LookupDatasourceByUID — both cached for 30s
//     per OrgID, or per (OrgID, caller token) in JWT mode); the server-admin self-check
//     (VerifyServerAdmin); and a generic datasource passthrough
//     (DatasourceProxy).
//   - Datasource + DatasourceType taxonomy (datasource.go) — the
//     domain projection of a Grafana datasource and its plugin-type
//     enum, with MatchesType / FilterDatasourcesByType for
//     type-substring filtering. Mimir registers as "prometheus", so
//     callers with both a Mimir DS and a vanilla Prometheus DS in the
//     same org must disambiguate via an explicit datasourceUid.
//
// The surface is deliberately minimal — most Grafana operations are
// delegated to upstream grafana/mcp-grafana, which builds its own HTTP
// client per call.
//
// It supports three auth modes (see Config):
//
//   - A Grafana server-admin service-account token (an SA granted the
//     "Grafana Admin" server role), so that X-Grafana-Org-Id can switch
//     org context per request. Regular org-scoped SAs will NOT work.
//   - BasicAuth on the built-in admin user, as a dev/bootstrap fallback
//     when SA promotion isn't available.
//   - JWT: no shared credential. Every request forwards the caller's
//     own Dex ID token (WithUserToken) in Config.JWTHeader, and Grafana
//     validates it via [auth.jwt]. Grafana then applies the caller's own
//     permissions; the server-admin lookups (LookupUser, UserOrgs,
//     VerifyServerAdmin) are not usable and CurrentUserOrgs replaces
//     them. A request without a caller token fails with ErrNoUserToken.
//
// # SSRF posture
//
// Every outbound request flows through [client.fetch], the package's
// single HTTP entry point. fetch builds the URL from c.base.JoinPath
// locally and never accepts a caller-constructed URL — so it is
// structurally impossible to point an API call at a host other than
// the configured Grafana base. The Authorization-bearing request
// cannot be sent off-origin from inside this package.
//
// In JWT mode the client does not follow redirects. net/http copies
// custom headers such as Config.JWTHeader to a redirect target on any
// host, so the client returns a 3xx as an error status and the
// caller's token stays on the Grafana origin.
//
// For the datasource proxy specifically, [validateDatasourceProxyPath]
// guards against traversal / leading-slash / length-cap escapes in the
// caller-supplied path segment.
package grafana
