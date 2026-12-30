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

package processes

import (
	"errors"
	"testing"

	atlasv2 "go.mongodb.org/atlas-sdk/v20261209001/admin"
	"go.uber.org/mock/gomock"
)

func apiError(code string, params ...any) error {
	err := &atlasv2.GenericOpenAPIError{}
	err.SetModel(atlasv2.ApiError{ErrorCode: code, Parameters: &params})
	return err
}

func TestWithSecondaryOnlyHint(t *testing.T) {
	tests := []struct {
		name   string
		types  []string
		apiErr error
		hint   string // "" means err must come back unchanged
	}{
		{
			name:   "one secondary-only type",
			types:  []string{"CONNECTIONS", "OPLOG_REPLICATION_LAG_TIME"},
			apiErr: apiError(invalidMetricNameErrorCode, "OPLOG_REPLICATION_LAG_TIME"),
			hint:   "OPLOG_REPLICATION_LAG_TIME is only reported by replica set secondaries",
		},
		{
			name:   "several secondary-only types",
			types:  []string{"OPLOG_SLAVE_LAG_MASTER_TIME", "OPLOG_MASTER_LAG_TIME_DIFF"},
			apiErr: apiError(invalidMetricNameErrorCode, "OPLOG_SLAVE_LAG_MASTER_TIME"),
			hint:   "OPLOG_SLAVE_LAG_MASTER_TIME, OPLOG_MASTER_LAG_TIME_DIFF are only reported by replica set secondaries",
		},
		{
			name:   "error about another metric",
			types:  []string{"NOT_A_METRIC", "OPLOG_REPLICATION_LAG_TIME"},
			apiErr: apiError(invalidMetricNameErrorCode, "NOT_A_METRIC"),
		},
		{
			name:   "other error code",
			types:  []string{"OPLOG_REPLICATION_LAG_TIME"},
			apiErr: apiError("PROCESS_NOT_FOUND", "OPLOG_REPLICATION_LAG_TIME"),
		},
		{
			name:   "non-API error",
			types:  []string{"OPLOG_REPLICATION_LAG_TIME"},
			apiErr: errors.New("connection reset"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := withSecondaryOnlyHint(tt.apiErr, tt.types)

			if tt.hint == "" {
				if got != tt.apiErr {
					t.Fatalf("expected the error unchanged, got: %v", got)
				}
				return
			}
			if !errors.Is(got, tt.apiErr) {
				t.Fatalf("original error not preserved: %v", got)
			}
			if want := tt.apiErr.Error() + "\n" + tt.hint; got.Error() != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

func TestProcess_Run_AddsSecondaryOnlyHint(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockStore := NewMockProcessMeasurementLister(ctrl)
	opts := &Opts{host: "atlas-abc-shard-00-00.x.mongodb.net", port: 27017, store: mockStore}
	opts.ProjectID = "5e2211c17a3e5a48f5497de3"
	opts.Granularity = oneMinute
	opts.Period = oneMinute
	opts.MeasurementType = []string{"OPLOG_REPLICATION_LAG_TIME"}

	apiErr := apiError(invalidMetricNameErrorCode, "OPLOG_REPLICATION_LAG_TIME")
	mockStore.EXPECT().ProcessMeasurements(gomock.Any()).Return(nil, apiErr).Times(1)

	err := opts.Run()
	if want := apiErr.Error() + "\nOPLOG_REPLICATION_LAG_TIME is only reported by replica set secondaries"; err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
}
