// Copyright 2025 MongoDB Inc
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package auth

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/mongodb/atlas-cli-core/config"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/cli"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	authcode "go.mongodb.org/atlas-sdk/v20261209001/auth/code"
	"go.uber.org/mock/gomock"
)

func Test_tokenOpts_Run_PrintsExchangedToken(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockConfig := NewMockTokenConfig(ctrl)
	mockExchanger := NewMockTokenExchanger(ctrl)
	buf := new(bytes.Buffer)

	opts := &tokenOpts{
		config:    mockConfig,
		exchanger: mockExchanger,
	}
	opts.OutWriter = buf
	opts.Output = "template" // the raw token is printed regardless of output format

	mockConfig.EXPECT().AccessToken().Return("stored-access-token").Times(1)
	mockExchanger.EXPECT().
		ExchangeToken(gomock.Any(), "stored-access-token", "").
		Return(&authcode.Token{AccessToken: "exchanged-access-token"}, nil).
		Times(1)

	require.NoError(t, opts.Run(t.Context()))
	assert.Equal(t, "exchanged-access-token\n", buf.String())
}

func Test_tokenOpts_Run_Resource(t *testing.T) {
	tests := []struct {
		name     string
		private  bool
		resource string
		want     string
	}{
		{name: "no resource by default", want: ""},
		{name: "private", private: true, want: privateAPIResource},
		{name: "explicit resource", resource: "https://api-dev.example.com/api/private", want: "https://api-dev.example.com/api/private"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockConfig := NewMockTokenConfig(ctrl)
			mockExchanger := NewMockTokenExchanger(ctrl)
			buf := new(bytes.Buffer)

			opts := &tokenOpts{
				config:    mockConfig,
				exchanger: mockExchanger,
				private:   tt.private,
				resource:  tt.resource,
			}
			opts.OutWriter = buf

			mockConfig.EXPECT().AccessToken().Return("stored-access-token").Times(1)
			mockExchanger.EXPECT().
				ExchangeToken(gomock.Any(), "stored-access-token", tt.want).
				Return(&authcode.Token{AccessToken: "exchanged-access-token"}, nil).
				Times(1)

			require.NoError(t, opts.Run(t.Context()))
			assert.Equal(t, "exchanged-access-token\n", buf.String())
		})
	}
}

func Test_tokenOpts_Run_ExchangeError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockConfig := NewMockTokenConfig(ctrl)
	mockExchanger := NewMockTokenExchanger(ctrl)
	buf := new(bytes.Buffer)

	opts := &tokenOpts{
		config:    mockConfig,
		exchanger: mockExchanger,
	}
	opts.OutWriter = buf

	exchangeErr := &authcode.OAuthError{
		Operation:        "token exchange",
		StatusCode:       400,
		ErrorCode:        "invalid_target",
		ErrorDescription: "unknown resource",
		ErrorURI:         "https://example.com/errors/invalid_target",
	}
	mockConfig.EXPECT().AccessToken().Return("stored-access-token").Times(1)
	mockExchanger.EXPECT().ExchangeToken(gomock.Any(), "stored-access-token", "").Return(nil, exchangeErr).Times(1)

	err := opts.Run(t.Context())
	require.ErrorIs(t, err, exchangeErr)
	assert.Contains(t, err.Error(), "invalid_target")
	assert.Contains(t, err.Error(), "unknown resource")
	assert.Contains(t, err.Error(), "https://example.com/errors/invalid_target")
	assert.Empty(t, buf.String())
}

func Test_tokenOpts_Run_NoToken(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockConfig := NewMockTokenConfig(ctrl)
	mockExchanger := NewMockTokenExchanger(ctrl)
	buf := new(bytes.Buffer)

	opts := &tokenOpts{
		config:    mockConfig,
		exchanger: mockExchanger,
	}
	opts.OutWriter = buf

	mockConfig.EXPECT().AccessToken().Return("").Times(1)
	mockConfig.EXPECT().Name().Return("test-profile").Times(1)

	err := opts.Run(t.Context())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no access token found for profile test-profile")
}

