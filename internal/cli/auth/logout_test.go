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
	"errors"
	"os"
	"testing"

	"github.com/mongodb/atlas-cli-core/config"
	"github.com/mongodb/atlas-cli-core/mocks"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/cli"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/log"
	"github.com/stretchr/testify/require"
	atlasv2 "go.mongodb.org/atlas-sdk/v20250312029/admin"
	"go.uber.org/mock/gomock"
)

func Test_logoutOpts_Run_UserAccountLegacy(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockFlow := NewMockRevoker(ctrl)
	mockConfig := NewMockConfigDeleter(ctrl)

	buf := new(bytes.Buffer)

	opts := logoutOpts{
		OutWriter: buf,
		config:    mockConfig,
		flow:      mockFlow,
		DeleteOpts: &cli.DeleteOpts{
			Confirm: true,
		},
	}
	ctx := t.Context()

	mockConfig.
		EXPECT().
		AuthType().
		Return(config.UserAccountLegacy).
		Times(1)
	mockConfig.
		EXPECT().
		RefreshToken().
		Return("refresh").
		Times(1)

	mockFlow.
		EXPECT().
		RevokeToken(ctx, "refresh", "refresh_token").
		Return(nil, nil).
		Times(1)

	mockConfigCleanUp(mockConfig)
	mockProjectAndOrgCleanUp(mockConfig)

	mockConfig.
		EXPECT().
		Delete().
		Return(nil).
		Times(1)
	require.NoError(t, opts.Run(ctx))
}

func Test_logoutOpts_Run_UserAccount(t *testing.T) {
	tests := []struct {
		name      string
		revokeErr error
	}{
		{name: "revoked"},
		{name: "revocation fails", revokeErr: errors.New("revocation failed")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockFlow := NewMockRevoker(ctrl)
			mockConfig := NewMockConfigDeleter(ctrl)

			revoked := 0
			opts := logoutOpts{
				OutWriter: new(bytes.Buffer),
				config:    mockConfig,
				flow:      mockFlow,
				DeleteOpts: &cli.DeleteOpts{
					Confirm: true,
				},
				revokeUserAccountToken: func() error {
					revoked++
					return tt.revokeErr
				},
			}

			mockConfig.
				EXPECT().
				AuthType().
				Return(config.UserAccount).
				Times(1)
			// The device-flow revoker must not receive Authorization Code tokens.
			mockFlow.
				EXPECT().
				RevokeToken(gomock.Any(), gomock.Any(), gomock.Any()).
				Times(0)

			mockConfigCleanUp(mockConfig)
			mockProjectAndOrgCleanUp(mockConfig)

			mockConfig.
				EXPECT().
				Delete().
				Return(nil).
				Times(1)
			require.NoError(t, opts.Run(t.Context()))
			require.Equal(t, 1, revoked)
		})
	}
}

func TestLogoutBuilder_PreRunE_InitsFlowForOAuthAuthTypes(t *testing.T) {
	for _, authType := range []config.AuthMechanism{config.UserAccount, config.UserAccountLegacy, config.ServiceAccount} {
		t.Run(string(authType), func(t *testing.T) {
			store := config.NewInMemoryStore()
			profile := config.NewProfile("test-profile", store)
			profile.SetAuthType(authType)

			opts := &logoutOpts{DeleteOpts: cli.NewDeleteOpts("", "")}
			cmd := newLogoutBuilder(opts)
			cmd.SetContext(config.WithProfile(t.Context(), profile))
			require.NoError(t, cmd.PreRunE(cmd, []string{}))
			require.NotNil(t, opts.flow)
			require.NotNil(t, opts.revokeUserAccountToken)
			require.NotNil(t, opts.revokeServiceAccountToken)
		})
	}
}

