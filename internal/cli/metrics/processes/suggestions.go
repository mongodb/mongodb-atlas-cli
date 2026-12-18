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
	"fmt"
	"slices"
	"strings"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/api"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/flag"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/suggest"
	atlasv2 "go.mongodb.org/atlas-sdk/v20250312029/admin"
)

const (
	processMeasurementsOperationID = "getGroupProcessMeasurements"
	diskMeasurementsOperationID    = "getGroupProcessDiskMeasurements"
	measurementParam               = "m"
	invalidMetricNameErrorCode     = "INVALID_METRIC_NAME"
)

// ValidateMeasurementTypes fails before calling the API when --type holds a disk
// measurement, which only "atlas metrics disks describe" returns.
// Other names go to the API unchanged so the CLI never blocks a metric that is
// newer than its copy of the OpenAPI spec.
func (opts *Opts) ValidateMeasurementTypes() error {
	processTypes := api.ParameterEnum(processMeasurementsOperationID, measurementParam)
	diskTypes := api.ParameterEnum(diskMeasurementsOperationID, measurementParam)

	var errs []error
	for _, t := range opts.MeasurementType {
		if slices.Contains(diskTypes, t) && !slices.Contains(processTypes, t) {
			errs = append(errs, fmt.Errorf("--%s %s is a disk measurement, which 'atlas metrics processes' doesn't return; run 'atlas metrics disks describe <hostname:port> <diskName> --%s %s' instead",
				flag.TypeFlag, t, flag.TypeFlag, t))
		}
	}
	return errors.Join(errs...)
}

// withSuggestions adds the closest valid names from the OpenAPI spec to an
// INVALID_METRIC_NAME error. Other errors, and names with no close match, are left as they are.
func withSuggestions(err error, types []string) error {
	if !atlasv2.IsErrorCode(err, invalidMetricNameErrorCode) {
		return err
	}

	valid := api.ParameterEnum(processMeasurementsOperationID, measurementParam)
	var hints []string
	for _, t := range types {
		if slices.Contains(valid, t) {
			continue
		}
		if s := suggest.Closest(t, valid); len(s) > 0 {
			hints = append(hints, fmt.Sprintf("--%s %s is not a valid process measurement; did you mean %s?",
				flag.TypeFlag, t, strings.Join(s, ", ")))
		}
	}
	if len(hints) == 0 {
		return err
	}
	return fmt.Errorf("%w\n%s", err, strings.Join(hints, "\n"))
}
