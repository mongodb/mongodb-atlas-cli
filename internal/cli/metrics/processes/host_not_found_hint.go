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
	"fmt"

	atlasv2 "go.mongodb.org/atlas-sdk/v20261209001/admin"
)

const hostNotFoundErrorCode = "HOST_NOT_FOUND"

// withHostNotFoundHint tells the caller how to find valid process IDs when the API
// doesn't know the requested one, and returns any other error unchanged.
func withHostNotFoundHint(err error, projectID string) error {
	if !atlasv2.IsErrorCode(err, hostNotFoundErrorCode) {
		return err
	}
	return fmt.Errorf("%w\nRun 'atlas processes list --projectId %s' to get the hostname:port of each process in this project", err, projectID)
}