func Test_logoutOpts_Run_APIKeys(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockFlow := NewMockRevoker(ctrl)
	mockConfig := NewMockConfigDeleter(ctrl)

	buf := new(bytes.Buffer)

	opts := logoutOpts{
		OutWriter: buf,
		config:    mockConfig,
		flow:      mockFlow,
		DeleteOpts: &cli.DeleteOpts{
			Confirm: true,
		},
	}
	ctx := t.Context()
	mockConfig.
		EXPECT().
		AuthType().
		Return(config.APIKeys).
		Times(1)

	mockConfigCleanUp(mockConfig)
	mockProjectAndOrgCleanUp(mockConfig)

	mockConfig.
		EXPECT().
		Delete().
		Return(nil).
		Times(1)
	require.NoError(t, opts.Run(ctx))
}

func Test_logoutOpts_Run_ServiceAccount(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockFlow := NewMockRevoker(ctrl)
	mockConfig := NewMockConfigDeleter(ctrl)

	buf := new(bytes.Buffer)

	opts := logoutOpts{
		OutWriter: buf,
		config:    mockConfig,
		flow:      mockFlow,
		DeleteOpts: &cli.DeleteOpts{
			Confirm: true,
		},
		revokeServiceAccountToken: func() error {
			return nil
		},
	}
	ctx := t.Context()
	mockConfig.
		EXPECT().
		AuthType().
		Return(config.ServiceAccount).
		Times(1)

	mockConfigCleanUp(mockConfig)
	mockProjectAndOrgCleanUp(mockConfig)
	mockConfig.
		EXPECT().
		Delete().
		Return(nil).
		Times(1)

	require.NoError(t, opts.Run(ctx))
}

func Test_logoutOpts_Run_Keep_UserAccountLegacy(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockFlow := NewMockRevoker(ctrl)
	mockConfig := NewMockConfigDeleter(ctrl)

	buf := new(bytes.Buffer)

	opts := logoutOpts{
		OutWriter: buf,
		config:    mockConfig,
		flow:      mockFlow,
		DeleteOpts: &cli.DeleteOpts{
			Confirm: true,
		},
		keepConfig: true,
	}
	ctx := t.Context()
	mockConfig.
		EXPECT().
		AuthType().
		Return(config.UserAccountLegacy).
		Times(1)
	mockConfig.
		EXPECT().
		RefreshToken().
		Return("refresh").
		Times(1)

	mockFlow.
		EXPECT().
		RevokeToken(ctx, "refresh", "refresh_token").
		Return(nil, nil).
		Times(1)

	mockConfigCleanUp(mockConfig)
	mockProjectAndOrgCleanUp(mockConfig)

	require.NoError(t, opts.Run(ctx))
}

func Test_logoutOpts_Run_Keep_APIKeys(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockFlow := NewMockRevoker(ctrl)
	mockConfig := NewMockConfigDeleter(ctrl)

	buf := new(bytes.Buffer)

	opts := logoutOpts{
		OutWriter: buf,
		config:    mockConfig,
		flow:      mockFlow,
		DeleteOpts: &cli.DeleteOpts{
			Confirm: true,
		},
		keepConfig: true,
	}
	ctx := t.Context()
	mockConfig.
		EXPECT().
		AuthType().
		Return(config.APIKeys).
		Times(1)

	mockConfigCleanUp(mockConfig)
	mockProjectAndOrgCleanUp(mockConfig)

	require.NoError(t, opts.Run(ctx))
}

func Test_logoutOpts_Run_Keep_ServiceAccount(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockFlow := NewMockRevoker(ctrl)
	mockConfig := NewMockConfigDeleter(ctrl)

	buf := new(bytes.Buffer)

	opts := logoutOpts{
		OutWriter: buf,
		config:    mockConfig,
		flow:      mockFlow,
		DeleteOpts: &cli.DeleteOpts{
			Confirm: true,
		},
		keepConfig: true,
		revokeServiceAccountToken: func() error {
			return nil
		},
	}
	ctx := t.Context()
	mockConfig.
		EXPECT().
		AuthType().
		Return(config.ServiceAccount).
		Times(1)

	mockConfigCleanUp(mockConfig)
	mockProjectAndOrgCleanUp(mockConfig)

	require.NoError(t, opts.Run(ctx))
}

