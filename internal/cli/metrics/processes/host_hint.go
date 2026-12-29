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

	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/pointer"
	atlasv2 "go.mongodb.org/atlas-sdk/v20261209001/admin"
)

const (
	invalidMetricNameErrorCode = "INVALID_METRIC_NAME"
	configServerTypeName       = "SHARD_CONFIG"
	maxProcessesPerPage        = 500
)

// secondaryOnlyTypes are the measurements Atlas only reports for secondaries. On any
// other process the API rejects them with INVALID_METRIC_NAME, which reads like a typo.
var secondaryOnlyTypes = []string{
	"OPLOG_REPLICATION_LAG_TIME",
	"OPLOG_SLAVE_LAG_MASTER_TIME",
	"OPLOG_MASTER_LAG_TIME_DIFF",
}

var secondaryTypeNames = []string{"REPLICA_SECONDARY", "SHARD_SECONDARY"}

// withHostHint explains an INVALID_METRIC_NAME error caused by asking a process that
// isn't a secondary for a secondary-only measurement. It looks the process up only on
// this error path, and returns err unchanged when the error has any other cause.
func (opts *Opts) withHostHint(err error, processID string) error {
	apiErr, ok := atlasv2.AsError(err)
	if !ok || apiErr.GetErrorCode() != invalidMetricNameErrorCode || !namesSecondaryOnlyType(apiErr.GetParameters()) {
		return err
	}

	var requested []string
	for _, t := range opts.MeasurementType {
		if slices.Contains(secondaryOnlyTypes, t) {
			requested = append(requested, t)
		}
	}
	metrics := strings.Join(requested, ", ")

	var hint string
	processes, listErr := opts.store.Processes(&atlasv2.ListGroupProcessesApiParams{
		GroupId:      opts.ConfigProjectID(),
		ItemsPerPage: pointer.Get(maxProcessesPerPage),
	})
	if listErr != nil {
		hint = fmt.Sprintf("%s is only reported by secondaries. Run 'atlas processes list' and retry against a process with typeName %s",
			metrics, strings.Join(secondaryTypeNames, " or "))
	} else {
		hint = hostHint(metrics, processID, processes.GetResults())
	}
	if hint == "" {
		return err
	}
	return fmt.Errorf("%w\n%s", err, hint)
}

// hostHint returns the next step for a process that rejected a secondary-only measurement,
// or "" when the process is a secondary and the rejection has some other cause.
func hostHint(metrics, processID string, processes []atlasv2.ApiHostViewAtlas) string {
	i := slices.IndexFunc(processes, func(p atlasv2.ApiHostViewAtlas) bool { return p.GetId() == processID })
	if i < 0 {
		return fmt.Sprintf("%s is only reported by secondaries, and %s isn't in this project's process list. Run 'atlas processes list' and retry against a process with typeName %s",
			metrics, processID, strings.Join(secondaryTypeNames, " or "))
	}
	host := processes[i]
	typeName := host.GetTypeName()
	if slices.Contains(secondaryTypeNames, typeName) {
		return ""
	}

	replicaSet := host.GetReplicaSetName()
	if replicaSet == "" {
		return fmt.Sprintf("%s is only reported by secondaries. %s is %s and isn't part of a replica set, so it has no replication lag to report",
			metrics, processID, typeName)
	}

	// The API reports every config server member as SHARD_CONFIG without saying which one is
	// the primary, so for config servers suggest the other members of the same replica set.
	wanted := secondaryTypeNames
	if typeName == configServerTypeName {
		wanted = []string{configServerTypeName}
	}
	var candidates []string
	for _, p := range processes {
		if p.GetId() != processID && p.GetReplicaSetName() == replicaSet && slices.Contains(wanted, p.GetTypeName()) {
			candidates = append(candidates, p.GetId())
		}
	}

	switch {
	case typeName == configServerTypeName && len(candidates) == 0:
		return fmt.Sprintf("%s is only reported by secondaries, and %s isn't currently a secondary of config server replica set %s",
			metrics, processID, replicaSet)
	case typeName == configServerTypeName:
		return fmt.Sprintf("%s is only reported by secondaries, and %s isn't currently a secondary of config server replica set %s. Retry against another member: %s",
			metrics, processID, replicaSet, strings.Join(candidates, ", "))
	case len(candidates) == 0:
		return fmt.Sprintf("%s is only reported by secondaries, and %s is %s. No secondary of replica set %s was found; run 'atlas processes list' to check its members",
			metrics, processID, typeName, replicaSet)
	default:
		return fmt.Sprintf("%s is only reported by secondaries, and %s is %s. Retry against a secondary of replica set %s: %s",
			metrics, processID, typeName, replicaSet, strings.Join(candidates, ", "))
	}
}

func namesSecondaryOnlyType(params []any) bool {
	for _, p := range params {
		if s, ok := p.(string); ok && slices.Contains(secondaryOnlyTypes, s) {
			return true
		}
	}
	return false
}
