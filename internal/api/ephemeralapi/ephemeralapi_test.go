// Copyright 2026 MongoDB Inc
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

package ephemeralapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const testBaseURL = "https://cloud.mongodb.com"

func TestFindCommand_CreateIsUnauthenticated(t *testing.T) {
	command, err := findCommand(createOperationID)
	require.NoError(t, err)
	assert.True(t, command.Unauthenticated)
	assert.NotEmpty(t, command.Versions)
}

func TestNewCreateCommandRequest_Body(t *testing.T) {
	tests := []struct {
		name     string
		opts     CreateOptions
		wantBody string
	}{
		{name: "default name", opts: CreateOptions{}, wantBody: `{}`},
		{name: "custom name", opts: CreateOptions{Name: "my-app-db"}, wantBody: `{"clusterName":"my-app-db"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			commandRequest, err := NewCreateCommandRequest(tt.opts)
			require.NoError(t, err)

			httpRequest, err := api.ConvertToHTTPRequest(testBaseURL, commandRequest)
			require.NoError(t, err)
			assert.Equal(t, http.MethodPost, httpRequest.Method)
			assert.Equal(t, "/api/atlas/v2/unauth/ephemeralClusters:create", httpRequest.URL.Path)
			assert.Equal(t, "application/vnd.atlas.preview+json", httpRequest.Header.Get("Content-Type"))

			body, err := io.ReadAll(httpRequest.Body)
			require.NoError(t, err)
			assert.JSONEq(t, tt.wantBody, string(body))
		})
	}
}

func TestCreate(t *testing.T) {
	//nolint:gosec // G101: false positive, test response with a fake password
	const created = `{
  "claimUrl": "https://account.mongodb.com/account/register?claimId=abc",
  "clusterId": "5e2211c17a3e5a48f5497de3",
  "connectionString": "mongodb+srv://user:pass@cluster0.example.mongodb.net/",
  "expiresAt": "2027-01-22T10:00:00Z",
  "status": "PROVISIONING",
  "termsOfService": "terms"
}`

	tests := []struct {
		name       string
		isSuccess  bool
		httpCode   int
		body       string
		wantErr    error
		wantErrMsg string
	}{
		{name: "created", isSuccess: true, httpCode: http.StatusCreated, body: created},
		{name: "rate limited", httpCode: http.StatusTooManyRequests, body: `{"error":429,"errorCode":"RATE_LIMITED"}`, wantErr: ErrRateLimited},
		{name: "bad request", httpCode: http.StatusBadRequest, body: `{"error":400,"errorCode":"INVALID_ATTRIBUTE"}`, wantErrMsg: "INVALID_ATTRIBUTE"},
		{name: "malformed body", isSuccess: true, httpCode: http.StatusCreated, body: `{"clusterId":`, wantErrMsg: "unexpected EOF"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			executor := api.NewMockCommandExecutor(ctrl)
			executor.EXPECT().
				ExecuteCommand(gomock.Any(), gomock.Any()).
				Return(&api.CommandResponse{
					IsSuccess: tt.isSuccess,
					HTTPCode:  tt.httpCode,
					Output:    io.NopCloser(strings.NewReader(tt.body)),
				}, nil).
				Times(1)

			result, err := Create(context.Background(), executor, CreateOptions{})
			switch {
			case tt.wantErr != nil:
				require.ErrorIs(t, err, tt.wantErr)
			case tt.wantErrMsg != "":
				require.ErrorContains(t, err, tt.wantErrMsg)
			default:
				require.NoError(t, err)
				assert.Equal(t, "5e2211c17a3e5a48f5497de3", result.ClusterID)
				assert.Equal(t, "PROVISIONING", result.Status)
				assert.Equal(t, "mongodb+srv://user:pass@cluster0.example.mongodb.net/", result.ConnectionString)
				assert.Equal(t, "https://account.mongodb.com/account/register?claimId=abc", result.ClaimURL)
				require.NotNil(t, result.ExpiresAt)
				assert.Equal(t, time.Date(2027, 1, 22, 10, 0, 0, 0, time.UTC), *result.ExpiresAt)
			}
		})
	}
}

func TestCreate_ExecutorErrors(t *testing.T) {
	_, err := Create(context.Background(), nil, CreateOptions{})
	require.ErrorIs(t, err, ErrMissingExecutor)

	ctrl := gomock.NewController(t)
	executor := api.NewMockCommandExecutor(ctrl)
	wantErr := errors.New("connection refused")
	executor.EXPECT().ExecuteCommand(gomock.Any(), gomock.Any()).Return(nil, wantErr).Times(1)

	_, err = Create(context.Background(), executor, CreateOptions{})
	require.ErrorIs(t, err, wantErr)
}
