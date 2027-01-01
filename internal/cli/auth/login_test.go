// Copyright 2022 MongoDB Inc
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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/AlecAivazis/survey/v2"
	"github.com/creack/pty"
	"github.com/mongodb/atlas-cli-core/config"
	"github.com/mongodb/atlas-cli-core/transport"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/api"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/cli/commonerrors"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/flag"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/mocks"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/pointer"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/prompt"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/validate"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/atlas-sdk/v20261209001/admin"
	authcode "go.mongodb.org/atlas-sdk/v20261209001/auth/code"
	"go.mongodb.org/atlas/auth"
	"go.uber.org/mock/gomock"
	"golang.org/x/oauth2"
)

func Test_loginOpts_SyncWithOAuthAccessProfile(t *testing.T) {
	ctrl := gomock.NewController(t)

	tests := []struct {
		name            string
		isGov           bool
		expectedService string
	}{
		{name: "cloud service run", isGov: false, expectedService: "cloud"},
		{name: "cloudgov service run", isGov: true, expectedService: "cloudgov"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockConfig := NewMockLoginConfig(ctrl)
			opts := &LoginOpts{
				NoBrowser:    true,
				AccessToken:  "at",
				RefreshToken: "rt",
				IsGov:        tt.isGov,
			}
			opts.OutWriter = new(bytes.Buffer)

			mockConfig.EXPECT().SetService(tt.expectedService).Times(1)
			mockConfig.EXPECT().SetAccessToken(opts.AccessToken).Times(1)
			mockConfig.EXPECT().SetRefreshToken(opts.RefreshToken).Times(1)
			mockConfig.EXPECT().SetClientID(gomock.Any()).Times(0)
			mockConfig.EXPECT().SetOpsManagerURL(gomock.Any()).Times(0)

			require.NoError(t, opts.SyncWithOAuthAccessProfile(mockConfig)())
		})
	}
}

func Test_loginOpts_LoginRun_UserAccountLegacy(t *testing.T) {
	t.Setenv("MCLI_CLIENT_ID", "")
	profile := setDefaultProfile(t, "", "")
	profile.SetOpsManagerURL("https://cloud-dev.mongodb.com/")

	ctrl := gomock.NewController(t)
	mockFlow := mocks.NewMockRefresher(ctrl)
	mockConfig := NewMockLoginConfig(ctrl)
	mockStore := mocks.NewMockProjectOrgsLister(ctrl)
	mockAsker := NewMockTrackAsker(ctrl)

	buf := new(bytes.Buffer)

	opts := &LoginOpts{
		config:       mockConfig,
		Asker:        mockAsker,
		NoBrowser:    true,
		savedProfile: savedProfileWith(nil),
	}
	opts.WithFlow(mockFlow)
	opts.OutWriter = buf
	opts.Store = mockStore

	mockAsker.EXPECT().
		TrackAskOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ survey.Prompt, answer any, _ ...survey.AskOpt) error {
			if s, ok := answer.(*string); ok {
				*s = userAccountLegacyAuth
			}
			return nil
		})

	expectedCode := &auth.DeviceCode{
		UserCode:        "12345678",
		VerificationURI: "http://localhost",
		DeviceCode:      "123",
		ExpiresIn:       300,
		Interval:        10,
	}
	ctx := t.Context()
	mockFlow.
		EXPECT().
		RequestCode(ctx).
		Return(expectedCode, nil, nil).
		Times(1)

	expectedToken := &auth.Token{
		AccessToken:  "asdf",
		RefreshToken: "querty",
		Scope:        "openid",
		IDToken:      "1",
		TokenType:    "Bearer",
		ExpiresIn:    3600,
	}
	mockFlow.
		EXPECT().
		PollToken(ctx, expectedCode).
		Return(expectedToken, nil, nil).
		Times(1)

	mockConfig.EXPECT().SetAuthType(config.UserAccountLegacy).Times(1)
	mockConfig.EXPECT().SetService("cloud").Times(1)
	mockConfig.EXPECT().SetAccessToken("asdf").Times(1)
	mockConfig.EXPECT().SetRefreshToken("querty").Times(1)
	mockConfig.EXPECT().SetClientID(gomock.Any()).Times(0)
	mockConfig.EXPECT().SetOpsManagerURL(gomock.Any()).Times(0)
	mockConfig.EXPECT().OrgID().Return("").AnyTimes()
	mockConfig.EXPECT().ProjectID().Return("").AnyTimes()
	mockConfig.EXPECT().AccessTokenSubject().Return("test@10gen.com", nil).Times(1)
	mockConfig.EXPECT().Save().Return(nil).Times(1)

	opts.SkipConfig = true

	err := opts.LoginRun(ctx)
	require.NoError(t, err)
}

// completeAuthCodeCallback hits the loopback server with the expected state and code, in place of a browser.
func completeAuthCodeCallback(ctx context.Context, authorizationCode string) func(*authcode.AuthServerMetadata, string, string, string) (string, error) {
	return func(_ *authcode.AuthServerMetadata, redirectURI, state, _ string) (string, error) {
		callbackURL, err := url.Parse(redirectURI)
		if err != nil {
			return "", err
		}
		if callbackURL.Hostname() != "127.0.0.1" || callbackURL.Path != authCodeCallbackPath {
			return "", fmt.Errorf("unexpected redirect URI %q", redirectURI)
		}
		q := callbackURL.Query()
		q.Set("state", state)
		q.Set("code", authorizationCode)
		callbackURL.RawQuery = q.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, callbackURL.String(), nil)
		if err != nil {
			return "", err
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		return "https://authorize.mongodb.com/authorize", nil
	}
}

