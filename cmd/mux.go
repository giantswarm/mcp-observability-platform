package cmd

import (
	"context"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-toolkit/httpx"
	"github.com/giantswarm/mcp-toolkit/telemetry/tracing"
	mcpsrv "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"sigs.k8s.io/controller-runtime/pkg/healthz"

	"github.com/giantswarm/mcp-observability-platform/internal/authz"
	"github.com/giantswarm/mcp-observability-platform/internal/grafana"
	"github.com/giantswarm/mcp-observability-platform/internal/observability"
	"github.com/giantswarm/mcp-observability-platform/internal/server"
)

const mcpPath = "/mcp"
const ssePath = "/sse"

// buildMCPMux wraps the OAuth + MCP routes so inbound W3C traceparents become
// server spans.
func buildMCPMux(transport string, mcp *mcpsrv.Server, oauthHandler *handler.Handler, jwtMode bool) http.Handler {
	mux := http.NewServeMux()

	oauthHandler.RegisterOAuthRoutes(mux, handler.OAuthRoutesOptions{IncludeMetadata: true})

	protect := func(next http.Handler) http.Handler {
		if jwtMode {
			forward := next
			next = oauthHandler.RequireProviderIDToken(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				providerToken, _ := handler.ProviderIDTokenFromContext(request.Context())
				forward.ServeHTTP(writer, request.WithContext(grafana.WithUserToken(request.Context(), providerToken)))
			}))
		}
		return oauthHandler.ValidateToken(next)
	}
	switch transport {
	case transportStreamableHTTP:
		mux.Handle(mcpPath, protect(server.StreamableHTTPHandler(mcp)))
	case transportSSE:
		sseHandler := server.SSEHandler(mcp)
		mux.Handle(ssePath, protect(sseHandler))
		mux.Handle("/message", protect(sseHandler))
	}

	return tracing.HTTPHandler(mux, "mcp",
		otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
			return r.Method + " " + r.URL.Path
		}),
	)
}

func buildObsMux(lister authz.OrgLister, cacheAlive *atomic.Bool) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/healthz", healthz.CheckHandler{Checker: healthz.Ping})
	mux.Handle("/readyz", healthz.CheckHandler{Checker: readyzChecker(lister, cacheAlive)})
	mux.Handle("/metrics", observability.MetricsHandler())
	return mux
}

// runHTTP launches srv via httpx.Run in a goroutine. A bind failure or
// unexpected server error triggers abort so the parent shutdownCtx cancels
// and the rest of the lifecycle drains. The returned channel emits the
// final error (nil on graceful shutdown) once the server has stopped.
func runHTTP(ctx context.Context, srv *http.Server, drain time.Duration, label string, logger *slog.Logger, abort context.CancelFunc) <-chan error {
	done := make(chan error, 1)
	go func() {
		logger.Info(label+" listening", "addr", srv.Addr)
		err := httpx.Run(ctx, srv, drain)
		if err != nil {
			logger.Error(label+" server failed", "error", err)
			abort()
		}
		done <- err
	}()
	return done
}
