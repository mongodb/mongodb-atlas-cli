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
	"slices"
	"strings"
	"testing"
)

func TestCheckMeasurementType(t *testing.T) {
	tests := []struct {
		in   string
		want []string // substrings expected in the error; nil means no error
	}{
		{in: "OPLOG_REPLICATION_LAG_TIME"},
		{in: "SOME_FUTURE_METRIC"},
		{in: "OPCOUNTER_COMMAND", want: []string{"did you mean OPCOUNTER_CMD?"}},
		{in: "LOGICAL_SIZE", want: []string{"DB_DATA_SIZE_TOTAL"}},
		{in: "SYSTEM_MEMORY_PERCENT_USED", want: []string{"SYSTEM_MEMORY_USED, SYSTEM_MEMORY_AVAILABLE"}},
		{in: "MAX_SYSTEM_MEMORY_PERCENT", want: []string{"MAX_SYSTEM_MEMORY_USED"}},
		{in: "CACHE_USAGE_USED", want: []string{"CACHE_USED_BYTES"}},
		{in: "CACHE_USAGE_DIRTY", want: []string{"CACHE_DIRTY_BYTES"}},
		{in: "SYSTEM_NETWORK_BYTES_IN", want: []string{"SYSTEM_NETWORK_IN"}},
		{in: "REPLICATION_LAG", want: []string{"OPLOG_REPLICATION_LAG_TIME"}},
		{in: "MAX_CONNECTIONS", want: []string{"did you mean CONNECTIONS?"}},
		{in: "NORMALIZED_SYSTEM_CPU_USER", want: []string{"did you mean SYSTEM_NORMALIZED_CPU_USER?"}},
		{in: "NORMALIZED_SYSTEM_CPU", want: []string{"SYSTEM_NORMALIZED_CPU_USER", "SYSTEM_NORMALIZED_CPU_KERNEL"}},
		{in: "MAX_NORMALIZED_SYSTEM_CPU_USER", want: []string{"did you mean MAX_SYSTEM_NORMALIZED_CPU_USER?"}},
		{in: "OPERATION_EXECUTION_TIME_READS", want: []string{"did you mean OP_EXECUTION_TIME_READS?"}},
		{in: "DISK_PARTITION_IOPS_READ", want: []string{"disk measurement", "atlas metrics disks describe", "--type DISK_PARTITION_IOPS_READ"}},
		{in: "MAX_DISK_PARTITION_SPACE_USED", want: []string{"atlas metrics disks describe"}},
		{in: "DISK_QUEUE_DEPTH", want: []string{"atlas metrics disks describe"}},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			err := checkMeasurementType(tt.in)
			if tt.want == nil {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected an error")
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not contain %q", err, w)
				}
			}
		})
	}
}

// Every suggestion must be a name the API accepts, so the hints don't go stale when the spec changes.
func TestSuggestionsAreValid(t *testing.T) {
	for _, r := range wrongTypeSuggestions {
		for _, s := range r.suggestions {
			if !slices.Contains(validMeasurementTypes, s) {
				t.Errorf("suggestion %s for %s is not a valid measurement type", s, r.prefix)
			}
		}
	}
	for _, r := range wrongTypePrefixes {
		if len(matchingPrefix(r.to)) == 0 {
			t.Errorf("rewrite target %s matches no valid measurement type", r.to)
		}
	}
}

func TestOpts_ValidateMeasurementTypes(t *testing.T) {
	opts := &Opts{}
	opts.MeasurementType = []string{"CONNECTIONS", "OPCOUNTER_COMMAND", "DISK_QUEUE_DEPTH"}
	err := opts.ValidateMeasurementTypes()
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, w := range []string{"OPCOUNTER_CMD", "atlas metrics disks describe"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error %q does not contain %q", err, w)
		}
	}

	opts.MeasurementType = []string{"CONNECTIONS", "SOME_FUTURE_METRIC"}
	if err := opts.ValidateMeasurementTypes(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