func Test_loginOpts_LoginRun_UserAccount(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockConfig := NewMockLoginConfig(ctrl)
	mockAuthCode := NewMockAuthorizationCodeFlow(ctrl)
	mockStore := mocks.NewMockProjectOrgsLister(ctrl)
	mockAsker := NewMockTrackAsker(ctrl)

	buf := new(bytes.Buffer)

	opts := &LoginOpts{
		config:    mockConfig,
		Asker:     mockAsker,
		NoBrowser: true,
		authCode:  mockAuthCode,
	}
	opts.OutWriter = buf
	opts.Store = mockStore

	mockAsker.EXPECT().
		TrackAskOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ survey.Prompt, answer any, _ ...survey.AskOpt) error {
			if s, ok := answer.(*string); ok {
				*s = userAccountAuth
			}
			return nil
		})

	ctx := t.Context()
	issuer := &url.URL{Scheme: "https", Host: "authorize.mongodb.com"}
	metadata := &authcode.AuthServerMetadata{
		Issuer:      issuer.String(),
		CacheExpiry: time.Now().Add(time.Hour),
	}
	mockConfig.EXPECT().AuthServerMetadata().Return(nil).Times(1)
	mockAuthCode.EXPECT().ResolveAuthServerMetadata(ctx, nil).Return(metadata, nil).Times(1)
	mockConfig.EXPECT().SetAuthServerMetadata(metadata).Times(1)

	const authorizationCode = "auth-code-123"
	mockAuthCode.EXPECT().
		AuthorizationURL(metadata, gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(completeAuthCodeCallback(ctx, authorizationCode)).
		Times(1)

	tokenExpiry := time.Now().Add(time.Hour).UTC()
	token := &authcode.Token{
		AccessToken:  "asdf",
		RefreshToken: "querty",
		Expiry:       tokenExpiry,
	}
	mockAuthCode.EXPECT().
		ExchangeCode(ctx, metadata, authorizationCode, gomock.Any(), gomock.Any()).
		Return(token, nil).
		Times(1)

	mockConfig.EXPECT().SetAuthType(config.UserAccount).Times(1)
	mockConfig.EXPECT().SetService("cloud").AnyTimes()
	mockConfig.EXPECT().SetAccessToken("asdf").AnyTimes()
	mockConfig.EXPECT().SetRefreshToken("querty").AnyTimes()
	mockConfig.EXPECT().SetTokenExpiry(tokenExpiry.Format(time.RFC3339)).Times(1)
	mockConfig.EXPECT().SetAuthServerIssuer(metadata.Issuer).Times(1)
	mockConfig.EXPECT().SetOpsManagerURL(gomock.Any()).Times(0)
	mockConfig.EXPECT().OrgID().Return("").AnyTimes()
	mockConfig.EXPECT().ProjectID().Return("").AnyTimes()
	mockConfig.EXPECT().AccessTokenSubject().Return("test@10gen.com", nil).Times(1)
	mockConfig.EXPECT().Save().Return(nil).Times(2)

	opts.SkipConfig = true

	err := opts.LoginRun(ctx)
	require.NoError(t, err)
	assert.Contains(t, buf.String(), authCodeLoginNotice)
	assert.Contains(t, buf.String(), authCodeNoBrowserNotice)
	assert.Contains(t, buf.String(), "To continue, go to https://authorize.mongodb.com/authorize")
	assert.Contains(t, buf.String(), "Successfully logged in as test@10gen.com")
}

func Test_loginOpts_printAuthCodeLoginNotice(t *testing.T) {
	tests := []struct {
		name             string
		noBrowser        bool
		wantNoBrowserMsg bool
	}{
		{name: "browser enabled"},
		{name: "noBrowser enabled", noBrowser: true, wantNoBrowserMsg: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			buf := new(bytes.Buffer)
			opts := &LoginOpts{NoBrowser: tt.noBrowser}
			opts.OutWriter = buf

			opts.printAuthCodeLoginNotice()

			assert.Contains(t, buf.String(), authCodeLoginNotice)
			if tt.wantNoBrowserMsg {
				assert.Contains(t, buf.String(), authCodeNoBrowserNotice)
			} else {
				assert.NotContains(t, buf.String(), authCodeNoBrowserNotice)
			}
		})
	}
}

func TestLoginRun_APIKeys_Success(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockConfig := NewMockLoginConfig(ctrl)
	mockAsker := NewMockTrackAsker(ctrl)
	mockStore := mocks.NewMockProjectOrgsLister(ctrl)

	opts := &LoginOpts{
		config:       mockConfig,
		Asker:        mockAsker,
		savedProfile: savedProfileWith(nil),
	}
	opts.OutWriter = new(bytes.Buffer)
	opts.Store = mockStore

	mockAsker.EXPECT().
		TrackAskOne(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ survey.Prompt, answer any, _ ...survey.AskOpt) error {
			if s, ok := answer.(*string); ok {
				*s = prompt.APIKeysAuth
			}
			return nil
		})

	mockAsker.EXPECT().
		TrackAsk(gomock.Any(), opts).
		DoAndReturn(func(_ []*survey.Question, answer any, _ ...survey.AskOpt) error {
			if o, ok := answer.(*LoginOpts); ok {
				o.PublicAPIKey = "public-key"
				o.PrivateAPIKey = "private-key"
			}
			return nil
		})

	mockConfig.EXPECT().SetAuthType(config.APIKeys).Times(1)
	mockConfig.EXPECT().SetService("cloud").Times(1)
	mockConfig.EXPECT().SetPublicAPIKey("public-key").Times(1)
	mockConfig.EXPECT().SetPrivateAPIKey("private-key").Times(1)

	opts.SkipConfig = true

	err := opts.LoginRun(t.Context())
	require.NoError(t, err)
}

type confirmMock struct{}

func (confirmMock) Prompt(_ *survey.PromptConfig) (any, error) {
	return true, nil
}

func (confirmMock) Cleanup(_ *survey.PromptConfig, _ any) error {
	return nil
}

func (confirmMock) Error(_ *survey.PromptConfig, err error) error {
	return err
}

func Test_loginOpts_promptAuthType(t *testing.T) {
	t.Run("valid authType flag skips the prompt", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockAsker := NewMockTrackAsker(ctrl)
		opts := &LoginOpts{Asker: mockAsker, authType: prompt.ServiceAccountAuth}

		require.NoError(t, opts.promptAuthType())
		assert.Equal(t, prompt.ServiceAccountAuth, opts.authType)
		assert.True(t, opts.authTypeFromFlag)
	})

	t.Run("invalid authType flag errors without prompting", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockAsker := NewMockTrackAsker(ctrl)
		opts := &LoginOpts{Asker: mockAsker, authType: "NotARealType"}

		require.Error(t, opts.promptAuthType())
	})

	t.Run("authType flag takes precedence over force", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockAsker := NewMockTrackAsker(ctrl)
		opts := &LoginOpts{Asker: mockAsker, authType: prompt.APIKeysAuth, force: true}

		require.NoError(t, opts.promptAuthType())
		assert.Equal(t, prompt.APIKeysAuth, opts.authType)
		assert.True(t, opts.authTypeFromFlag)
	})

	t.Run("force defaults to UserAccount without prompting when authType is unset", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockAsker := NewMockTrackAsker(ctrl)
		opts := &LoginOpts{Asker: mockAsker, force: true}

		require.NoError(t, opts.promptAuthType())
		assert.Equal(t, userAccountAuth, opts.authType)
		assert.False(t, opts.authTypeFromFlag)
	})

	t.Run("no flags falls back to the interactive prompt", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockAsker := NewMockTrackAsker(ctrl)
		mockAsker.EXPECT().TrackAskOne(gomock.Any(), gomock.Any()).
			DoAndReturn(func(_ survey.Prompt, response any, _ ...survey.AskOpt) error {
				*response.(*string) = prompt.APIKeysAuth
				return nil
			}).Times(1)
		opts := &LoginOpts{Asker: mockAsker}

		require.NoError(t, opts.promptAuthType())
		assert.Equal(t, prompt.APIKeysAuth, opts.authType)
		assert.False(t, opts.authTypeFromFlag)
	})
}

const connectionDroppedMessage = "lost the connection to MongoDB Atlas before login finished; this is usually a temporary network issue, so try again"

