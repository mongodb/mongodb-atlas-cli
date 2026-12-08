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

package generate

// distros - if updating this list verify build/ci/repo_config.yaml matches.
var distros = map[string]Platform{
	"amazon2023": {
		extension:     rpm,
		architectures: []string{x86_64, aarch64},
	},
	"debian12": {
		extension:     deb,
		architectures: []string{x86_64, arm64},
	},
	"debian13": {
		extension:     deb,
		architectures: []string{x86_64, arm64},
	},
	"debian99": {
		extension:     deb,
		architectures: []string{x86_64, arm64},
	},
}
