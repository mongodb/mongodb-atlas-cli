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

	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/flag"
)

// The rules below cover the --type values that AI agents most often guess wrong,
// based on INVALID_METRIC_NAME errors in CLI telemetry. Matching is by prefix
// because agents vary the suffix (for example SYSTEM_MEMORY_PERCENT_USED).

// wrongTypeSuggestions maps a wrong prefix to the valid names to suggest instead.
var wrongTypeSuggestions = []struct {
	prefix      string
	suggestions []string
}{
	{"OPCOUNTER_COMMAND", []string{"OPCOUNTER_CMD"}},
	{"LOGICAL_SIZE", []string{"DB_DATA_SIZE_TOTAL"}},
	{"MAX_SYSTEM_MEMORY_PERCENT", []string{"MAX_SYSTEM_MEMORY_USED", "MAX_SYSTEM_MEMORY_AVAILABLE"}},
	{"SYSTEM_MEMORY_PERCENT", []string{"SYSTEM_MEMORY_USED", "SYSTEM_MEMORY_AVAILABLE"}},
	{"CACHE_USAGE_USED", []string{"CACHE_USED_BYTES"}},
	{"CACHE_BYTES_USED", []string{"CACHE_USED_BYTES"}},
	{"CACHE_USAGE_DIRTY", []string{"CACHE_DIRTY_BYTES"}},
	{"SYSTEM_NETWORK_BYTES_IN", []string{"SYSTEM_NETWORK_IN"}},
	{"SYSTEM_NETWORK_BYTES_OUT", []string{"SYSTEM_NETWORK_OUT"}},
	{"REPLICATION_LAG", []string{"OPLOG_REPLICATION_LAG_TIME"}},
	{"MAX_CONNECTIONS", []string{"CONNECTIONS"}},
	{"MEM_RESIDENT", []string{"MEMORY_RESIDENT"}},
}

// wrongTypePrefixes rewrites a wrong word order or abbreviation into the valid one.
var wrongTypePrefixes = []struct {
	from, to string
}{
	{"MAX_NORMALIZED_SYSTEM_", "MAX_SYSTEM_NORMALIZED_"},
	{"NORMALIZED_SYSTEM_", "SYSTEM_NORMALIZED_"},
	{"OPERATION_EXECUTION_TIME_", "OP_EXECUTION_TIME_"},
}

// diskTypePrefixes are disk measurements, which only "atlas metrics disks describe" returns.
var diskTypePrefixes = []string{"DISK_PARTITION_", "MAX_DISK_PARTITION_", "DISK_QUEUE_"}

// ValidateMeasurementTypes fails before calling the API when --type holds a known wrong guess.
// Other unknown names still go to the API so a metric added there isn't blocked by the CLI.
func (opts *Opts) ValidateMeasurementTypes() error {
	var errs []error
	for _, t := range opts.MeasurementType {
		if err := checkMeasurementType(t); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func checkMeasurementType(t string) error {
	if slices.Contains(validMeasurementTypes, t) {
		return nil
	}

	for _, p := range diskTypePrefixes {
		if strings.HasPrefix(t, p) {
			return fmt.Errorf("--%s %s is a disk measurement, which 'atlas metrics processes' doesn't return; run 'atlas metrics disks describe <hostname:port> <diskName> --%s %s' instead",
				flag.TypeFlag, t, flag.TypeFlag, t)
		}
	}

	for _, r := range wrongTypeSuggestions {
		if strings.HasPrefix(t, r.prefix) {
			return didYouMean(t, r.suggestions)
		}
	}

	for _, r := range wrongTypePrefixes {
		if !strings.HasPrefix(t, r.from) {
			continue
		}
		rewritten := r.to + strings.TrimPrefix(t, r.from)
		if slices.Contains(validMeasurementTypes, rewritten) {
			return didYouMean(t, []string{rewritten})
		}
		candidates := matchingPrefix(rewritten)
		if len(candidates) == 0 {
			candidates = matchingPrefix(r.to)
		}
		return didYouMean(t, candidates)
	}

	return nil
}

func matchingPrefix(prefix string) []string {
	var out []string
	for _, v := range validMeasurementTypes {
		if strings.HasPrefix(v, prefix) {
			out = append(out, v)
		}
	}
	return out
}

func didYouMean(t string, suggestions []string) error {
	return fmt.Errorf("--%s %s is not a valid process measurement; did you mean %s?",
		flag.TypeFlag, t, strings.Join(suggestions, ", "))
}
