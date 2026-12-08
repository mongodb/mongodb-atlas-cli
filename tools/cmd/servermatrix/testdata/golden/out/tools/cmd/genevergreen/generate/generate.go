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

var (
	oses = []string{
		"debian12",
		"debian13",
		"debian99",
		"ubuntu26.04",
	}
	repos      = []string{"org", "enterprise"}
	postPkgImg = map[string]string{
		"ubuntu26.04": "ubuntu26.04-deb",
		"debian12":    "debian12-deb",
		"debian13":    "debian13-deb",
		"debian99":    "debian99-deb",
	}
	newOs = map[string]string{
		"ubuntu26.04":     "ubuntu2604",
		"debian12":        "debian12",
		"debian13":        "debian13",
		"debian99":        "debian99",
		"amazonlinux2023": "amazon2023",
	}
)