// newTestTokenCommand wires a token command whose exchanger prefixes the subject token, so tests see which token was exchanged.
func newTestTokenCommand(t *testing.T, refresher *cli.RefresherOpts, profile *config.Profile, args ...string) (*bytes.Buffer, func() error, *[]string) {
	t.Helper()
	var resources []string
	ctrl := gomock.NewController(t)
	exchanger := NewMockTokenExchanger(ctrl)
	exchanger.EXPECT().ExchangeToken(gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, subjectToken, resource string) (*authcode.Token, error) {
			resources = append(resources, resource)
			return &authcode.Token{AccessToken: "exchanged:" + subjectToken}, nil
		}).AnyTimes()

	cmd := newTokenBuilder(refresher, func(p *config.Profile) TokenExchanger {
		require.Same(t, profile, p)
		return exchanger
	})
	cmd.SetContext(config.WithProfile(t.Context(), profile))
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs(args)
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	return buf, cmd.Execute, &resources
}

func TestTokenBuilder_UsesContextProfileAndDoesNotRefreshValidToken(t *testing.T) {
	setDefaultProfile(t, testAccessTokenWithExpiry(time.Now().Add(-time.Hour)), "default-refresh-token")
	accessToken := testAccessTokenWithExpiry(time.Now().Add(time.Hour))
	profile := config.NewProfile("context-profile", config.NewInMemoryStore())
	profile.SetAuthType(config.UserAccount)
	profile.SetAccessToken(accessToken)

	refresher := &cli.RefresherOpts{}
	refresher.WithUserAccountRefresher(func(context.Context, *config.Profile) error {
		t.Fatal("valid tokens must not be refreshed")
		return nil
	})
	buf, execute, resources := newTestTokenCommand(t, refresher, profile)

	require.NoError(t, execute())
	assert.Equal(t, "exchanged:"+accessToken+"\n", buf.String())
	assert.Equal(t, []string{""}, *resources)
	assert.Equal(t, accessToken, profile.AccessToken(), "the exchanged token must not be stored")
}

func TestTokenBuilder_ResourceFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "no flags", want: ""},
		{name: "private", args: []string{"--private"}, want: privateAPIResource},
		{name: "resource", args: []string{"--resource", "https://api-local.example.com/api/private"}, want: "https://api-local.example.com/api/private"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			profile := setDefaultProfile(t, testAccessTokenWithExpiry(time.Now().Add(time.Hour)), "refresh-token")
			profile.SetAuthType(config.UserAccount)

			_, execute, resources := newTestTokenCommand(t, &cli.RefresherOpts{}, profile, tt.args...)

			require.NoError(t, execute())
			assert.Equal(t, []string{tt.want}, *resources)
		})
	}
}

func TestTokenBuilder_PrivateAndResourceAreMutuallyExclusive(t *testing.T) {
	profile := setDefaultProfile(t, testAccessTokenWithExpiry(time.Now().Add(time.Hour)), "refresh-token")
	profile.SetAuthType(config.UserAccount)

	buf, execute, resources := newTestTokenCommand(t, &cli.RefresherOpts{}, profile, "--private", "--resource", "https://example.com")

	err := execute()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "none of the others can be")
	assert.Empty(t, *resources)
	assert.Empty(t, buf.String())
}

func TestTokenBuilder_ResourceFlagIsHidden(t *testing.T) {
	cmd := TokenBuilder()
	assert.True(t, cmd.Flags().Lookup("resource").Hidden)
	assert.False(t, cmd.Flags().Lookup("private").Hidden)
}

