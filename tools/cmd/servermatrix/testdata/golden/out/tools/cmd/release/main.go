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

func platforms(version string) []*Platform {
	return []*Platform{
		newPlatform(version, "x86_64", "linux", "Debian 12, 13, 99 / Ubuntu 22.04, 24.04, 26.04 (x86_64)", []string{"deb"}),
		newPlatform(version, "arm64", "linux", "Debian 12, 13, 99 / Ubuntu 22.04, 24.04, 26.04 (arm64)", []string{"deb"}),
		newPlatform(version, "x86_64", "linux", "Red Hat + CentOS 8, 9, 10 / SUSE 15, 16 / Amazon Linux 2023 (x86_64)", []string{"rpm"}),
		newPlatform(version, "arm64", "linux", "Red Hat + CentOS 8, 9, 10 / SUSE 15, 16 / Amazon Linux 2023 (arm64)", []string{"rpm"}),
	}
}
