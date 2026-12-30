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
	"slices"
	"strings"

	atlasv2 "go.mongodb.org/atlas-sdk/v20261209001/admin"
)

const invalidMetricNameErrorCode = "INVALID_METRIC_NAME"

// secondaryOnlyTypes are the measurements Atlas only reports for secondaries. On any
// other process the API rejects them with INVALID_METRIC_NAME, which reads like a typo.
var secondaryOnlyTypes = []string{
	"OPLOG_REPLICATION_LAG_TIME",
	"OPLOG_SLAVE_LAG_MASTER_TIME",
	"OPLOG_MASTER_LAG_TIME_DIFF",
}

// withSecondaryOnlyHint explains an INVALID_METRIC_NAME error that names a secondary-only
// measurement, and returns any other error unchanged.
func withSecondaryOnlyHint(err error, requestedTypes []string) error {
	apiErr, ok := atlasv2.AsError(err)
	if !ok || apiErr.GetErrorCode() != invalidMetricNameErrorCode || !namesSecondaryOnlyType(apiErr.GetParameters()) {
		return err
	}

	var requested []string
	for _, t := range requestedTypes {
		if slices.Contains(secondaryOnlyTypes, t) {
			requested = append(requested, t)
		}
	}
	verb := "is"
	if len(requested) > 1 {
		verb = "are"
	}
	return fmt.Errorf("%w\n%s %s only reported by replica set secondaries", err, strings.Join(requested, ", "), verb)
}

func namesSecondaryOnlyType(params []any) bool {
	for _, p := range params {
		if s, ok := p.(string); ok && slices.Contains(secondaryOnlyTypes, s) {
			return true
		}
	}
	return false
}
