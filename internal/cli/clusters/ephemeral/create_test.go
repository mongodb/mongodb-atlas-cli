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

package ephemeral

import (
	"bytes"
	"context"
	"encoding/json"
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

//nolint:gosec // G101: false positive, test response with a fake password
const createdBody = `{
  "claimUrl": "https://account.mongodb.com/account/register?claimId=abc",
  "clusterId": "5e2211c17a3e5a48f5497de3",
  "connectionString": "mongodb+srv://user:pass@cluster0.example.mongodb.net/",
  "expiresAt": "2027-01-22T10:00:00Z",
  "status": "PROVISIONING",
  "termsOfService": "terms"
}`

// runCreate runs create against a mocked API response and returns the request sent and the output.
func runCreate(t *testing.T, output string, httpCode int, body string) (api.CommandRequest, string, error) {
	t.Helper()
	var got api.CommandRequest
	executor := api.NewMockCommandExecutor(gomock.NewController(t))
	executor.EXPECT().
		ExecuteCommand(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, r api.CommandRequest) (*api.CommandResponse, error) {
			got = r
			return &api.CommandResponse{
				IsSuccess: httpCode < http.StatusMultipleChoices,
				HTTPCode:  httpCode,
				Output:    io.NopCloser(strings.NewReader(body)),
			}, nil
		})

	buf := new(bytes.Buffer)
	opts := &CreateOpts{
		name:     "my-app-db",
		executor: executor,
		// 48 hours before the cluster in createdBody pauses.
		now: func() time.Time { return time.Date(2027, 1, 20, 10, 0, 0, 0, time.UTC) },
	}
	opts.Template = createTemplate
	opts.OutWriter = buf
	opts.Output = output
	err := opts.Run(context.Background())
	return got, buf.String(), err
}

func TestCreateOpts_Run_Text(t *testing.T) {
	request, out, err := runCreate(t, "", http.StatusCreated, createdBody)
	require.NoError(t, err)

	httpRequest, err := api.ConvertToHTTPRequest("https://cloud.mongodb.com", request)
	require.NoError(t, err)
	assert.True(t, request.Command.Unauthenticated)
	assert.Equal(t, "/api/atlas/v2/unauth/ephemeralClusters:create", httpRequest.URL.Path)
	sent, err := io.ReadAll(httpRequest.Body)
	require.NoError(t, err)
	assert.JSONEq(t, `{"clusterName":"my-app-db"}`, string(sent))

	want := `Ephemeral cluster created successfully.
Cluster ID: 5e2211c17a3e5a48f5497de3
Status: PROVISIONING
Connection string: mongodb+srv://user:pass@cluster0.example.mongodb.net/
Pauses: 2027-01-22 (in 48 hours)
Deleted: 2027-01-27 (in 7 days)
Claim URL: https://account.mongodb.com/account/register?claimId=abc

Save your connection string and claim URL now. The connection string includes your database password and will not be shown again.
To keep this cluster past 48 hours, open the claim URL in a browser and sign in to Atlas.
To check the status of your cluster: atlas clusters ephemeral status 5e2211c17a3e5a48f5497de3
`
	assert.Equal(t, want, out)
}

func TestCreateOpts_Run_JSONReturnsOnlyAPIFields(t *testing.T) {
	_, out, err := runCreate(t, "json", http.StatusCreated, createdBody)
	require.NoError(t, err)

	var got, want map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	require.NoError(t, json.Unmarshal([]byte(createdBody), &want))
	assert.Equal(t, want, got)
}

func TestCreateOpts_Run_Errors(t *testing.T) {
	_, out, err := runCreate(t, "", http.StatusTooManyRequests, `{"errorCode":"RATE_LIMITED"}`)
	require.ErrorIs(t, err, ErrRateLimited)
	assert.Empty(t, out)

	_, _, err = runCreate(t, "", http.StatusBadRequest, `{"errorCode":"INVALID_ATTRIBUTE"}`)
	require.ErrorContains(t, err, "INVALID_ATTRIBUTE")
}

func TestDescribeTime(t *testing.T) {
	now := time.Date(2027, 1, 20, 10, 0, 0, 0, time.UTC)
	assert.Equal(t, "2027-01-22 (in 48 hours)", describeTime(now.Add(47*time.Hour+50*time.Minute), now))
	assert.Equal(t, "2027-01-27 (in 7 days)", describeTime(now.Add(7*24*time.Hour), now))
}
