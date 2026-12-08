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

package main

import (
	"testing"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/cmd/genevergreen/generate"
	"github.com/stretchr/testify/assert"
)

func TestNewPRText(t *testing.T) {
	tests := map[string]struct {
		res  result
		want prText
	}{
		"unchanged": {
			res:  result{Matrix: generate.ServerMatrix{"9.0": {"rhel80"}}},
			want: prText{},
		},
		"new version": {
			res: result{
				Matrix:        generate.ServerMatrix{"9.0": {"rhel80"}, "9.1": {"amazon2023", "rhel90"}},
				AddedVersions: []string{"9.1"},
				AddedPairs:    []pair{{"9.1", "amazon2023"}, {"9.1", "rhel90"}},
			},
			want: prText{
				Title: "add MongoDB 9.1",
				Body: "### Added versions\n\n" +
					"- 9.1: amazon2023, rhel90\n\n" +
					"Feed SHA-256: `abc123`\n",
			},
		},
		"distros grouped across versions": {
			res: result{
				AddedPairs: []pair{{"7.0", "rhel10"}, {"8.0", "rhel10"}, {"8.0", "debian13"}},
			},
			want: prText{
				Title: "add debian13 to 8.0; add rhel10 to 7.0, 8.0",
				Body: "### Added distros\n\n" +
					"- debian13: 8.0\n" +
					"- rhel10: 7.0, 8.0\n\n" +
					"Feed SHA-256: `abc123`\n",
			},
		},
		"versions, distros, retirements and removals": {
			res: result{
				Matrix:        generate.ServerMatrix{"9.1": {"rhel90"}},
				AddedVersions: []string{"9.1"},
				AddedPairs:    []pair{{"8.0", "rhel10"}, {"9.1", "rhel90"}},
				RetiredPairs:  []pair{{"8.0", "debian12"}, {"9.0", "debian12"}},
				RemovedPairs:  []pair{{"7.0", "rhel10"}},
			},
			want: prText{
				Title: "add MongoDB 9.1; add rhel10 to 8.0; retire debian12 from 8.0, 9.0; remove rhel10 from 7.0",
				Body: "### Added versions\n\n" +
					"- 9.1: rhel90\n\n" +
					"### Added distros\n\n" +
					"- rhel10: 8.0\n\n" +
					"### Retired by the feed\n\n" +
					"- debian12: 8.0, 9.0\n\n" +
					"### Removed by exception\n\n" +
					"- rhel10: 7.0\n\n" +
					"Feed SHA-256: `abc123`\n",
			},
		},
		"new platforms": {
			res: result{
				AddedPairs: []pair{{"9.0", "debian14"}, {"9.0", "rhel11"}},
				Adopted:    []newDistro{{ID: "debian14", Template: "debian13", Codename: "forky"}, {ID: "rhel11", Template: "rhel10"}},
				NotAdopted: []notAdopted{{Target: "ubuntu2804", Reason: "ubuntu 28.04 is not in meta-release-lts"}},
			},
			want: prText{
				Title: "add debian14 to 9.0; add rhel11 to 9.0",
				Body: "### Added distros\n\n" +
					"- debian14: 9.0\n" +
					"- rhel11: 9.0\n\n" +
					"### New platforms\n\n" +
					"- debian14: copied from debian13, codename forky\n" +
					"- rhel11: copied from rhel10\n\n" +
					"### Not adopted, retried next run\n\n" +
					"- ubuntu2804: ubuntu 28.04 is not in meta-release-lts\n\n" +
					"Feed SHA-256: `abc123`\n",
			},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, newPRText(&tc.res, "abc123"))
		})
	}
}
