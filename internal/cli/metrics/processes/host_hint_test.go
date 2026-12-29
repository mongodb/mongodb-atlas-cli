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
	"strings"
	"testing"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/pointer"
	atlasv2 "go.mongodb.org/atlas-sdk/v20261209001/admin"
	"go.uber.org/mock/gomock"
)

const (
	primaryID   = "atlas-abc-shard-00-00.x.mongodb.net:27017"
	secondaryID = "atlas-abc-shard-00-01.x.mongodb.net:27017"
	otherSecID  = "atlas-abc-shard-00-02.x.mongodb.net:27017"
	configA     = "atlas-abc-config-00-00.x.mongodb.net:27017"
	configB     = "atlas-abc-config-00-01.x.mongodb.net:27017"
	mongosID    = "atlas-abc-mongos-00-00.x.mongodb.net:27016"
)

func apiError(code string, params ...any) error {
	err := &atlasv2.GenericOpenAPIError{}
	err.SetModel(atlasv2.ApiError{ErrorCode: code, Parameters: &params})
	return err
}

func process(id, typeName, replicaSet string) atlasv2.ApiHostViewAtlas {
	p := atlasv2.ApiHostViewAtlas{Id: pointer.Get(id), TypeName: pointer.Get(typeName)}
	if replicaSet != "" {
		p.ReplicaSetName = pointer.Get(replicaSet)
	}
	return p
}

func projectProcesses() *atlasv2.PaginatedHostViewAtlas {
	return &atlasv2.PaginatedHostViewAtlas{Results: []atlasv2.ApiHostViewAtlas{
		process(primaryID, "REPLICA_PRIMARY", "atlas-abc-shard-0"),
		process(secondaryID, "REPLICA_SECONDARY", "atlas-abc-shard-0"),
		process(otherSecID, "REPLICA_SECONDARY", "atlas-abc-shard-0"),
		process("other-rs-00-01.x.mongodb.net:27017", "REPLICA_SECONDARY", "other-rs"),
		process(configA, "SHARD_CONFIG", "atlas-abc-config-0"),
		process(configB, "SHARD_CONFIG", "atlas-abc-config-0"),
		process(mongosID, "SHARD_MONGOS", ""),
	}}
}

