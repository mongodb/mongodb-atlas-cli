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

package commonerrors

import (
	"errors"
	"testing"

	atlasv2 "go.mongodb.org/atlas-sdk/v20261209001/admin"
)

func newAPIError(code string, params ...any) error {
	err := &atlasv2.GenericOpenAPIError{}
	err.SetModel(atlasv2.ApiError{ErrorCode: code, Parameters: &params})
	return err
}

func TestCheck_hints(t *testing.T) {
	tests := []struct {
		name string
		err  error
		hint string // "" means Check must return err unchanged
	}{
		{
			name: "host not found",
			err:  newAPIError(hostNotFoundErrorCode, "atlas-abc.x.mongodb.net:27017", "5e2211c17a3e5a48f5497de3"),
			hint: "Run 'atlas processes list --projectId 5e2211c17a3e5a48f5497de3' to get the hostname:port of each process in this project",
		},
		{
			name: "hostname and port not found",
			err:  newAPIError(hostnameAndPortNotFoundErrorCode, "atlas-abc.x.mongodb.net:27017", "5e2211c17a3e5a48f5497de3"),
			hint: "Run 'atlas processes list --projectId 5e2211c17a3e5a48f5497de3' to get the hostname:port of each process in this project",
		},
		{
			name: "host not found without a project ID",
			err:  newAPIError(hostNotFoundErrorCode, "atlas-abc.x.mongodb.net:27017"),
			hint: "Run 'atlas processes list' to get the hostname:port of each process in this project",
		},
		{
			name: "secondary-only metric",
			err:  newAPIError(invalidMetricNameErrorCode, "OPLOG_REPLICATION_LAG_TIME"),
			hint: "OPLOG_REPLICATION_LAG_TIME is only reported by replica set secondaries",
		},
		{
			name: "invalid metric name that isn't secondary-only",
			err:  newAPIError(invalidMetricNameErrorCode, "NOT_A_METRIC"),
		},
		{
			name: "invalid metric name without params",
			err:  newAPIError(invalidMetricNameErrorCode),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Check(tt.err)

			if tt.hint == "" {
				if got != tt.err {
					t.Fatalf("expected the error unchanged, got: %v", got)
				}
				return
			}
			if !errors.Is(got, tt.err) {
				t.Fatalf("original error not preserved: %v", got)
			}
			if want := tt.err.Error() + "\n" + tt.hint; got.Error() != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}