func Test_logoutOpts_Run_NoAuth(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockFlow := NewMockRevoker(ctrl)
	mockConfig := NewMockConfigDeleter(ctrl)

	buf := new(bytes.Buffer)

	opts := logoutOpts{
		OutWriter: buf,
		config:    mockConfig,
		flow:      mockFlow,
		DeleteOpts: &cli.DeleteOpts{
			Confirm: true,
		},
		keepConfig: false,
	}
	ctx := t.Context()
	mockConfig.
		EXPECT().
		AuthType().
		Return(config.NoAuth).
		Times(1)

	mockConfigCleanUp(mockConfig)
	mockProjectAndOrgCleanUp(mockConfig)

	mockConfig.
		EXPECT().
		Delete().
		Return(nil).
		Times(1)

	require.NoError(t, opts.Run(ctx))
}

func mockConfigCleanUp(mockConfig *MockConfigDeleter) {
	mockConfig.
		EXPECT().
		SetRefreshToken("").
		Times(1)
	mockConfig.
		EXPECT().
		SetAccessToken("").
		Times(1)
	mockConfig.
		EXPECT().
		SetClientID("").
		Times(1)
	mockConfig.
		EXPECT().
		SetClientSecret("").
		Times(1)
	mockConfig.
		EXPECT().
		SetPublicAPIKey("").
		Times(1)
	mockConfig.
		EXPECT().
		SetPrivateAPIKey("").
		Times(1)
	mockConfig.
		EXPECT().
		SetTokenExpiry("").
		Times(1)
	mockConfig.
		EXPECT().
		SetAuthServerIssuer("").
		Times(1)
	mockConfig.
		EXPECT().
		SetAuthServerMetadata(nil).
		Times(1)

	mockConfig.
		EXPECT().
		Save().
		Return(nil).
		Times(1)
}

func mockProjectAndOrgCleanUp(mockConfig *MockConfigDeleter) {
	mockConfig.
		EXPECT().
		SetProjectID("").
		Times(1)
	mockConfig.
		EXPECT().
		SetOrgID("").
		Times(1)
}

func TestLogoutBuilder_PreRunE_DefaultConfig(t *testing.T) {
	cmd := LogoutBuilder()

	// Test that PreRunE uses config.Default() when no profile in context
	err := cmd.PreRunE(cmd, []string{})

	// Should not error - just sets up the default config
	require.NoError(t, err)
}

func TestLogoutBuilder_PreRunE_ProfileFromContext(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockStore := mocks.NewMockStore(ctrl)

	// Create a test profile
	testProfile := config.NewProfile("test-profile", mockStore)

	cmd := LogoutBuilder()

	// Add profile to context and execute the command with that context
	ctx := config.WithProfile(t.Context(), testProfile)
	cmd.SetContext(ctx)

	mockStore.EXPECT().
		GetHierarchicalValue("test-profile", gomock.Any()).
		Return("").
		AnyTimes()
	mockStore.EXPECT().
		GetProfileNames().
		Return([]string{"test-profile"}).
		AnyTimes()

	warnings := captureWarnings(t)

	require.NoError(t, cmd.PreRunE(cmd, []string{}))
	require.Empty(t, warnings.String())
}

func TestLogoutBuilder_PreRunE_ProfileDoesNotExist(t *testing.T) {
	tests := []struct {
		name     string
		profiles []string
	}{
		{name: "other profiles exist", profiles: []string{"other"}},
		{name: "no profiles exist", profiles: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockStore := mocks.NewMockStore(ctrl)

			testProfile := config.NewProfile("missing", mockStore)

			cmd := LogoutBuilder()
			cmd.SetContext(config.WithProfile(t.Context(), testProfile))

			mockStore.EXPECT().
				GetProfileNames().
				Return(tt.profiles).
				AnyTimes()
			// PreRunE reads the auth type before RunE reaches the existence check.
			mockStore.EXPECT().
				GetHierarchicalValue("missing", gomock.Any()).
				Return("").
				AnyTimes()

			warnings := captureWarnings(t)

			require.NoError(t, cmd.PreRunE(cmd, []string{}))
			require.NoError(t, cmd.RunE(cmd, []string{}))
			require.Contains(t, warnings.String(), `profile "missing" does not exist, nothing to log out`)
		})
	}
}