func TestWithHostHint(t *testing.T) {
	tests := []struct {
		name      string
		processID string
		types     []string
		apiErr    error
		lookup    bool
		lookupErr error
		want      []string // substrings of the hint; nil means err must come back unchanged
		notWant   []string
	}{
		{
			name:      "primary lists secondaries of the same replica set",
			processID: primaryID,
			types:     []string{"CONNECTIONS", "OPLOG_REPLICATION_LAG_TIME"},
			apiErr:    apiError(invalidMetricNameErrorCode, "OPLOG_REPLICATION_LAG_TIME"),
			lookup:    true,
			want: []string{
				"OPLOG_REPLICATION_LAG_TIME is only reported by secondaries",
				primaryID + " is REPLICA_PRIMARY",
				"Retry against a secondary of replica set atlas-abc-shard-0: " + secondaryID + ", " + otherSecID,
			},
			notWant: []string{"other-rs", "CONNECTIONS"},
		},
		{
			name:      "names every requested secondary-only type",
			processID: primaryID,
			types:     []string{"OPLOG_SLAVE_LAG_MASTER_TIME", "OPLOG_MASTER_LAG_TIME_DIFF"},
			apiErr:    apiError(invalidMetricNameErrorCode, "OPLOG_SLAVE_LAG_MASTER_TIME"),
			lookup:    true,
			want:      []string{"OPLOG_SLAVE_LAG_MASTER_TIME, OPLOG_MASTER_LAG_TIME_DIFF are only reported by secondaries"},
		},
		{
			name:      "config server suggests the other members",
			processID: configA,
			types:     []string{"OPLOG_REPLICATION_LAG_TIME"},
			apiErr:    apiError(invalidMetricNameErrorCode, "OPLOG_REPLICATION_LAG_TIME"),
			lookup:    true,
			want:      []string{"isn't currently a secondary of config server replica set atlas-abc-config-0", "Retry against another member: " + configB},
		},
		{
			name:      "mongos has no replica set",
			processID: mongosID,
			types:     []string{"OPLOG_REPLICATION_LAG_TIME"},
			apiErr:    apiError(invalidMetricNameErrorCode, "OPLOG_REPLICATION_LAG_TIME"),
			lookup:    true,
			want:      []string{"is SHARD_MONGOS and isn't part of a replica set"},
		},
		{
			name:      "process missing from the list",
			processID: "unknown:27017",
			types:     []string{"OPLOG_REPLICATION_LAG_TIME"},
			apiErr:    apiError(invalidMetricNameErrorCode, "OPLOG_REPLICATION_LAG_TIME"),
			lookup:    true,
			want:      []string{"unknown:27017 isn't in this project's process list", "REPLICA_SECONDARY or SHARD_SECONDARY"},
		},
		{
			name:      "lookup failure falls back to a generic hint",
			processID: primaryID,
			types:     []string{"OPLOG_REPLICATION_LAG_TIME"},
			apiErr:    apiError(invalidMetricNameErrorCode, "OPLOG_REPLICATION_LAG_TIME"),
			lookup:    true,
			lookupErr: errors.New("boom"),
			want:      []string{"Run 'atlas processes list' and retry against a process with typeName REPLICA_SECONDARY or SHARD_SECONDARY"},
		},
		{
			name:      "secondary host gets no hint",
			processID: secondaryID,
			types:     []string{"OPLOG_REPLICATION_LAG_TIME"},
			apiErr:    apiError(invalidMetricNameErrorCode, "OPLOG_REPLICATION_LAG_TIME"),
			lookup:    true,
		},
		{
			name:      "error about another metric gets no hint",
			processID: primaryID,
			types:     []string{"OPLOG_REPLICATION_LAG_TIME", "NOT_A_METRIC"},
			apiErr:    apiError(invalidMetricNameErrorCode, "NOT_A_METRIC"),
		},
		{
			name:      "other error codes get no hint",
			processID: primaryID,
			types:     []string{"OPLOG_REPLICATION_LAG_TIME"},
			apiErr:    apiError("HOST_NOT_FOUND", primaryID),
		},
		{
			name:      "non-API errors get no hint",
			processID: primaryID,
			types:     []string{"OPLOG_REPLICATION_LAG_TIME"},
			apiErr:    errors.New("network down"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockStore := NewMockProcessMeasurementLister(ctrl)
			opts := &Opts{store: mockStore}
			opts.ProjectID = "5e2211c17a3e5a48f5497de3"
			opts.MeasurementType = tt.types

			if tt.lookup {
				var result *atlasv2.PaginatedHostViewAtlas
				if tt.lookupErr == nil {
					result = projectProcesses()
				}
				mockStore.EXPECT().
					Processes(&atlasv2.ListGroupProcessesApiParams{GroupId: opts.ProjectID, ItemsPerPage: pointer.Get(maxProcessesPerPage)}).
					Return(result, tt.lookupErr).
					Times(1)
			}

			got := opts.withHostHint(tt.apiErr, tt.processID)

			if !errors.Is(got, tt.apiErr) {
				t.Fatalf("original error not preserved: %v", got)
			}
			if tt.want == nil {
				if got != tt.apiErr {
					t.Fatalf("expected the error unchanged, got: %v", got)
				}
				return
			}
			for _, w := range tt.want {
				if !strings.Contains(got.Error(), w) {
					t.Errorf("error %q does not contain %q", got, w)
				}
			}
			hint := strings.TrimPrefix(got.Error(), tt.apiErr.Error())
			for _, nw := range tt.notWant {
				if strings.Contains(hint, nw) {
					t.Errorf("hint %q should not contain %q", hint, nw)
				}
			}
		})
	}
}

func TestProcess_Run_AddsHostHint(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockStore := NewMockProcessMeasurementLister(ctrl)
	opts := &Opts{host: "atlas-abc-shard-00-00.x.mongodb.net", port: 27017, store: mockStore}
	opts.ProjectID = "5e2211c17a3e5a48f5497de3"
	opts.Granularity = oneMinute
	opts.Period = oneMinute
	opts.MeasurementType = []string{"OPLOG_REPLICATION_LAG_TIME"}

	apiErr := apiError(invalidMetricNameErrorCode, "OPLOG_REPLICATION_LAG_TIME")
	mockStore.EXPECT().ProcessMeasurements(gomock.Any()).Return(nil, apiErr).Times(1)
	mockStore.EXPECT().Processes(gomock.Any()).Return(projectProcesses(), nil).Times(1)

	err := opts.Run()
	if err == nil || !strings.Contains(err.Error(), "Retry against a secondary") {
		t.Fatalf("expected the host hint, got: %v", err)
	}
}
