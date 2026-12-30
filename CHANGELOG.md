# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.7.0] - 2026-12-30

### Added

- Run each Grafana call as the calling Dex user with `GRAFANA_AUTH_MODE=jwt`.
- Set the header that carries the caller's Dex token to Grafana with `GRAFANA_JWT_HEADER`.
- Select a shared Grafana credential explicitly with `GRAFANA_AUTH_MODE=serviceAccountToken` or `GRAFANA_AUTH_MODE=basicAuth`.
- Set the header that carries the caller's Dex token to Grafana with the chart value `grafana.jwtHeader`.
- Run each Grafana call as the calling Dex user with the chart value `grafana.authMode: jwt`.
- Build user-facing Grafana links from `GRAFANA_PUBLIC_URL` (Helm `grafana.publicUrl`).
- Refuse to start when `GRAFANA_PUBLIC_URL` is set to a value that is not an `http` or `https` URL.

### Changed

- Request the Dex `federated:id` scope at sign-in.
- **Breaking**: Default the chart to Grafana JWT mode; set `grafana.authMode: serviceAccountToken` to keep the shared service-account token.
- Open unauthenticated client registration by default in the chart; set `oauth.allowPublicClientRegistration: false` to require a registration token.
- **Breaking**: Leave the Dex `id_token` out of the token responses that MCP clients receive; set `OAUTH_OMIT_ID_TOKEN_IN_TOKEN_RESPONSE=false` to return it.
- Refuse to start in Grafana JWT mode with `OAUTH_OMIT_ID_TOKEN_IN_TOKEN_RESPONSE=false`.
- **Breaking**: Accept client registrations only with loopback redirect URIs; set `OAUTH_RESTRICT_REGISTRATION_TO_LOOPBACK_REDIRECT_URIS=false` to accept other redirect URIs.
- Request the `OAUTH_DEX_SCOPES` scopes from Dex also for MCP clients that ask for their own scopes.
- Bump `github.com/giantswarm/mcp-oauth` to `v1.36.0`. OAuth defaults and the normalized `OAUTH_TRUSTED_ISSUERS` value are read through `oauthconfig.SettingsFromLookup`; the process environment is no longer modified at startup.
- Bump `github.com/giantswarm/mcp-toolkit` to `v0.21.1` (which raises `github.com/modelcontextprotocol/go-sdk` to `v1.9.1`) and add `github.com/giantswarm/mcp-toolkit/telemetry` `v0.3.1`; tool policy, descriptions and the icon come from the toolkit's `gosdk` packages, and tracing from the `telemetry` module.
- Use mcp-oauth v1.24.0 shared configuration and cleanup, toolkit v0.12.0 policies and the validated upstream user context. Audit identity fields are nested under `user`.
- Accept delegated actors without an issuer. Preserve stable issuer and subject keys independently of verified email lookup.
- Configure resource-only OAuth mode and advertised authorization servers through chart values. Retain legacy issuer JSON keys for an overlap release.
- **Breaking**: Trusted issuers require HTTPS JWKS URLs and explicit audiences. See [upgrade instructions](docs/sdk-upgrade.md).
- Update github.com/giantswarm/mcp-oauth to v1.21.0 (giantswarm/mcp-observability-platform#303)
- **Breaking**: Restrict default chart ingress to platform gateways and Alloy metrics collectors; require a ServiceMonitor tenant. See [upgrade instructions](docs/sdk-upgrade.md).
- Use native official Go SDK tools, stateless streamable HTTP and caller-isolated SSE sessions. Preserve upstream schemas and native continuation data.
- **Breaking**: Bound complete JSON tool results and record validated issuer, subject, actor, tool and outcome without argument or profile values. Existing timeout and size-disable settings remain supported. See [upgrade instructions](docs/sdk-upgrade.md).
- **Breaking**: Require verified email for Grafana email lookup and isolate bounded role caches by issuer, subject and lookup identity. See [upgrade instructions](docs/sdk-upgrade.md).
- **Breaking**: Require encryption for persistent Valkey OAuth storage, including local HTTP development. Register optional OAuth routes according to the shared configuration. See [upgrade instructions](docs/sdk-upgrade.md).

### Removed

- The mcp-go dependency and cross-SDK JSON bridge.

### Fixed

- Redact the sign-in code, state and other credentials in the query strings recorded on HTTP server spans.

## [0.6.0] - 2026-11-20

### Changed

- Bump `github.com/giantswarm/mcp-oauth` to `v1.16.0`. JWKS and Dex requests follow `HTTPS_PROXY` and `NO_PROXY`; `OAUTH_TRUSTED_ISSUERS` entries with `allowPrivateIPJWKS` log a deprecation warning at startup. A host in a trusted issuer's `allowPrivateIPJWKSHosts` may resolve to an RFC 1918 or RFC 4193 address as well as a public one, but not to a loopback or link-local address.
- CIMD client registration is enabled by default. `OAUTH_ENABLE_CLIENT_ID_METADATA_DOCUMENTS=false` disables it; malformed values fail startup. DCR registration remains available under its existing access controls.
- Update github.com/giantswarm/mcp-oauth to v1.13.5 (giantswarm/mcp-observability-platform#283)
- mcp-grafana updated to v2.3.0. `list_tempo_attribute_names` and `list_tempo_attribute_values` accept `start` and `end`. `run_panel_query` runs Elasticsearch panels. (giantswarm/mcp-observability-platform#234)
- Update sigs.k8s.io/controller-runtime to v0.25.3 (giantswarm/mcp-observability-platform#289)
- Update actions/setup-go to v7.1.0 (giantswarm/mcp-observability-platform#290)
- Update github.com/mark3labs/mcp-go to v1.6.0 (giantswarm/mcp-observability-platform#293)

## [0.5.0] - 2026-11-09

### Added

- The server advertises the Giant Swarm logo as its MCP icon (`serverInfo.icons`), so muster and the developer portal show it.
- `diff_tempo_traces` compares two traces.
- `docs/tools.md` lists every tool as a model reads it (`make tools-doc`, kept current by a test). Tests hold the local tools to the description budget, every tool to the summary line, and each summary of an upstream tool to the upstream text it was written against: an mcp-grafana bump that changes that text fails until the summary is checked.

### Changed

- mcp-grafana updated to v2.2.0. mcp-grafana now exposes MCP Go SDK types; `gfBinder` converts them to `mark3labs/mcp-go`, which this server keeps using.
- `alerting_manage_rules` is renamed to `alerting_rules_read`. Update `--disabled-tools` / `tools.disabled` entries that name it.
- Tempo tools use mcp-grafana's native Tempo tools, which call Tempo through Grafana (`search_tempo_traces` through `/api/ds/query`). Tool names change: `traceql-search` → `search_tempo_traces`, `get-trace` → `get_tempo_trace`, `get-attribute-names` → `list_tempo_attribute_names`, `get-attribute-values` → `list_tempo_attribute_values`, `traceql-metrics-instant` / `traceql-metrics-range` → `query_tempo_metrics` (`type=instant|range`), `docs-traceql` → `get_tempo_traceql_docs`. The `tempo-app` MCP server (`query_frontend.mcp_server.enabled`) is no longer required, and Tempo tools register at startup without probing a Tempo datasource.
- Every tool description starts with a summary line of at most 120 runes, all muster's `filter_tools` shows ([giantswarm#38592](https://github.com/giantswarm/giantswarm/issues/38592)): the local tools' descriptions are rewritten with mcp-toolkit's `tooldesc.Describe`, and the 26 delegated tools whose upstream first line is longer get a summary line of ours before upstream's text (`internal/tools/summaries.go`).
- The `datasourceUid` description of the datasource-bound delegated tools and of the Alertmanager tools is one short hint instead of upstream's text plus a 290-rune hint.
- `generate_deeplink` with `shorten=true` returns the `/goto/<uid>` short URL, and an error carrying the full deeplink when shortening fails.
- mcp-oauth updated to v1.13.2: forwarded Dex ID tokens whose audience is trusted are accepted again, and a refused JWT bearer is logged with its cause.
- The local tools (`list_orgs`, `list_alerts`, `get_alert`, `list_silences`, `get_silence`) report `idempotentHint: true`: they write nothing, so a repeated call changes nothing.
- Moved the README install section to the top. It walks through the Dex client, the Grafana credential, the chart install from the OCI registry, and connecting Claude Code.

## [0.4.0] - 2026-10-02

### Added

- `subjectClaim` and `allowPrivateIPJWKSHosts` on `OAUTH_TRUSTED_ISSUERS` entries (and the `oauth.trustedIssuers` Helm values). `subjectClaim` remaps the caller subject to another claim's value (e.g. `email`); `allowPrivateIPJWKSHosts` allows the listed hostnames' JWKS URLs to resolve to a private IP while keeping SSRF protection elsewhere.
- Tool-call audit records and spans carry the acting agent of a delegated (on-behalf-of) token: `caller_actor` and the full RFC 8693 `act` chain.

### Changed

- mcp-oauth updated to v1.x.
- mcp-grafana updated to v1.4.2, fixing CVE-2026-15583 and CVE-2026-19516 (SSRF and service-account token exfiltration through the `X-Grafana-URL` header) and, through its dependencies, CVE-2026-93450 in `go-openapi/swag/jsonutils`. v1.4.2 is the last release that still ships the proxied MCP client the Tempo tools use. mcp-grafana now rejects argument keys a tool does not declare, so the synthetic `org` argument is stripped before a call is handed to it, and the Tempo client cache is keyed by organization and datasource UID because the client now pins the organization it was dialled for.
- OpenTelemetry-Go exporters updated to v1.46.0 and the log modules to v0.22.0, fixing GO-2026-6505, GO-2026-6508 and GO-2026-6615.
- `google.golang.org/grpc` updated to v1.83.2, fixing GO-2026-6443.
- `.nancy-ignore` no longer carries exceptions for dependency versions that are no longer in the build.
- `google.golang.org/grpc` updated to v1.83.0, fixing GO-2026-6061 (HTTP/2 transport).

### Fixed

- `values.schema.json` no longer rejects the free-form values the templates pass through with `toYaml`. The generator inferred a closed schema from the defaults, so `podLabels`, `podAnnotations`, `nodeSelector`, `affinity`, `service.annotations`, `serviceAccount.annotations`, `serviceMonitor.labels`, `httpRoute.annotations`, `autoscaling.hpa.behavior` and `autoscaling.vpa.resourcePolicy` accepted no keys at all, and `networkPolicy.ingress` accepted only `ports`. `networkPolicy.ingress` items now validate against the upstream Kubernetes `NetworkPolicyIngressRule`. This broke `helm unittest`, which validates values against the schema.
- `values.schema.json` no longer rejects valid Gateway API fields on `httpRoute.parentRefs` and `httpRoute.matches`. Their items were inferred from the defaults and accepted only `name`/`namespace`/`sectionName` and `path`; they now validate against the Gateway API HTTPRoute v1 `ParentReference` and `HTTPRouteMatch` schemas, so `group`, `kind`, `port`, `headers`, `method` and `queryParams` pass.

## [0.3.0] - 2026-06-30

### Added

- Optional Gateway API `HTTPRoute` (`httpRoute.enabled`) to expose the MCP HTTP surface through a Gateway.

### Fixed

- fixed logger init with updated mcp-toolkit

## [0.2.2] - 2026-06-26

### Fixed

- Faster multi-arch build by reusing architect-built binaries

## [0.2.1] - 2026-06-26

### Fixed

- Fix docker multi-arch images with proper architectures

## [0.2.0] - 2026-06-26

### Added

- Tool surface completion (roadmap §0): `run_panel_query`, `get_query_examples`, and `get_panel_image` (delegated), plus local `list_silences` / `get_silence` (AM v2 silences via Grafana's datasource proxy, with optional `datasourceUid` override).
- `--disabled-tools` flag on the `serve` command (CSV of MCP tool names) skips matching tools at registration; surfaced as `tools.disabled` in the Helm chart so operators can drop e.g. `alerting_manage_rules` or `get_panel_image` without rebuilding.
- `OAUTH_TRUSTED_ISSUERS` (Helm: `oauth.trustedIssuers`): accept Bearer JWTs from trusted external issuers (the muster broker) at `/mcp` alongside Dex, for agent OBO/M2M traffic. JSON array of entries with `issuer`, `jwksURL`, and optional `allowedAudiences`, `allowedClaims`, `acceptedTypHeaders` (defaults to `["at+jwt"]`), `allowPrivateIPJWKS`.

### Changed

- Bump `github.com/giantswarm/mcp-oauth` to v0.13.0.
- `X-Grafana-User` now carries the caller email, falling back to the OIDC subject when no email is present.

- Release binaries now include darwin/amd64, darwin/arm64, windows/amd64, and windows/arm64 alongside the existing linux targets. Windows binaries are named `mcp-observability-platform-windows-<arch>.exe`.
- Adopt `github.com/giantswarm/mcp-toolkit` v0.1.0 for cross-cutting plumbing. The bespoke `internal/server/middleware/{response_cap,timeout}.go` implementations and `internal/observability/tracing.go` are replaced by `responsecap.New`, `timeout.New`, `tracing.Init`. Logger construction switches to `logging.New`; the two-phase HTTP shutdown is now composed from two `httpx.Run` calls. Behaviour is preserved: response-cap default 128 KiB and tool timeout default 30s match the toolkit constants; the platform-specific cap hint (label matchers / sum/rate/topk advice) is set via `responsecap.Options.Hint`. The two-phase drain ordering (MCP first, observability second) is unchanged.
- `service.namespace=giantswarm.observability` and the K8s downward-API attrs (`POD_NAME`, `POD_NAMESPACE`, `NODE_NAME`) are now fed to the OTEL resource via `OTEL_RESOURCE_ATTRIBUTES` (the toolkit's tracing.Init reads them through `resource.WithFromEnv`). The Helm chart already exposes the downward-API env vars; merging happens in `cmd/serve.go` so existing deployments keep the same resource attribute set.

### Fixed

- `alerting_manage_rules` no longer 400s on multi-tenant Mimir setups: it now fans out across every datasource where Grafana's "Manage alerts" toggle is on (Mimir + Loki), tagging each entry by source. Pin a single datasource with `datasource_uid` to skip the fanout.
- `golang.org/x/net` bumped to v0.55.0 (GO-2026-5026: incorrect IDNA label validation in `golang.org/x/net/idna`).
- `list_datasources`, `get_datasource`, and any future delegated upstream tool that goes through grafana-openapi-client-go's no-ctx convenience methods now respect the caller's `org`. `gfBinder` now caches one `mcp-grafana` `GrafanaClient` per resolved OrgID, so `OrgIDRoundTripper` ships the correct `X-Grafana-Org-Id` even when go-openapi's runtime falls back to `context.Background()` and the per-call ctx override path can't fire.

### Changed

- `grafana.Client.ListDatasources` is now cached per-OrgID with a 30s TTL (`LookupDatasourceByUID` inherits transparently), eliminating the extra Grafana RTT every alerting fanout and single-DS resolve previously paid.
- Single-DS tools (metrics, logs, Tempo, Alertmanager v2) resolve datasources via live `/api/datasources` instead of the CR-derived `Organization.Datasources` slice (`MatchKind`, `LookupDatasourceUIDByID`, `Organization.FindDatasource` are gone). Each tool gains an optional `datasourceUid` override so the LLM can scope a query to a specific tenant; default behaviour unchanged — first match by plugin type, i.e. the multi-tenant `gs-mimir` / `gs-loki` aggregate.
- Tempo tools delegate to Tempo's own MCP server (`/api/mcp`) via Grafana's datasource proxy. `query_traces` and `list_tempo_tag_*` become `traceql-search`, `get-trace`, `get-attribute-names`, `get-attribute-values`, `traceql-metrics-instant`, `traceql-metrics-range`, `docs-traceql`. Requires `tempo-app` chart with `query_frontend.mcp_server.enabled=true`; if not reachable at startup the binder logs a warning and skips registration.

## [0.1.0] - 2026-04-29

### Added

- Read-only MCP tool surface across Grafana, Mimir, Loki, Tempo, and Alertmanager v2. Most tools delegate to upstream `grafana/mcp-grafana` via `gfBinder` (`internal/tools/grafanabind.go`), which adds the `org` argument and resolves OrgID + datasource UID server-side; Tempo, Alertmanager v2, and `list_orgs` stay local.
- OAuth 2.1 via `mcp-oauth` (Dex IdP); multi-tenant authz derived from `GrafanaOrganization` CR membership; fail-closed `RequireCaller` middleware on top of upstream-validated bearers.
- Three transports — `streamable-http` (default), `sse`, `stdio` — sharing one HTTP listener with `/metrics`, `/healthz`, and `/readyz`. Per-tool timeout, response-size cap with structured `response_too_large` payload, and a `tool_call` audit slog line per invocation.
- Prometheus tool-call counter + error counter + duration histogram, OTEL tracing (no-op without `OTEL_EXPORTER_OTLP_ENDPOINT`), and `trace_id` / `span_id` on every audit line for log-trace correlation.
- Helm chart with NetworkPolicy, HPA, VPA, PDB, ServiceMonitor, and example overlays for memory- and Valkey-backed OAuth storage.

[Unreleased]: https://github.com/giantswarm/mcp-observability-platform/compare/v0.7.0...HEAD
[0.7.0]: https://github.com/giantswarm/mcp-observability-platform/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/giantswarm/mcp-observability-platform/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/giantswarm/mcp-observability-platform/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/giantswarm/mcp-observability-platform/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/giantswarm/mcp-observability-platform/compare/v0.2.2...v0.3.0
[0.2.2]: https://github.com/giantswarm/mcp-observability-platform/compare/v0.2.1...v0.2.2
[0.2.1]: https://github.com/giantswarm/mcp-observability-platform/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/giantswarm/mcp-observability-platform/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/giantswarm/mcp-observability-platform/releases/tag/v0.1.0