func captureWarnings(t *testing.T) *bytes.Buffer {
	t.Helper()
	buf := new(bytes.Buffer)
	log.SetWriter(buf)
	t.Cleanup(func() { log.SetWriter(os.Stderr) })
	return buf
}

func Test_logoutOpts_confirmationMessage_UserAccount(t *testing.T) {
	const unnamed = "Are you sure you want to log out of profile %s?"
	tests := []struct {
		name     string
		authType config.AuthMechanism
		user     *atlasv2.CurrentUserResponse
		userErr  error
		want     string
	}{
		{
			name:     "names the user",
			authType: config.UserAccount,
			user:     atlasv2.NewCurrentUserResponse("sub", "user-id", "user@example.com"),
			want:     "Are you sure you want to log out of profile %s with user account user@example.com?",
		},
		{
			name:     "names the legacy user",
			authType: config.UserAccountLegacy,
			user:     atlasv2.NewCurrentUserResponse("sub", "user-id", "user@example.com"),
			want:     "Are you sure you want to log out of profile %s with user account user@example.com?",
		},
		{
			name:     "omits the name when the API fails",
			authType: config.UserAccount,
			userErr:  errors.New("unauthorized"),
			want:     unnamed,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockConfig := NewMockConfigDeleter(ctrl)
			mockConfig.EXPECT().AuthType().Return(tt.authType).AnyTimes()
			mockConfig.EXPECT().RefreshToken().Return("refresh-token").AnyTimes()
			mockStore := NewMockCurrentUserDescriber(ctrl)
			mockStore.EXPECT().CurrentUser().Return(tt.user, tt.userErr).Times(1)
			opts := &logoutOpts{DeleteOpts: &cli.DeleteOpts{}, config: mockConfig, store: mockStore}

			got, err := opts.confirmationMessage()
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}

	t.Run("does not call the API without a store", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockConfig := NewMockConfigDeleter(ctrl)
		mockConfig.EXPECT().AuthType().Return(config.UserAccount).AnyTimes()
		mockConfig.EXPECT().RefreshToken().Return("refresh-token").AnyTimes()
		opts := &logoutOpts{DeleteOpts: &cli.DeleteOpts{}, config: mockConfig}

		got, err := opts.confirmationMessage()
		require.NoError(t, err)
		require.Equal(t, unnamed, got)
	})

	t.Run("does not call the API when confirmed", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockConfig := NewMockConfigDeleter(ctrl)
		mockConfig.EXPECT().AuthType().Return(config.UserAccount).AnyTimes()
		mockConfig.EXPECT().RefreshToken().Return("refresh-token").AnyTimes()
		opts := &logoutOpts{
			DeleteOpts: &cli.DeleteOpts{Confirm: true},
			config:     mockConfig,
			store:      NewMockCurrentUserDescriber(ctrl),
		}

		got, err := opts.confirmationMessage()
		require.NoError(t, err)
		require.Equal(t, unnamed, got)
	})

	t.Run("requires a refresh token", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockConfig := NewMockConfigDeleter(ctrl)
		mockConfig.EXPECT().AuthType().Return(config.UserAccountLegacy).AnyTimes()
		mockConfig.EXPECT().RefreshToken().Return("").AnyTimes()
		opts := &logoutOpts{
			DeleteOpts: &cli.DeleteOpts{},
			config:     mockConfig,
			store:      NewMockCurrentUserDescriber(ctrl),
		}

		_, err := opts.confirmationMessage()
		require.ErrorIs(t, err, ErrUnauthenticated)
	})
}