func TestTokenBuilder_RejectsNonUserAccountProfiles(t *testing.T) {
	for _, authType := range []config.AuthMechanism{config.UserAccountLegacy, config.ServiceAccount, config.APIKeys, config.NoAuth, ""} {
		t.Run(string(authType), func(t *testing.T) {
			profile := setDefaultProfile(t, testAccessTokenWithExpiry(time.Now().Add(-time.Hour)), "refresh-token")
			profile.SetAuthType(authType)
			ctrl := gomock.NewController(t)
			flow := mocks.NewMockRefresher(ctrl)
			flow.EXPECT().RefreshToken(gomock.Any(), gomock.Any()).Times(0)

			refresher := &cli.RefresherOpts{}
			refresher.WithFlow(flow)
			refresher.WithUserAccountRefresher(func(context.Context, *config.Profile) error {
				t.Fatal("rejected profiles must not be refreshed")
				return nil
			})
			buf, execute, resources := newTestTokenCommand(t, refresher, profile)

			require.ErrorIs(t, execute(), errTokenRequiresUserAccount)
			assert.Empty(t, *resources)
			assert.Empty(t, buf.String())
		})
	}
}

func TestTokenBuilder_ExpiredTokenWithoutRefreshTokenDoesNotPrint(t *testing.T) {
	profile := setDefaultProfile(t, testAccessTokenWithExpiry(time.Now().Add(-time.Hour)), "")
	profile.SetAuthType(config.UserAccount)

	refresher := &cli.RefresherOpts{}
	refresher.WithUserAccountRefresher(func(context.Context, *config.Profile) error { return nil })
	buf, execute, resources := newTestTokenCommand(t, refresher, profile)

	require.ErrorContains(t, execute(), "expired and no refresh token is available")
	assert.Empty(t, *resources)
	assert.Empty(t, buf.String())
}

func setDefaultProfile(t *testing.T, accessToken, refreshToken string) *config.Profile {
	t.Helper()

	previousProfile := config.Default()
	profile := config.NewProfile("test-profile", config.NewInMemoryStore())
	profile.SetAccessToken(accessToken)
	profile.SetRefreshToken(refreshToken)
	config.SetDefaultProfile(profile)
	t.Cleanup(func() {
		config.SetDefaultProfile(previousProfile)
	})

	previousTokenRefreshed := cli.TokenRefreshed
	cli.TokenRefreshed = false
	t.Cleanup(func() {
		cli.TokenRefreshed = previousTokenRefreshed
	})

	return profile
}

func testAccessTokenWithExpiry(expiry time.Time) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	claims := `{"exp":` + strconv.FormatInt(expiry.Unix(), 10) + `}`
	payload := base64.RawURLEncoding.EncodeToString([]byte(claims))
	signature := base64.RawURLEncoding.EncodeToString([]byte("signature"))
	return header + "." + payload + "." + signature
}

func TestTokenBuilder_UserAccountRefreshesThroughAuthServer(t *testing.T) {
	tests := []struct {
		name       string
		refreshErr error
	}{
		{name: "refreshed"},
		{name: "refresh fails", refreshErr: errors.New("refresh failed")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			profile := setDefaultProfile(t, testAccessTokenWithExpiry(time.Now().Add(-time.Hour)), "refresh-token")
			profile.SetAuthType(config.UserAccount)
			ctrl := gomock.NewController(t)
			// The device flow must never receive Authorization Code tokens.
			flow := mocks.NewMockRefresher(ctrl)

			calls := 0
			refresher := &cli.RefresherOpts{}
			refresher.WithFlow(flow)
			refresher.WithUserAccountRefresher(func(_ context.Context, p *config.Profile) error {
				calls++
				require.Same(t, profile, p)
				if tt.refreshErr != nil {
					return tt.refreshErr
				}
				p.SetAccessToken("new-access-token")
				return nil
			})
			buf, execute, resources := newTestTokenCommand(t, refresher, profile)

			err := execute()
			require.Equal(t, 1, calls)
			if tt.refreshErr != nil {
				require.ErrorIs(t, err, tt.refreshErr)
				assert.Empty(t, *resources)
				assert.Empty(t, buf.String())
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "exchanged:new-access-token\n", buf.String())
			assert.Equal(t, "new-access-token", profile.AccessToken())
		})
	}
}

