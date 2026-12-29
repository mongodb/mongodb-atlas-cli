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

func newHostNotFoundTestError(code string) error {
	err := &atlasv2.GenericOpenAPIError{}
	err.SetModel(atlasv2.ApiError{ErrorCode: code})
	return err
}

func TestWithHostNotFoundHint(t *testing.T) {
	const projectID = "5e2211c17a3e5a48f5497de3"
	tests := []struct {
		name string
		err  error
		hint string // "" means err must come back unchanged
	}{
		{
			name: "host not found",
			err:  newHostNotFoundTestError(hostNotFoundErrorCode),
			hint: "Run 'atlas processes list --projectId 5e2211c17a3e5a48f5497de3' to get the hostname:port of each process in this project",
		},
		{
			name: "other error code",
			err:  newHostNotFoundTestError("INVALID_METRIC_NAME"),
		},
		{
			name: "non-API error",
			err:  errors.New("connection reset"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := withHostNotFoundHint(tt.err, projectID)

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

func TestProcess_Run_AddsHostNotFoundHint(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockStore := NewMockProcessMeasurementLister(ctrl)
	opts := &Opts{host: "atlas-abc.x.mongodb.net", port: 27017, store: mockStore}
	opts.ProjectID = "5e2211c17a3e5a48f5497de3"
	opts.Granularity = oneMinute
	opts.Period = oneMinute

	apiErr := newHostNotFoundTestError(hostNotFoundErrorCode)
	mockStore.EXPECT().ProcessMeasurements(gomock.Any()).Return(nil, apiErr).Times(1)

	err := opts.Run()
	if want := apiErr.Error() + "\nRun 'atlas processes list --projectId 5e2211c17a3e5a48f5497de3' to get the hostname:port of each process in this project"; err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
}
