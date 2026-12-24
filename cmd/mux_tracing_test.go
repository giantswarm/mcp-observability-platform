package cmd

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/giantswarm/mcp-oauth/handler"
	"github.com/giantswarm/mcp-oauth/providers/mock"
	oauthserver "github.com/giantswarm/mcp-oauth/server"
	"github.com/giantswarm/mcp-oauth/storage/memory"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestSignInCallbackSpanHidesTheCodeAndState(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() {
		otel.SetTracerProvider(previous)
		require.NoError(t, provider.Shutdown(context.WithoutCancel(t.Context())))
	})

	store := memory.New()
	logger := slog.New(slog.DiscardHandler)
	oauth, err := oauthserver.New(mock.NewProvider(), store, store, store, &oauthserver.Config{Issuer: "https://mcp.example"}, logger)
	if err != nil {
		store.Stop()
	}
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, oauth.Shutdown(context.WithoutCancel(t.Context()))) })
	native := mcp.NewServer(&mcp.Implementation{Name: "tracing", Version: "v0.0.0"}, nil)
	host := httptest.NewServer(buildMCPMux(transportStreamableHTTP, native, handler.New(oauth, logger), false))

	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, host.URL+"/oauth/callback?code=one-time-code&state=sealed-state&iss=dex", nil)
	require.NoError(t, err)
	response, err := host.Client().Do(request)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	host.Close()

	spans := exporter.GetSpans()
	require.Len(t, spans, 1)
	query := ""
	for _, kv := range spans[0].Attributes {
		if kv.Key == "url.query" {
			query = kv.Value.AsString()
		}
	}
	require.Equal(t, "code=REDACTED&state=REDACTED&iss=dex", query)
}