// assertHidesFailedRequest checks that none of Go's `Post "<url>": EOF` text reaches the user.
func assertHidesFailedRequest(t *testing.T, err error) {
	t.Helper()
	for _, s := range []string{"http", "Post", "EOF"} {
		assert.NotContains(t, err.Error(), s)
	}
}

func Test_loginOpts_LoginRun_ConnectionDropped(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockFlow := mocks.NewMockRefresher(ctrl)
	mockConfig := NewMockLoginConfig(ctrl)

	opts := &LoginOpts{
		config:       mockConfig,
		Asker:        NewMockTrackAsker(ctrl),
		NoBrowser:    true,
		authType:     userAccountLegacyAuth,
		savedProfile: savedProfileWith(nil),
	}
	opts.Output = "plaintext"
	opts.WithFlow(mockFlow)
	opts.OutWriter = new(bytes.Buffer)

	ctx := t.Context()
	dropped := &url.Error{Op: "Post", URL: "https://cloud.mongodb.com/api/private/unauth/account/device/code", Err: io.EOF}
	mockFlow.EXPECT().RequestCode(ctx).Return(nil, nil, dropped).Times(1)
	mockConfig.EXPECT().SetAuthType(config.UserAccountLegacy).Times(1)

	err := opts.LoginRun(ctx)
	require.ErrorIs(t, err, io.EOF)
	require.ErrorIs(t, err, dropped)
	assert.Equal(t, connectionDroppedMessage, err.Error())
	assertHidesFailedRequest(t, err)
}

func Test_explainNetworkError(t *testing.T) {
	const pollURL = "https://cloud.mongodb.com/api/private/unauth/account/device/token"
	tlsErr := errors.New("tls: failed to verify certificate")

	tests := []struct {
		name  string
		err   error
		cause error // set when the error should be rewritten
	}{
		{name: "nil stays nil", err: nil},
		{name: "connection closed mid-request", err: &url.Error{Op: "Post", URL: pollURL, Err: io.EOF}, cause: io.EOF},
		{name: "connection closed mid-response", err: &url.Error{Op: "Post", URL: pollURL, Err: io.ErrUnexpectedEOF}, cause: io.ErrUnexpectedEOF},
		{name: "wrapped connection drop", err: fmt.Errorf("polling token: %w", &url.Error{Op: "Post", URL: pollURL, Err: io.EOF}), cause: io.EOF},
		{name: "stdin EOF is not a network error", err: io.EOF},
		{name: "other transport errors are left alone", err: &url.Error{Op: "Post", URL: pollURL, Err: tlsErr}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := explainNetworkError(tt.err)
			if tt.cause == nil {
				assert.Equal(t, tt.err, got)
				return
			}
			assert.Equal(t, connectionDroppedMessage, got.Error())
			assertHidesFailedRequest(t, got)
			require.ErrorIs(t, got, tt.cause)
			require.ErrorIs(t, got, tt.err)
			var urlErr *url.Error
			require.ErrorAs(t, got, &urlErr)
			assert.Equal(t, pollURL, urlErr.URL)
		})
	}
}

func Test_loginOpts_browserConfirmationRequired(t *testing.T) {
	tests := []struct {
		name             string
		force            bool
		authTypeFromFlag bool
		want             bool
	}{
		{name: "neither set requires confirmation", want: true},
		{name: "force skips confirmation", force: true, want: false},
		{name: "authType flag skips confirmation", authTypeFromFlag: true, want: false},
		{name: "both set skips confirmation", force: true, authTypeFromFlag: true, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := &LoginOpts{force: tt.force, authTypeFromFlag: tt.authTypeFromFlag}
			assert.Equal(t, tt.want, opts.browserConfirmationRequired())
		})
	}
}

func Test_loginOpts_promptOutput(t *testing.T) {
	t.Run("valid output flag skips the prompt", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockAsker := NewMockTrackAsker(ctrl)
		opts := &LoginOpts{Asker: mockAsker}
		opts.Output = "json"

		require.NoError(t, opts.promptOutput())
		assert.Equal(t, "json", opts.Output)
	})

	t.Run("invalid output flag errors without prompting", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockAsker := NewMockTrackAsker(ctrl)
		opts := &LoginOpts{Asker: mockAsker}
		opts.Output = "xml"

		require.Error(t, opts.promptOutput())
	})

	t.Run("no flag falls back to the interactive prompt", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockAsker := NewMockTrackAsker(ctrl)
		mockAsker.EXPECT().TrackAsk(gomock.Any(), gomock.Any()).Times(1)
		opts := &LoginOpts{Asker: mockAsker}

		require.NoError(t, opts.promptOutput())
	})

	t.Run("authType flag without output skips the prompt and leaves output unset", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		opts := &LoginOpts{Asker: NewMockTrackAsker(ctrl), authTypeFromFlag: true}

		require.NoError(t, opts.promptOutput())
		assert.Empty(t, opts.Output)
	})
}

func TestLoginOpts_setUpProfile_Programmatic_NoOutputFlag(t *testing.T) {
	tests := []struct {
		name        string
		savedOutput string
	}{
		{name: "keeps the profile's saved output", savedOutput: "json"},
		{name: "leaves a new profile without an output", savedOutput: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			profile := setDefaultProfile(t, "", "")
			profile.SetOutput(tt.savedOutput)

			opts, mockConfig, mockStore, mockExecutor := programmaticLoginOpts(t)
			opts.Output = ""
			orgsResponse(t, mockExecutor, admin.AtlasOrganization{Id: pointer.Get(testOrgID)})
			mockConfig.EXPECT().OrgID().Return("").Times(1)
			mockConfig.EXPECT().SetOrgID("").Times(1)
			projectsResponse(mockStore, admin.Group{Id: pointer.Get(testProjectID)})
			mockConfig.EXPECT().ProjectID().Return("").Times(1)
			mockConfig.EXPECT().SetProjectID("").Times(1)
			mockConfig.EXPECT().Save().Return(nil).Times(1)
			mockConfig.EXPECT().OrgID().Return(testOrgID).Times(1)
			mockConfig.EXPECT().ProjectID().Return(testProjectID).Times(1)

			require.NoError(t, opts.setUpProfile(t.Context()))
			assert.Equal(t, tt.savedOutput, profile.Output())
		})
	}
}

