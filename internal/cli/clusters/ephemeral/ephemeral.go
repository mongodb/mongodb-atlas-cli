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

package ephemeral

import (
	"github.com/spf13/cobra"
)

// previewNote marks the group as preview until the Ephemeral clusters API reaches GA.
const previewNote = `This command is in preview because the Ephemeral clusters API is in public preview. Its output might change.`

func Builder() *cobra.Command {
	const use = "ephemeral"
	cmd := &cobra.Command{
		Use:   use,
		Short: "Create and check Atlas Ephemeral clusters.",
		Long: `An Ephemeral cluster is a temporary Free cluster (M0) that you can create and connect to without an Atlas account or API keys. Use one when you, an AI coding agent, or a script needs a database right away.

Atlas pauses an Ephemeral cluster 48 hours after creation and deletes it after 7 days unless you claim it. Claiming converts it to a standard Free cluster in your Atlas organization.

` + previewNote,
		Annotations: map[string]string{
			// Skipped by the breaking change validator while the API is in preview.
			"preview": "true",
		},
	}

	cmd.AddCommand(
		CreateBuilder(),
	)

	return cmd
}
