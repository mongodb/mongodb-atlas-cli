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
	"net/http"
	"testing"

	"github.com/mongodb/atlas-cli-core/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	atlasv2 "go.mongodb.org/atlas-sdk/v20250312029/admin"
	"go.uber.org/mock/gomock"
)

func Test_whoOpts_Run(t *testing.T) {
	buf := new(bytes.Buffer)
	opts := &whoOpts{
		OutWriter:   buf,
		authSubject: "test@test.com",
		authType:    "account",
	}
	require.NoError(t, opts.Run())
	assert.Equal(t, "Logged in as test@test.com account\n", buf.String())
}

func Test_whoOpts_Run_tokenExpiry(t *testing.T) {
	buf := new(bytes.Buffer)
	const expiry = "2026-10-28T12:00:00Z"
	opts := &whoOpts{
		OutWriter:   buf,
		authSubject: "test@test.com",
		authType:    "account",
	}
	opts.tokenExpiry = expiry
	require.NoError(t, opts.Run())
	assert.Equal(t, "Logged in as test@test.com account (token expires "+expiry+")\n", buf.String())
}

func setWhoAmITestProfile(t *testing.T, authType config.AuthMechanism) *config.Profile {
	t.Helper()
	previous := config.Default()
	profile := config.NewProfile("test-profile", config.NewInMemoryStore())
	profile.SetAuthType(authType)
	config.SetDefaultProfile(profile)
	t.Cleanup(func() { config.SetDefaultProfile(previous) })
	return profile
}

func apiErrorWithStatus(status int) error {
	err := &atlasv2.GenericOpenAPIError{}
	err.SetModel(atlasv2.ApiError{Error: status})
	return err
}

func Test_authTypeAndSubject_APIKeys(t *testing.T) {
	profile := setWhoAmITestProfile(t, config.APIKeys)
	profile.SetPublicAPIKey("public-key")
	// No store expectations: API keys must not call the API.
	opts := &whoOpts{store: NewMockCurrentUserDescriber(gomock.NewController(t))}

	authType, subject, tokenExpiry, err := opts.authTypeAndSubject()
	require.NoError(t, err)
	assert.Equal(t, "key", authType)
	assert.Equal(t, "public-key", subject)
	assert.Empty(t, tokenExpiry)
}

func Test_authTypeAndSubject_ServiceAccount(t *testing.T) {
	profile := setWhoAmITestProfile(t, config.ServiceAccount)
	profile.SetClientID("client-id")
	opts := &whoOpts{store: NewMockCurrentUserDescriber(gomock.NewController(t))}

	authType, subject, tokenExpiry, err := opts.authTypeAndSubject()
	require.NoError(t, err)
	assert.Equal(t, "service account", authType)
	assert.Equal(t, "client-id", subject)
	assert.Empty(t, tokenExpiry)
}

func Test_authTypeAndSubject_UserAccounts(t *testing.T) {
	const expiry = "2026-10-28T12:00:00Z"
	tests := []struct {
		authType   config.AuthMechanism
		wantExpiry string
	}{
		{authType: config.UserAccount, wantExpiry: expiry},
		{authType: config.UserAccountLegacy, wantExpiry: ""},
	}
	for _, tt := range tests {
		t.Run(string(tt.authType), func(t *testing.T) {
			profile := setWhoAmITestProfile(t, tt.authType)
			profile.SetTokenExpiry(expiry)
			mockStore := NewMockCurrentUserDescriber(gomock.NewController(t))
			mockStore.EXPECT().CurrentUser().
				Return(atlasv2.NewCurrentUserResponse("sub", "user-id", "user@example.com"), nil).Times(1)
			opts := &whoOpts{store: mockStore}

			authType, subject, tokenExpiry, err := opts.authTypeAndSubject()
			require.NoError(t, err)
			assert.Equal(t, "account", authType)
			assert.Equal(t, "user@example.com", subject)
			assert.Equal(t, tt.wantExpiry, tokenExpiry)
		})
	}
}

func Test_authTypeAndSubject_Unauthorized(t *testing.T) {
	setWhoAmITestProfile(t, config.UserAccount)
	mockStore := NewMockCurrentUserDescriber(gomock.NewController(t))
	mockStore.EXPECT().CurrentUser().Return(nil, apiErrorWithStatus(http.StatusUnauthorized)).Times(1)
	opts := &whoOpts{store: mockStore}

	authType, _, _, err := opts.authTypeAndSubject()
	require.ErrorIs(t, err, ErrUnauthenticated)
	assert.Empty(t, authType)
}

func Test_authTypeAndSubject_OtherError(t *testing.T) {
	setWhoAmITestProfile(t, config.UserAccountLegacy)
	mockStore := NewMockCurrentUserDescriber(gomock.NewController(t))
	tests := []error{errors.New("network down"), apiErrorWithStatus(http.StatusInternalServerError)}
	for _, want := range tests {
		mockStore.EXPECT().CurrentUser().Return(nil, want).Times(1)
		opts := &whoOpts{store: mockStore}

		authType, _, _, err := opts.authTypeAndSubject()
		assert.Empty(t, authType)
		require.ErrorIs(t, err, want)
		assert.NotErrorIs(t, err, ErrUnauthenticated)
	}
}

func Test_authTypeAndSubject_NoAuth(t *testing.T) {
	setWhoAmITestProfile(t, config.NoAuth)
	opts := &whoOpts{store: NewMockCurrentUserDescriber(gomock.NewController(t))}

	authType, _, _, err := opts.authTypeAndSubject()
	require.ErrorIs(t, err, ErrUnauthenticated)
	assert.Empty(t, authType)
}