func Test_loginOpts_validateLoginFlags(t *testing.T) {
	tests := []struct {
		name                                                                              string
		authType, output, clientID, clientSecret, publicKey, privateKey, orgID, projectID string
		wantErr                                                                           bool
	}{
		{name: "no flags set is valid (fully interactive)"},
		{name: "credential flag set without authType errors", clientID: "id", wantErr: true},
		{name: "output set without authType errors", output: "json", wantErr: true},
		{name: "authType set without output is valid", authType: userAccountAuth},
		{name: "authType ServiceAccount with full credentials and no output is valid", authType: prompt.ServiceAccountAuth, clientID: "id", clientSecret: "secret"},
		{name: "authType UserAccount with output is valid", authType: userAccountAuth, output: "json"},
		{name: "authType UserAccount with invalid output errors", authType: userAccountAuth, output: "xml", wantErr: true},
		{name: "authType ServiceAccount without credentials errors", authType: prompt.ServiceAccountAuth, output: "json", wantErr: true},
		{name: "authType ServiceAccount with only clientId errors", authType: prompt.ServiceAccountAuth, output: "json", clientID: "id", wantErr: true},
		{name: "authType ServiceAccount with full credentials is valid", authType: prompt.ServiceAccountAuth, output: "json", clientID: "id", clientSecret: "secret"},
		{name: "authType ServiceAccount with full credentials and ids is valid", authType: prompt.ServiceAccountAuth, output: "json", clientID: "id", clientSecret: "secret", orgID: "5a1b39eec902201990f12345", projectID: "5efda6aea3f2ed2e7dd6ce05"},
		{name: "authType APIKeys without credentials errors", authType: prompt.APIKeysAuth, output: "json", wantErr: true},
		{name: "authType APIKeys with full credentials is valid", authType: prompt.APIKeysAuth, output: "json", publicKey: "pub", privateKey: "priv"},
		{name: "invalid orgID errors", orgID: "nothex", wantErr: true},
		{name: "invalid projectID errors", projectID: "nothex", wantErr: true},
		{name: "valid orgID without authType is valid", orgID: "5a1b39eec902201990f12345"},
		{name: "valid projectID without authType is valid", projectID: "5efda6aea3f2ed2e7dd6ce05"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := &LoginOpts{
				authType:      tt.authType,
				ClientID:      tt.clientID,
				ClientSecret:  tt.clientSecret,
				PublicAPIKey:  tt.publicKey,
				PrivateAPIKey: tt.privateKey,
				orgIDFlag:     tt.orgID,
				projectIDFlag: tt.projectID,
			}
			opts.Output = tt.output

			err := opts.validateLoginFlags()
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func Test_credentialsProvided(t *testing.T) {
	tests := []struct {
		name string
		opts LoginOpts
		want bool
	}{
		{
			name: "service account both flags set",
			opts: LoginOpts{authType: prompt.ServiceAccountAuth, ClientID: "id", ClientSecret: "secret"},
			want: true,
		},
		{
			name: "service account only clientId set",
			opts: LoginOpts{authType: prompt.ServiceAccountAuth, ClientID: "id"},
			want: false,
		},
		{
			name: "service account neither flag set",
			opts: LoginOpts{authType: prompt.ServiceAccountAuth},
			want: false,
		},
		{
			name: "api keys both flags set",
			opts: LoginOpts{authType: prompt.APIKeysAuth, PublicAPIKey: "pub", PrivateAPIKey: "priv"},
			want: true,
		},
		{
			name: "api keys only publicApiKey set",
			opts: LoginOpts{authType: prompt.APIKeysAuth, PublicAPIKey: "pub"},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.opts.credentialsProvided())
		})
	}
}

func Test_loginOpts_setProgrammaticCredentials(t *testing.T) {
	t.Run("both credential flags set skips the prompt", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockAsker := NewMockTrackAsker(ctrl)
		mockConfig := NewMockLoginConfig(ctrl)
		opts := &LoginOpts{
			Asker:        mockAsker,
			config:       mockConfig,
			authType:     prompt.ServiceAccountAuth,
			ClientID:     "id",
			ClientSecret: "secret",
		}
		opts.OutWriter = new(bytes.Buffer)

		mockConfig.EXPECT().SetService(gomock.Any()).Times(1)
		mockConfig.EXPECT().SetClientID("id").Times(1)
		mockConfig.EXPECT().SetClientSecret("secret").Times(1)

		require.NoError(t, opts.setProgrammaticCredentials())
		assert.Empty(t, opts.OutWriter.(*bytes.Buffer).String())
	})

	t.Run("partial credential flags fall back to the interactive prompt", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockAsker := NewMockTrackAsker(ctrl)
		mockConfig := NewMockLoginConfig(ctrl)
		opts := &LoginOpts{Asker: mockAsker, config: mockConfig, authType: prompt.ServiceAccountAuth, ClientID: "id"}
		opts.OutWriter = new(bytes.Buffer)

		mockAsker.EXPECT().TrackAsk(gomock.Any(), opts).Return(nil).Times(1)
		mockConfig.EXPECT().SetService(gomock.Any()).Times(1)
		mockConfig.EXPECT().SetClientID("id").Times(1)

		require.NoError(t, opts.setProgrammaticCredentials())
	})
}

func Test_shouldRetryAuthenticate(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockAsker := NewMockTrackAsker(ctrl)
	opts := &LoginOpts{Asker: mockAsker}

	type args struct {
		err error
		p   survey.Prompt
	}
	tests := []struct {
		name      string
		args      args
		wantRetry bool
		wantErr   require.ErrorAssertionFunc
	}{
		{
			name: "timed out error",
			args: args{
				err: auth.ErrTimeout,
				p:   &confirmMock{},
			},
			wantRetry: true,
			wantErr:   require.NoError,
		},
		{
			name: "random error",
			args: args{
				err: errors.New("random"),
				p:   &confirmMock{},
			},
			wantRetry: false,
			wantErr:   require.NoError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockAsker.EXPECT().TrackAskOne(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ survey.Prompt, answer any, _ ...survey.AskOpt) error {
					if b, ok := answer.(*bool); ok {
						*b = tt.wantRetry
					}
					return nil
				},
			).AnyTimes()
			gotRetry, err := opts.shouldRetryAuthenticate(tt.args.err, tt.args.p, true)
			tt.wantErr(t, err, fmt.Sprintf("shouldRetryAuthenticate(%v, %v)", tt.args.err, tt.args.p))
			assert.Equalf(t, tt.wantRetry, gotRetry, "shouldRetryAuthenticate(%v, %v)", tt.args.err, tt.args.p)
		})
	}
}

func Test_shouldRetryAuthenticate_cannotPrompt(t *testing.T) {
	// The mock has no expectations, so prompting fails the test.
	opts := &LoginOpts{Asker: NewMockTrackAsker(gomock.NewController(t))}

	retry, err := opts.shouldRetryAuthenticate(auth.ErrTimeout, newRegenerationPrompt(), false)
	assert.False(t, retry)
	require.ErrorIs(t, err, errCodeExpired)
	require.ErrorContains(t, err, noAccountHelp)
	require.ErrorContains(t, err, existingAccountHelp)

	retry, err = opts.shouldRetryAuthenticate(errors.New("random"), newRegenerationPrompt(), false)
	assert.False(t, retry)
	require.NoError(t, err)
}

func Test_canAnswerPrompts_agent(t *testing.T) {
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skipf("no pseudo-terminal available: %v", err)
	}
	defer ptmx.Close()
	defer tty.Close()

	t.Setenv("CLAUDECODE", "1")
	assert.False(t, canAnswerPrompts(tty))
}

