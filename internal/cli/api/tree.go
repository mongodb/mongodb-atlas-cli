// Copyright 2025 MongoDB Inc
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package api

import (
	"sync"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/log"
	shared_api "github.com/mongodb/mongodb-atlas-cli/atlascli/tools/shared/api"
	"github.com/spf13/cobra"
)

// commandsByOperationID holds every generated command definition added to the
// cobra tree, indexed by operation ID. It replaces the former generated data
// table as the lookup for runtime consumers that need command definitions
// without going through the cobra tree: the watcher's request builder and the
// orgsapi helpers. It is populated by addAPICommand while the tree is built.
var commandsByOperationID = map[string]shared_api.Command{}

var ensureRegistryOnce sync.Once

// ensureRegistry populates the command registry by building the generated tree
// once, in case the CLI has not built it already through Builder.
func ensureRegistry() {
	ensureRegistryOnce.Do(func() {
		newAPICommandTree()
	})
}

// findCommand looks up a generated command definition by its operation ID.
func findCommand(operationID string) (shared_api.Command, bool) {
	ensureRegistry()

	command, ok := commandsByOperationID[operationID]
	return command, ok
}

// newAPICommandGroup builds the cobra command holding the generated commands of one tag.
// The generator decides the naming (camelCase for tag groups, kebab-case for curated groups).
func newAPICommandGroup(name, description string) *cobra.Command {
	shortDescription, longDescription := splitShortAndLongDescription(description)

	return &cobra.Command{
		Use:   name,
		Short: shortDescription,
		Long:  longDescription,
	}
}

// groupTitles maps the group IDs used by the generator to their help titles.
var groupTitles = map[string]string{
	"crud":       "CRUD",
	"actions":    "Actions",
	"components": "Components",
}

// ensureGroup registers a cobra group on the parent the first time it is used,
// so empty sections never show up in the help output.
func ensureGroup(parent *cobra.Command, id string) {
	for _, group := range parent.Groups() {
		if group.ID == id {
			return
		}
	}

	parent.AddGroup(&cobra.Group{ID: id, Title: groupTitles[id]})
}

// addAPIGroup attaches a nested group to its parent, registering its help
// section when needed.
func addAPIGroup(parent, child *cobra.Command) {
	if child.GroupID != "" {
		ensureGroup(parent, child.GroupID)
	}

	parent.AddCommand(child)
}

// addAPICommand converts a generated command definition into a cobra command
// and adds it to its group. The definition is also recorded in
// commandsByOperationID for runtime lookups. Conversion errors indicate a bug
// in the generation tool; the command is skipped with a warning, like the
// former data table interpretation did.
func addAPICommand(parent *cobra.Command, command shared_api.Command) {
	commandsByOperationID[command.OperationID] = command

	cobraCommand, err := convertAPIToCobraCommand(command)
	if err != nil {
		_, _ = log.Warningf("failed to add command for operationId: %s, err: %s", command.OperationID, err)
		return
	}

	cobraCommand.GroupID = command.GroupID
	if command.GroupID != "" {
		ensureGroup(parent, command.GroupID)
	}
	parent.AddCommand(cobraCommand)
}