func TestRefresherOpts_SkipsLegacyRefreshForOtherAuthTypes(t *testing.T) {
	tests := []struct {
		name     string
		authType config.AuthMechanism
		setup    func(*config.Profile)
	}{
		{
			name:     "API keys",
			authType: config.APIKeys,
			setup: func(profile *config.Profile) {
				profile.SetPublicAPIKey("public")
				profile.SetPrivateAPIKey("private")
			},
		},
		{
			name:     "service account",
			authType: config.ServiceAccount,
			setup: func(profile *config.Profile) {
				profile.SetClientID("client-id")
				profile.SetClientSecret("client-secret")
			},
		},
		{name: "no auth", authType: config.NoAuth},
		{name: "unset auth type"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MCLI_AUTH_TYPE", "")
			t.Setenv("MCLI_CLIENT_ID", "")
			t.Setenv("MCLI_CLIENT_SECRET", "")
			t.Setenv("MCLI_PUBLIC_API_KEY", "")
			t.Setenv("MCLI_PRIVATE_API_KEY", "")
			profile := setDefaultProfile(t, testAccessTokenWithExpiry(time.Now().Add(-time.Hour)), "stale-refresh-token")
			profile.SetAuthType(tt.authType)
			if tt.setup != nil {
				tt.setup(profile)
			}

			ctrl := gomock.NewController(t)
			flow := mocks.NewMockRefresher(ctrl)
			flow.EXPECT().RefreshToken(gomock.Any(), gomock.Any()).Times(0)

			refresher := &cli.RefresherOpts{}
			refresher.WithFlow(flow)
			refresher.WithUserAccountRefresher(func(context.Context, *config.Profile) error {
				t.Fatal("non-user-account profiles must not use the Authorization Server refresher")
				return nil
			})
			require.NoError(t, refresher.RefreshAccessTokenForProfile(t.Context(), profile))
		})
	}
}

func TestAuthServerTokenExchanger_ExchangesAtDiscoveredTokenEndpoint(t *testing.T) {
	const clientID = "test-client-id"
	t.Setenv("MONGODB_ATLAS_AUTH_CLIENT_ID", clientID)

	var form url.Values
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/oauth/token", r.URL.Path)
		assert.Empty(t, r.Header.Get("Authorization"), "public clients send no client authentication")
		if !assert.NoError(t, r.ParseForm()) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		form = r.PostForm
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"exchanged-access-token","issued_token_type":"urn:ietf:params:oauth:token-type:access_token","token_type":"Bearer","expires_in":300}`))
	}))
	t.Cleanup(server.Close)

	profile := config.NewProfile("test-profile", config.NewInMemoryStore())
	profile.SetAuthType(config.UserAccount)
	profile.SetAuthServerIssuer(server.URL)
	profile.SetAuthServerMetadata(&authcode.AuthServerMetadata{
		Issuer:                server.URL,
		AuthorizationEndpoint: server.URL + "/oauth/authorize",
		TokenEndpoint:         server.URL + "/oauth/token",
		CacheExpiry:           time.Now().Add(time.Hour),
	})

	exchanger := authServerTokenExchanger{profile: profile, client: server.Client()}
	token, err := exchanger.ExchangeToken(t.Context(), "subject-access-token", privateAPIResource)
	require.NoError(t, err)
	assert.Equal(t, "exchanged-access-token", token.AccessToken)
	assert.Equal(t, url.Values{
		"grant_type":           {"urn:ietf:params:oauth:grant-type:token-exchange"},
		"client_id":            {clientID},
		"subject_token":        {"subject-access-token"},
		"subject_token_type":   {"urn:ietf:params:oauth:token-type:access_token"},
		"requested_token_type": {"urn:ietf:params:oauth:token-type:access_token"},
		"resource":             {privateAPIResource},
	}, form)
}
