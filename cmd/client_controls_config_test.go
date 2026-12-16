package cmd

import (
	"log/slog"
	"os"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClientControlsEnvironmentDefaults(t *testing.T) {
	enable, disable, invalid := strconv.FormatBool(true), strconv.FormatBool(false), "not-a-bool"
	for _, testCase := range []struct {
		name                   string
		omit, restrict         string
		unset, jwtMode         bool
		wantOmit, wantRestrict bool
		wantErr                string
	}{
		{name: "variables absent", unset: true, wantOmit: true, wantRestrict: true},
		{name: "empty selects default", wantOmit: true, wantRestrict: true},
		{name: "explicit enable", omit: enable, restrict: enable, wantOmit: true, wantRestrict: true},
		{name: "explicit disable", omit: disable, restrict: disable},
		{name: "jwt mode keeps defaults", jwtMode: true, wantOmit: true, wantRestrict: true},
		{name: "jwt mode allows open redirect URIs", jwtMode: true, restrict: disable, wantOmit: true},
		{name: "jwt mode refuses the id_token in token responses", jwtMode: true, omit: disable, wantErr: envOAuthOmitIDToken},
		{name: "invalid omit", omit: invalid, wantErr: envOAuthOmitIDToken},
		{name: "invalid restrict", restrict: invalid, wantErr: envOAuthRestrictRegistrationLoopback},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			setOAuthTestEnvironment(t)
			if testCase.jwtMode {
				t.Setenv("GRAFANA_AUTH_MODE", grafanaAuthModeJWT)
			} else {
				t.Setenv("GRAFANA_AUTH_MODE", "")
			}
			t.Setenv(envOAuthOmitIDToken, testCase.omit)
			t.Setenv(envOAuthRestrictRegistrationLoopback, testCase.restrict)
			if testCase.unset {
				require.NoError(t, os.Unsetenv(envOAuthOmitIDToken))
				require.NoError(t, os.Unsetenv(envOAuthRestrictRegistrationLoopback))
			}
			settings, err := loadOAuthSettings(slog.New(slog.DiscardHandler), transportStreamableHTTP)
			configuration := settings.Server
			if testCase.wantErr != "" {
				require.ErrorContains(t, err, testCase.wantErr)
				require.Nil(t, configuration)
				return
			}
			require.NoError(t, err)
			require.Equal(t, testCase.wantOmit, configuration.OmitIDTokenInTokenResponse)
			require.Equal(t, testCase.wantRestrict, configuration.RestrictRegistrationToLoopbackRedirectURIs)
		})
	}
}

func TestClientMetadataAllowlistEnvironment(t *testing.T) {
	for _, testCase := range []struct {
		name, restrict, hosts, pinned string
		wantRestrict                  bool
		wantHosts                     []string
		wantPinned                    int
	}{
		{name: "chart defaults", restrict: strconv.FormatBool(false)},
		{name: "hosts", restrict: strconv.FormatBool(true), hosts: "claude.ai,vscode.dev", wantRestrict: true, wantHosts: []string{"claude.ai", "vscode.dev"}},
		{name: "pinned document", restrict: strconv.FormatBool(true), pinned: `[{"client_id":"https://client.example/metadata.json","client_name":"Example","redirect_uris":["http://127.0.0.1/callback"]}]`, wantRestrict: true, wantPinned: 1},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			setOAuthTestEnvironment(t)
			t.Setenv("OAUTH_RESTRICT_CLIENT_METADATA", testCase.restrict)
			t.Setenv("OAUTH_CLIENT_METADATA_HOSTS", testCase.hosts)
			if testCase.pinned != "" {
				t.Setenv("OAUTH_PRE_REGISTERED_CLIENT_ID_METADATA_DOCUMENTS", testCase.pinned)
			}
			settings, err := loadOAuthSettings(slog.New(slog.DiscardHandler), transportStreamableHTTP)
			require.NoError(t, err)
			require.Equal(t, testCase.wantRestrict, settings.Server.RestrictClientMetadata)
			require.ElementsMatch(t, testCase.wantHosts, settings.Server.ClientMetadataHosts)
			require.Len(t, settings.Server.PreRegisteredClientIDMetadataDocuments, testCase.wantPinned)
		})
	}
}