func Test_loginOpts_LoginRun_authTypePromptError(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantHelp bool
	}{
		{name: "stdin closed", err: io.EOF, wantHelp: true},
		{name: "interrupted", err: errors.New("interrupt")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockAsker := NewMockTrackAsker(gomock.NewController(t))
			mockAsker.EXPECT().TrackAskOne(gomock.Any(), gomock.Any()).Return(tt.err).Times(1)
			opts := &LoginOpts{Asker: mockAsker}

			err := opts.LoginRun(t.Context())
			require.ErrorIs(t, err, tt.err)
			firstLine, help, _ := strings.Cut(err.Error(), "\n")
			assert.Equal(t, "failed to select authentication type: "+tt.err.Error(), firstLine)
			if tt.wantHelp {
				assert.Contains(t, help, noAccountHelp)
				assert.Contains(t, help, existingAccountHelp)
			} else {
				assert.Empty(t, help)
			}
		})
	}
}

func TestLoginOpts_setUpProfile_Success(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockConfig := NewMockLoginConfig(ctrl)
	mockAsker := NewMockTrackAsker(ctrl)
	mockStore := mocks.NewMockProjectOrgsLister(ctrl)

	buf := new(bytes.Buffer)
	opts := &LoginOpts{
		config: mockConfig,
		Asker:  mockAsker,
	}
	opts.OutWriter = buf
	opts.Store = mockStore

	opts.OrgID = ""
	opts.ProjectID = ""

	mockConfig.EXPECT().OrgID().Return("").Times(1)
	mockConfig.EXPECT().ProjectID().Return("").Times(1)

	orgsBody, err := json.Marshal(&admin.PaginatedOrganization{
		TotalCount: pointer.Get(1),
		Results: []admin.AtlasOrganization{
			{Id: pointer.Get(testOrgID), Name: "Org1"},
		},
	})
	require.NoError(t, err)

	mockExecutor := api.NewMockCommandExecutor(ctrl)
	mockExecutor.EXPECT().
		ExecuteCommand(gomock.Any(), gomock.Any()).
		Return(&api.CommandResponse{
			IsSuccess: true,
			HTTPCode:  http.StatusOK,
			Output:    io.NopCloser(bytes.NewReader(orgsBody)),
		}, nil).
		Times(1)
	opts.OrgExecutor = mockExecutor

	expectedProjects := &admin.PaginatedAtlasGroup{TotalCount: pointer.Get(1),
		Results: []admin.Group{
			{Id: pointer.Get(testProjectID), Name: "Project1"},
		},
	}
	mockStore.EXPECT().GetOrgProjects(testOrgID, gomock.Any()).Return(expectedProjects, nil).Times(1)
	mockAsker.EXPECT().
		TrackAsk(gomock.Any(), opts).
		DoAndReturn(func(_ []*survey.Question, answer any, _ ...survey.AskOpt) error {
			if o, ok := answer.(*LoginOpts); ok {
				o.Output = jsonOutputFormat
			}
			return nil
		})

	mockConfig.EXPECT().Save().Return(nil).Times(1)

	ctx := t.Context()
	require.NoError(t, opts.setUpProfile(ctx))
}

// programmaticLoginOpts sets no asker, so any prompt fails the test.
const (
	testOrgID     = "o1"
	testOrgID2    = "o2"
	testProjectID = "p1"
)

func programmaticLoginOpts(t *testing.T) (*LoginOpts, *MockLoginConfig, *mocks.MockProjectOrgsLister, *api.MockCommandExecutor) {
	t.Helper()

	ctrl := gomock.NewController(t)
	mockConfig := NewMockLoginConfig(ctrl)
	mockStore := mocks.NewMockProjectOrgsLister(ctrl)
	mockExecutor := api.NewMockCommandExecutor(ctrl)

	opts := &LoginOpts{
		config:           mockConfig,
		authTypeFromFlag: true,
	}
	opts.Output = "plaintext"
	opts.OutWriter = new(bytes.Buffer)
	opts.Store = mockStore
	opts.OrgExecutor = mockExecutor

	return opts, mockConfig, mockStore, mockExecutor
}

func orgsResponse(t *testing.T, mockExecutor *api.MockCommandExecutor, orgs ...admin.AtlasOrganization) {
	t.Helper()

	body, err := json.Marshal(&admin.PaginatedOrganization{
		TotalCount: pointer.Get(len(orgs)),
		Results:    orgs,
	})
	require.NoError(t, err)

	mockExecutor.EXPECT().
		ExecuteCommand(gomock.Any(), gomock.Any()).
		Return(&api.CommandResponse{
			IsSuccess: true,
			HTTPCode:  http.StatusOK,
			Output:    io.NopCloser(bytes.NewReader(body)),
		}, nil).
		Times(1)
}

func apiError(status int) error {
	err := &admin.GenericOpenAPIError{}
	err.SetModel(admin.ApiError{Error: status})
	return err
}

func projectsResponse(mockStore *mocks.MockProjectOrgsLister, projects ...admin.Group) {
	expected := &admin.PaginatedAtlasGroup{
		TotalCount: pointer.Get(len(projects)),
		Results:    projects,
	}
	mockStore.EXPECT().GetOrgProjects(gomock.Any(), gomock.Any()).Return(expected, nil).Times(1)
}

func TestLoginOpts_setUpProfile_Programmatic_NoFlags_MultipleOrgs(t *testing.T) {
	opts, mockConfig, mockStore, mockExecutor := programmaticLoginOpts(t)

	orgsResponse(t, mockExecutor,
		admin.AtlasOrganization{Id: pointer.Get(testOrgID)},
		admin.AtlasOrganization{Id: pointer.Get(testOrgID2)},
	)
	mockConfig.EXPECT().OrgID().Return("").Times(1)
	mockConfig.EXPECT().SetOrgID("").Times(1)
	mockStore.EXPECT().Projects(gomock.Any()).Return(&admin.PaginatedAtlasGroup{
		TotalCount: pointer.Get(2),
		Results: []admin.Group{
			{Id: pointer.Get("p1")},
			{Id: pointer.Get("p2")},
		},
	}, nil).Times(1)
	mockConfig.EXPECT().ProjectID().Return("").Times(1)
	mockConfig.EXPECT().SetProjectID("").Times(1)
	mockConfig.EXPECT().Save().Return(nil).Times(1)
	mockConfig.EXPECT().OrgID().Return("").Times(1)
	mockConfig.EXPECT().ProjectID().Return("").Times(1)

	require.NoError(t, opts.setUpProfile(t.Context()))
	assert.Empty(t, opts.OrgID)
	assert.Empty(t, opts.ProjectID)
	assert.Contains(t, opts.OutWriter.(*bytes.Buffer).String(), "No default organization set")
	assert.Contains(t, opts.OutWriter.(*bytes.Buffer).String(), "No default project set")
}

