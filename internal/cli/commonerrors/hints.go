// Copyright 2022 MongoDB Inc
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

package commonerrors

import (
	"fmt"
	"slices"

	atlasv2 "go.mongodb.org/atlas-sdk/v20261209001/admin"
)

const (
	hostNotFoundErrorCode            = "HOST_NOT_FOUND"
	hostnameAndPortNotFoundErrorCode = "HOSTNAME_AND_PORT_NOT_FOUND"
	invalidMetricNameErrorCode       = "INVALID_METRIC_NAME"
)

// secondaryOnlyMetrics are valid measurements that Atlas only reports for secondaries.
// On any other process the API rejects them with INVALID_METRIC_NAME, which reads like a typo.
var secondaryOnlyMetrics = []string{
	"OPLOG_REPLICATION_LAG_TIME",
	"OPLOG_SLAVE_LAG_MASTER_TIME",
	"OPLOG_MASTER_LAG_TIME_DIFF",
}

func withHint(err error, hint string) error {
	if hint == "" {
		return err
	}
	return fmt.Errorf("%w\n%s", err, hint)
}

// hostNotFoundHint points to the command that lists valid process IDs. The API sends the
// requested host and the project ID as the error's parameters.
func hostNotFoundHint(err error) string {
	cmd := "atlas processes list"
	if params := errorParams(err); len(params) > 1 {
		if projectID, ok := params[1].(string); ok && projectID != "" {
			cmd += " --projectId " + projectID
		}
	}
	return fmt.Sprintf("Run '%s' to get the hostname:port of each process in this project", cmd)
}

func invalidMetricNameHint(err error) string {
	for _, p := range errorParams(err) {
		if name, ok := p.(string); ok && slices.Contains(secondaryOnlyMetrics, name) {
			return name + " is only reported by replica set secondaries"
		}
	}
	return ""
}

func errorParams(err error) []any {
	apiErr, ok := atlasv2.AsError(err)
	if !ok {
		return nil
	}
	return apiErr.GetParameters()
}
