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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	atlasv2 "go.mongodb.org/atlas-sdk/v20250312029/admin"
	"go.uber.org/mock/gomock"
)

func invalidMetricNameError() error {
	err := &atlasv2.GenericOpenAPIError{}
	err.SetModel(atlasv2.ApiError{ErrorCode: invalidMetricNameErrorCode})
	return err
}

func TestOpts_ValidateMeasurementTypes(t *testing.T) {
	tests := []struct {
		name  string
		types []string
		want  []string // substrings expected in the error; nil means no error
	}{
		{name: "valid", types: []string{"CONNECTIONS", "OPLOG_REPLICATION_LAG_TIME"}},
		{name: "unknown names go to the API", types: []string{"SOME_FUTURE_METRIC", "OPCOUNTER_COMMAND"}},
		{name: "disk measurement", types: []string{"CONNECTIONS", "DISK_PARTITION_IOPS_READ"}, want: []string{"disk measurement", "atlas metrics disks describe", "--type DISK_PARTITION_IOPS_READ"}},
		{name: "max disk measurement", types: []string{"MAX_DISK_PARTITION_SPACE_USED"}, want: []string{"atlas metrics disks describe"}},
		{name: "every disk measurement is reported", types: []string{"DISK_QUEUE_DEPTH", "DISK_PARTITION_SPACE_FREE"}, want: []string{"DISK_QUEUE_DEPTH", "DISK_PARTITION_SPACE_FREE"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := &Opts{}
			opts.MeasurementType = tt.types
			err := opts.ValidateMeasurementTypes()
			if tt.want == nil {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			for _, w := range tt.want {
				assert.Contains(t, err.Error(), w)
			}
		})
	}
}

func TestWithSuggestions(t *testing.T) {
	tests := []struct {
		name  string
		types []string
		want  []string // substrings expected beyond the original error; nil means unchanged
	}{
		{name: "typo", types: []string{"OPCOUNTER_COMMAND"}, want: []string{"--type OPCOUNTER_COMMAND is not a valid process measurement; did you mean OPCOUNTER_CMD?"}},
		{name: "extra word", types: []string{"SYSTEM_MEMORY_PERCENT_USED"}, want: []string{"did you mean SYSTEM_MEMORY_USED?"}},
		{name: "reordered words", types: []string{"CACHE_BYTES_USED"}, want: []string{"did you mean CACHE_USED_BYTES"}},
		{name: "partial name", types: []string{"REPLICATION_LAG"}, want: []string{"did you mean OPLOG_REPLICATION_LAG_TIME?"}},
		{name: "valid names are skipped", types: []string{"CONNECTIONS", "MEM_RESIDENT"}, want: []string{"--type MEM_RESIDENT", "MEMORY_RESIDENT"}},
		{name: "one hint per wrong name", types: []string{"MAX_CONNECTIONS", "SYSTEM_NETWORK_BYTES_IN"}, want: []string{"--type MAX_CONNECTIONS", "--type SYSTEM_NETWORK_BYTES_IN", "SYSTEM_NETWORK_IN"}},
		{name: "no close match", types: []string{"LOGICAL_SIZE"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			apiErr := invalidMetricNameError()
			err := withSuggestions(apiErr, tt.types)
			require.ErrorIs(t, err, apiErr)
			if tt.want == nil {
				assert.Equal(t, apiErr, err)
				return
			}
			for _, w := range tt.want {
				assert.Contains(t, err.Error(), w)
			}
		})
	}
}

func TestWithSuggestions_OtherErrorsUnchanged(t *testing.T) {
	otherErr := errors.New("boom")
	assert.Equal(t, otherErr, withSuggestions(otherErr, []string{"OPCOUNTER_COMMAND"}))
}

func TestProcess_Run_InvalidMetricName(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockStore := NewMockProcessMeasurementLister(ctrl)

	opts := &Opts{
		host:  "hard-00-00.mongodb.net",
		port:  27017,
		store: mockStore,
	}
	opts.Granularity = oneMinute
	opts.Period = oneMinute
	opts.MeasurementType = []string{"OPCOUNTER_COMMAND"}

	mockStore.
		EXPECT().ProcessMeasurements(gomock.Any()).
		Return(nil, invalidMetricNameError()).
		Times(1)

	err := opts.Run()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "did you mean OPCOUNTER_CMD?")
}