func TestLoginOpts_setUpProfile_Programmatic_NoFlags_SingleOrgAndProject(t *testing.T) {
	opts, mockConfig, mockStore, mockExecutor := programmaticLoginOpts(t)

	orgsResponse(t, mockExecutor, admin.AtlasOrganization{Id: pointer.Get(testOrgID)})
	mockConfig.EXPECT().OrgID().Return("").Times(1)
	mockConfig.EXPECT().SetOrgID("").Times(1)
	projectsResponse(mockStore, admin.Group{Id: pointer.Get(testProjectID)})
	mockConfig.EXPECT().ProjectID().Return("").Times(1)
	mockConfig.EXPECT().SetProjectID("").Times(1)
	mockConfig.EXPECT().Save().Return(nil).Times(1)
	mockConfig.EXPECT().OrgID().Return(testOrgID).Times(1)
	mockConfig.EXPECT().ProjectID().Return(testProjectID).Times(1)

	require.NoError(t, opts.setUpProfile(t.Context()))
	assert.Equal(t, testOrgID, opts.OrgID)
	assert.Equal(t, testProjectID, opts.ProjectID)
	assert.NotContains(t, opts.OutWriter.(*bytes.Buffer).String(), "No default")
}

func TestLoginOpts_setUpProfile_Programmatic_KeptProfileOrgNoHint(t *testing.T) {
	opts, mockConfig, mockStore, mockExecutor := programmaticLoginOpts(t)

	orgsResponse(t, mockExecutor,
		admin.AtlasOrganization{Id: pointer.Get(testOrgID)},
		admin.AtlasOrganization{Id: pointer.Get(testOrgID2)},
	)
	mockConfig.EXPECT().OrgID().Return(testOrgID).Times(2)
	mockStore.EXPECT().Organization(testOrgID).Return(&admin.AtlasOrganization{Id: pointer.Get(testOrgID)}, nil).Times(1)
	mockConfig.EXPECT().ProjectID().Return(testProjectID).Times(2)
	mockStore.EXPECT().Project(testProjectID).Return(&admin.Group{Id: pointer.Get(testProjectID), OrgId: testOrgID}, nil).Times(1)
	mockConfig.EXPECT().Save().Return(nil).Times(1)

	require.NoError(t, opts.setUpProfile(t.Context()))
	assert.NotContains(t, opts.OutWriter.(*bytes.Buffer).String(), "No default")
}

func TestLoginOpts_setUpProfile_Programmatic_KeptProjectOrgMismatchErrors(t *testing.T) {
	opts, mockConfig, mockStore, mockExecutor := programmaticLoginOpts(t)
	opts.orgIDFlag = testOrgID

	orgsResponse(t, mockExecutor, admin.AtlasOrganization{Id: pointer.Get(testOrgID)})
	mockStore.EXPECT().Organization(testOrgID).Return(&admin.AtlasOrganization{Id: pointer.Get(testOrgID)}, nil).Times(1)
	mockConfig.EXPECT().ProjectID().Return(testProjectID).Times(1)
	mockStore.EXPECT().Project(testProjectID).Return(&admin.Group{Id: pointer.Get(testProjectID), OrgId: testOrgID2}, nil).Times(1)

	err := opts.setUpProfile(t.Context())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "belongs to organization")
}

func TestLoginOpts_setUpProfile_Programmatic_StaleProjectFromOtherOrgReResolved(t *testing.T) {
	opts, mockConfig, mockStore, mockExecutor := programmaticLoginOpts(t)

	orgsResponse(t, mockExecutor, admin.AtlasOrganization{Id: pointer.Get(testOrgID)})
	mockConfig.EXPECT().OrgID().Return(testOrgID).Times(2)
	mockStore.EXPECT().Organization(testOrgID).Return(&admin.AtlasOrganization{Id: pointer.Get(testOrgID)}, nil).Times(1)
	mockConfig.EXPECT().ProjectID().Return(testProjectID).Times(2)
	mockStore.EXPECT().Project(testProjectID).Return(&admin.Group{Id: pointer.Get(testProjectID), OrgId: testOrgID2}, nil).Times(1)
	mockConfig.EXPECT().SetProjectID("").Times(1)
	projectsResponse(mockStore, admin.Group{Id: pointer.Get("p2")})
	mockConfig.EXPECT().Save().Return(nil).Times(1)

	require.NoError(t, opts.setUpProfile(t.Context()))
	assert.Equal(t, "p2", opts.ProjectID)
}

func TestLoginOpts_setUpProfile_Programmatic_StaleProfileOrgCleared(t *testing.T) {
	opts, mockConfig, mockStore, mockExecutor := programmaticLoginOpts(t)

	orgsResponse(t, mockExecutor, admin.AtlasOrganization{Id: pointer.Get(testOrgID)})
	mockConfig.EXPECT().OrgID().Return(testOrgID2).Times(1)
	mockStore.EXPECT().Organization(testOrgID2).Return(nil, apiError(http.StatusNotFound)).Times(1)
	mockConfig.EXPECT().SetOrgID("").Times(1)
	mockConfig.EXPECT().ProjectID().Return("").Times(1)
	mockConfig.EXPECT().SetProjectID("").Times(1)
	projectsResponse(mockStore, admin.Group{Id: pointer.Get(testProjectID)})
	mockConfig.EXPECT().Save().Return(nil).Times(1)
	mockConfig.EXPECT().OrgID().Return(testOrgID).Times(1)
	mockConfig.EXPECT().ProjectID().Return(testProjectID).Times(1)

	require.NoError(t, opts.setUpProfile(t.Context()))
	assert.Equal(t, testOrgID, opts.OrgID)
}

func TestLoginOpts_setUpProfile_Interactive_FlagsSkipPickers(t *testing.T) {
	opts, mockConfig, mockStore, _ := programmaticLoginOpts(t)
	opts.authTypeFromFlag = false
	opts.orgIDFlag = testOrgID
	opts.projectIDFlag = testProjectID

	// No executor expectations: the org list (credential check and picker) must not run.
	mockStore.EXPECT().Organization(testOrgID).Return(&admin.AtlasOrganization{Id: pointer.Get(testOrgID)}, nil).Times(1)
	mockStore.EXPECT().Project(testProjectID).Return(&admin.Group{Id: pointer.Get(testProjectID), OrgId: testOrgID}, nil).Times(1)
	mockConfig.EXPECT().Save().Return(nil).Times(1)

	require.NoError(t, opts.setUpProfile(t.Context()))
	assert.Equal(t, testOrgID, opts.OrgID)
	assert.Equal(t, testProjectID, opts.ProjectID)
	assert.NotContains(t, opts.OutWriter.(*bytes.Buffer).String(), "No default")
}

