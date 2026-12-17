// Copyright 2020 MongoDB Inc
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
	"testing"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/flag"
	"github.com/spf13/cobra"
	atlasv2 "go.mongodb.org/atlas-sdk/v20250312029/admin"
	"go.uber.org/mock/gomock"
)

const oneMinute = "PT1M"

func TestProcess_Run(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockStore := NewMockProcessMeasurementLister(ctrl)

	expected := &atlasv2.ApiMeasurementsGeneralViewAtlas{}

	listOpts := &Opts{
		host:  "hard-00-00.mongodb.net",
		port:  27017,
		store: mockStore,
	}
	listOpts.Granularity = oneMinute
	listOpts.Period = oneMinute

	params := listOpts.NewProcessMeasurementsAPIParams("", "hard-00-00.mongodb.net:27017")

	mockStore.
		EXPECT().ProcessMeasurements(params).
		Return(expected, nil).
		Times(1)

	if err := listOpts.Run(); err != nil {
		t.Fatalf("Run() unexpected error: %v", err)
	}
}

func TestBuilder_TypeFlagCompletion(t *testing.T) {
	cmd := Builder()
	completion, ok := cmd.GetFlagCompletionFunc(flag.TypeFlag)
	if !ok {
		t.Fatalf("no completion registered for --%s", flag.TypeFlag)
	}
	got, directive := completion(cmd, nil, "")
	if len(got) != len(validMeasurementTypes) {
		t.Fatalf("got %d completions, want %d", len(got), len(validMeasurementTypes))
	}
	if directive != cobra.ShellCompDirectiveNoFileComp {
		t.Fatalf("unexpected directive %v", directive)
	}
}

func TestBuilder_HostCompletionOnlyForFirstArg(t *testing.T) {
	cmd := Builder()
	got, directive := cmd.ValidArgsFunction(cmd, []string{"host:27017"}, "")
	if got != nil || directive != cobra.ShellCompDirectiveNoFileComp {
		t.Fatalf("expected no completion after the first arg, got %v %v", got, directive)
	}
}
