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
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/api/ephemeralapi"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/flag"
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

// testNow is 48 hours before the cluster in createdBody pauses.
var testNow = time.Date(2027, 1, 20, 10, 0, 0, 0, time.UTC)

func newTestOpts(t *testing.T, output string, response *api.CommandResponse) (*CreateOpts, *bytes.Buffer) {
	t.Helper()
	ctrl := gomock.NewController(t)
	executor := api.NewMockCommandExecutor(ctrl)
	executor.EXPECT().ExecuteCommand(gomock.Any(), gomock.Any()).Return(response, nil).Times(1)

	buf := new(bytes.Buffer)
	opts := &CreateOpts{executor: executor, now: func() time.Time { return testNow }}
	opts.Template = createTemplate
	opts.OutWriter = buf
	opts.Output = output
	return opts, buf
}

func createdResponse() *api.CommandResponse {
	return &api.CommandResponse{
		IsSuccess: true,
		HTTPCode:  http.StatusCreated,
		Output:    io.NopCloser(strings.NewReader(createdBody)),
	}
}

func TestCreateOpts_Run_Text(t *testing.T) {
	opts, buf := newTestOpts(t, "", createdResponse())
	require.NoError(t, opts.Run(context.Background()))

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
	assert.Equal(t, want, buf.String())
}

func TestCreateOpts_Run_JSONReturnsOnlyAPIFields(t *testing.T) {
	opts, buf := newTestOpts(t, "json", createdResponse())
	require.NoError(t, opts.Run(context.Background()))

	var got map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &got))
	var want map[string]any
	require.NoError(t, json.Unmarshal([]byte(createdBody), &want))
	assert.Equal(t, want, got)
}

func TestCreateOpts_Run_RateLimited(t *testing.T) {
	opts, buf := newTestOpts(t, "", &api.CommandResponse{
		HTTPCode: http.StatusTooManyRequests,
		Output:   io.NopCloser(strings.NewReader(`{"error":429,"errorCode":"RATE_LIMITED"}`)),
	})

	err := opts.Run(context.Background())
	require.ErrorIs(t, err, ephemeralapi.ErrRateLimited)
	assert.Contains(t, err.Error(), "wait a few minutes and try again")
	assert.Empty(t, buf.String())
}

func TestDescribeTime(t *testing.T) {
	now := time.Date(2027, 1, 20, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		in   time.Time
		want string
	}{
		{in: now.Add(-time.Hour), want: "2027-01-20"},
		{in: now.Add(time.Hour), want: "2027-01-20 (in 1 hour)"},
		{in: now.Add(47*time.Hour + 50*time.Minute), want: "2027-01-22 (in 48 hours)"},
		{in: now.Add(7 * 24 * time.Hour), want: "2027-01-27 (in 7 days)"},
	}

	for _, tt := range tests {
		assert.Equal(t, tt.want, describeTime(tt.in, now))
	}
}

func TestCreateBuilder(t *testing.T) {
	cmd := CreateBuilder()
	assert.Equal(t, "true", cmd.Annotations["preview"])
	assert.Contains(t, cmd.Long, "preview")
	require.NotNil(t, cmd.Flags().Lookup(flag.Name))
	require.NotNil(t, cmd.Flags().Lookup(flag.Output))

	group := Builder()
	assert.Equal(t, "true", group.Annotations["preview"])
	assert.Contains(t, group.Long, "preview")
}