func TestLoginOpts_setUpProfile_Programmatic_OrgFlagAccessible(t *testing.T) {
	opts, mockConfig, mockStore, mockExecutor := programmaticLoginOpts(t)
	opts.orgIDFlag = testOrgID

	orgsResponse(t, mockExecutor, admin.AtlasOrganization{Id: pointer.Get(testOrgID)})
	mockStore.EXPECT().Organization(testOrgID).Return(&admin.AtlasOrganization{Id: pointer.Get(testOrgID)}, nil).Times(1)
	mockConfig.EXPECT().ProjectID().Return("").Times(1)
	mockConfig.EXPECT().SetProjectID("").Times(1)
	projectsResponse(mockStore, admin.Group{Id: pointer.Get(testProjectID)})
	mockConfig.EXPECT().Save().Return(nil).Times(1)
	mockConfig.EXPECT().OrgID().Return(testOrgID).Times(1)
	mockConfig.EXPECT().ProjectID().Return(testProjectID).Times(1)

	require.NoError(t, opts.setUpProfile(t.Context()))
	assert.Equal(t, testOrgID, opts.OrgID)
}

func TestLoginOpts_setUpProfile_Programmatic_OrgFlagInaccessible(t *testing.T) {
	opts, _, mockStore, mockExecutor := programmaticLoginOpts(t)
	opts.orgIDFlag = testOrgID

	orgsResponse(t, mockExecutor, admin.AtlasOrganization{Id: pointer.Get(testOrgID)})
	mockStore.EXPECT().Organization(testOrgID).Return(nil, apiError(http.StatusNotFound)).Times(1)

	err := opts.setUpProfile(t.Context())
	require.ErrorIs(t, err, ErrOrgIDNotFound)
}

func TestLoginOpts_setUpProfile_Programmatic_OrgFlagServerError(t *testing.T) {
	opts, _, mockStore, mockExecutor := programmaticLoginOpts(t)
	opts.orgIDFlag = testOrgID

	serverErr := apiError(http.StatusInternalServerError)
	orgsResponse(t, mockExecutor, admin.AtlasOrganization{Id: pointer.Get(testOrgID)})
	mockStore.EXPECT().Organization(testOrgID).Return(nil, serverErr).Times(1)

	err := opts.setUpProfile(t.Context())
	require.ErrorIs(t, err, serverErr)
	require.NotErrorIs(t, err, ErrOrgIDNotFound)
}

func TestLoginOpts_setUpProfile_Programmatic_ProjectFlagDerivesOrg(t *testing.T) {
	opts, mockConfig, mockStore, mockExecutor := programmaticLoginOpts(t)
	opts.projectIDFlag = testProjectID

	orgsResponse(t, mockExecutor,
		admin.AtlasOrganization{Id: pointer.Get(testOrgID)},
		admin.AtlasOrganization{Id: pointer.Get(testOrgID2)},
	)
	mockConfig.EXPECT().OrgID().Return("").Times(1)
	mockConfig.EXPECT().SetOrgID("").Times(1)
	mockStore.EXPECT().Project(testProjectID).Return(&admin.Group{Id: pointer.Get(testProjectID), OrgId: testOrgID2}, nil).Times(1)
	mockConfig.EXPECT().Save().Return(nil).Times(1)
	mockConfig.EXPECT().OrgID().Return(testOrgID2).Times(1)
	mockConfig.EXPECT().ProjectID().Return(testProjectID).Times(1)
	t.Cleanup(func() {
		config.SetOrgID("")
		config.SetProjectID("")
	})

	require.NoError(t, opts.setUpProfile(t.Context()))
	assert.Equal(t, testOrgID2, config.OrgID())
	assert.Equal(t, testProjectID, config.ProjectID())
}

func TestLoginOpts_setUpProfile_Programmatic_ProjectFlagOrgMismatch(t *testing.T) {
	opts, _, mockStore, mockExecutor := programmaticLoginOpts(t)
	opts.orgIDFlag = testOrgID
	opts.projectIDFlag = testProjectID

	orgsResponse(t, mockExecutor, admin.AtlasOrganization{Id: pointer.Get(testOrgID)})
	mockStore.EXPECT().Organization(testOrgID).Return(&admin.AtlasOrganization{Id: pointer.Get(testOrgID)}, nil).Times(1)
	mockStore.EXPECT().Project(testProjectID).Return(&admin.Group{Id: pointer.Get(testProjectID), OrgId: testOrgID2}, nil).Times(1)

	err := opts.setUpProfile(t.Context())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "belongs to organization")
}

func TestLoginOpts_setUpProfile_Programmatic_Unauthorized(t *testing.T) {
	opts, _, _, mockExecutor := programmaticLoginOpts(t)

	mockExecutor.EXPECT().
		ExecuteCommand(gomock.Any(), gomock.Any()).
		Return(&api.CommandResponse{
			IsSuccess: false,
			HTTPCode:  http.StatusUnauthorized,
			Output:    io.NopCloser(strings.NewReader(`{"error":401}`)),
		}, nil).
		Times(1)

	err := opts.setUpProfile(t.Context())
	require.ErrorIs(t, err, commonerrors.ErrUnauthorized)
}

func TestLoginOpts_setUpProfile_Programmatic_InvalidClient(t *testing.T) {
	opts, _, _, mockExecutor := programmaticLoginOpts(t)

	mockExecutor.EXPECT().
		ExecuteCommand(gomock.Any(), gomock.Any()).
		Return(nil, errors.Join(api.ErrFailedToConvertToHTTPRequest,
			&url.Error{Op: "Post", Err: &oauth2.RetrieveError{ErrorCode: "invalid_client"}})).
		Times(1)

	err := opts.setUpProfile(t.Context())
	require.ErrorIs(t, err, commonerrors.ErrUnauthorized)
}

func Test_newLoginAuthServer(t *testing.T) {
	tests := []struct {
		name          string
		service       string
		opsManagerURL string
		envIssuer     string
		want          string
		wantErr       bool
	}{
		{name: "prod", service: config.CloudService, opsManagerURL: "https://cloud.mongodb.com/", want: "https://authorize.mongodb.com"},
		{name: "dev", service: config.CloudService, opsManagerURL: "https://cloud-dev.mongodb.com/", want: "https://authorize-dev.mongodb.com"},
		{name: "qa", service: config.CloudService, opsManagerURL: "https://cloud-qa.mongodb.com/", want: "https://authorize-qa.mongodb.com"},
		{name: "stage", service: config.CloudService, opsManagerURL: "https://cloud-stage.mongodb.com/", want: "https://authorize-stage.mongodb.com"},
		{name: "gov", service: config.CloudGovService, opsManagerURL: "https://cloud.mongodbgov.com/", want: "https://authorize.mongodbgov.com"},
		{name: "gov-qa", service: config.CloudGovService, opsManagerURL: "https://cloud-qa.mongodbgov.com/", want: "https://authorize-qa.mongodbgov.com"},
		{name: "gov-dev", service: config.CloudGovService, opsManagerURL: "https://cloud-dev.mongodbgov.com/", want: "https://authorize-dev.mongodbgov.com"},
		{name: "env var overrides ops_manager_url", service: config.CloudService, opsManagerURL: "https://cloud-dev.mongodb.com/", envIssuer: "https://authorize-qa.mongodb.com", want: "https://authorize-qa.mongodb.com"},
		{name: "env var with non-cloud host", service: config.CloudService, opsManagerURL: "https://atlas.example.com/", envIssuer: "https://authorize-qa.mongodb.com", want: "https://authorize-qa.mongodb.com"},
		{name: "non-cloud host", service: config.CloudService, opsManagerURL: "https://atlas.example.com/", wantErr: true},
		{name: "cloud prefix without separator", service: config.CloudService, opsManagerURL: "https://cloudy.example.com/", wantErr: true},
		{name: "no scheme", service: config.CloudService, opsManagerURL: "cloud-dev.mongodb.com", wantErr: true},
		{name: "empty ops_manager_url prod", service: config.CloudService, want: "https://authorize.mongodb.com"},
		{name: "empty ops_manager_url gov", service: config.CloudGovService, want: "https://authorize.mongodbgov.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MONGODB_ATLAS_AUTH_SERVER_URL", tt.envIssuer)
			authServer, err := newLoginAuthServer(tt.service, tt.opsManagerURL)
			if tt.wantErr {
				require.ErrorContains(t, err, "MONGODB_ATLAS_AUTH_SERVER_URL")
				return
			}
			require.NoError(t, err)
			cfg, err := transport.FlowForAuthServer(authServer, http.DefaultClient, "test")
			require.NoError(t, err)
			assert.Equal(t, tt.want, cfg.AuthServerURL.String())
		})
	}
}

func Test_loginOpts_authCodeFlow_ignoresStoredIssuer(t *testing.T) {
	t.Setenv("MONGODB_ATLAS_AUTH_SERVER_URL", "")
	ctrl := gomock.NewController(t)
	mockConfig := NewMockLoginConfig(ctrl)
	mockConfig.EXPECT().Service().Return(config.CloudService).AnyTimes()
	mockConfig.EXPECT().OpsManagerURL().Return("https://cloud-dev.mongodb.com/").AnyTimes()
	mockConfig.EXPECT().AuthServerIssuer().Return("https://authorize.mongodb.com").AnyTimes()
	mockConfig.EXPECT().AuthServerMetadata().Return(nil).AnyTimes()
	opts := &LoginOpts{config: mockConfig}

	// A cancelled context stops discovery before any request is sent.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.Error(t, opts.authCodeFlow(ctx, nil))

	flow, ok := opts.authCode.(authCodeConfig)
	require.True(t, ok)
	assert.Equal(t, "https://authorize-dev.mongodb.com", flow.cfg.AuthServerURL.String())
}

func Test_loginOpts_authCodeFlow_nonCloudHost(t *testing.T) {
	t.Setenv("MONGODB_ATLAS_AUTH_SERVER_URL", "")
	ctrl := gomock.NewController(t)
	mockConfig := NewMockLoginConfig(ctrl)
	mockConfig.EXPECT().Service().Return(config.CloudService).AnyTimes()
	mockConfig.EXPECT().OpsManagerURL().Return("https://atlas.example.com/").AnyTimes()
	opts := &LoginOpts{config: mockConfig}

	require.ErrorContains(t, opts.authCodeFlow(t.Context(), nil), "MONGODB_ATLAS_AUTH_SERVER_URL")
	assert.Nil(t, opts.authCode)
}

func Test_loginOpts_LoginPreRun_UserAccountRefresh(t *testing.T) {
	tests := []struct {
		name       string
		refreshErr error
		wantErr    bool
	}{
		{name: "refreshed"},
		{name: "credentials cleared", refreshErr: fmt.Errorf("refresh: %w", transport.ErrNotLoggedIn)},
		{name: "other failure", refreshErr: errors.New("network down"), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			previous := config.Default()
			profile := config.NewProfile("test-profile", config.NewInMemoryStore())
			profile.SetAuthType(config.UserAccount)
			profile.SetAccessToken(testAccessTokenWithExpiry(time.Now().Add(-time.Hour)))
			profile.SetRefreshToken("refresh-token")
			config.SetDefaultProfile(profile)
			t.Cleanup(func() { config.SetDefaultProfile(previous) })

			ctrl := gomock.NewController(t)
			mockConfig := NewMockLoginConfig(ctrl)
			opts := &LoginOpts{config: mockConfig}
			opts.WithFlow(mocks.NewMockRefresher(ctrl))
			opts.WithUserAccountRefresher(func(context.Context, *config.Profile) error { return tt.refreshErr })
			if tt.refreshErr != nil {
				mockConfig.EXPECT().SetAccessToken("").Times(1)
			}

			err := opts.LoginPreRun(t.Context())()
			if tt.wantErr {
				require.ErrorIs(t, err, tt.refreshErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

type savedProfileStub map[string]string

func (s savedProfileStub) GetProfileValue(_ string, property string) any {
	if v, ok := s[property]; ok {
		return v
	}
	return nil
}

func savedProfileWith(values map[string]string) func() (validate.ProfileValueGetter, error) {
	return func() (validate.ProfileValueGetter, error) { return savedProfileStub(values), nil }
}

func Test_loginOpts_checkNoOtherCredentials_storeError(t *testing.T) {
	opts := &LoginOpts{savedProfile: func() (validate.ProfileValueGetter, error) { return nil, errors.New("boom") }}
	require.ErrorContains(t, opts.checkNoOtherCredentials(config.UserAccount), "boom")
}

func Test_loginOpts_LoginRun_OtherCredentialsBlocksBeforeFlow(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockConfig := NewMockLoginConfig(ctrl)
	mockFlow := mocks.NewMockRefresher(ctrl)

	opts := &LoginOpts{
		config:   mockConfig,
		authType: userAccountAuth,
		savedProfile: savedProfileWith(map[string]string{
			config.ClientIDField:     "mdb_sa_id_1",
			config.ClientSecretField: "secret",
		}),
	}
	opts.Output = jsonOutputFormat
	opts.WithFlow(mockFlow)

	// No config writes and no device code request expected.
	require.ErrorIs(t, opts.LoginRun(t.Context()), validate.ErrAlreadyAuthenticatedSA)
}

func TestAuthBuilders_helpPointsToEphemeralClusters(t *testing.T) {
	for _, cmd := range []*cobra.Command{LoginBuilder(), RegisterBuilder()} {
		t.Run(cmd.Name(), func(t *testing.T) {
			buf := new(bytes.Buffer)
			cmd.SetOut(buf)
			require.NoError(t, cmd.Help())

			assert.Contains(t, buf.String(), "atlas api ephemeralClusters createEphemeralCluster")
			assert.Contains(t, cmd.Flags().Lookup("noBrowser").Usage, "same device")
		})
	}
}

func TestLoginBuilder_credentialFlagsDoNotRequireOutput(t *testing.T) {
	cmd := LoginBuilder()

	for _, name := range []string{flag.ClientID, flag.ClientSecret, flag.PublicAPIKey, flag.PrivateAPIKey} {
		assert.NotContains(t, cmd.Flags().Lookup(name).Usage, "--"+flag.Output, name)
	}
}
