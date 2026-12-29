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
	"context"
	"fmt"
	"time"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/api"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/api/ephemeralapi"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/cli"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/cli/require"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/flag"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/usage"
	"github.com/spf13/cobra"
)

// Atlas pauses an unclaimed cluster 48 hours after creation (expiresAt) and deletes it
// 7 days after creation.
const deleteAfterPause = 5 * 24 * time.Hour

const createTemplate = `Ephemeral cluster created successfully.
Cluster ID: {{.ClusterID}}
Status: {{.Status}}
Connection string: {{.ConnectionString}}
Pauses: {{.Pauses}}
Deleted: {{.Deleted}}
Claim URL: {{.ClaimURL}}

Save your connection string and claim URL now. The connection string includes your database password and will not be shown again.
To keep this cluster past 48 hours, open the claim URL in a browser and sign in to Atlas.
To check the status of your cluster: atlas clusters ephemeral status {{.ClusterID}}
`

type CreateOpts struct {
	cli.PreRunOpts
	cli.OutputOpts
	name     string
	executor api.CommandExecutor
	now      func() time.Time
}

// createOutput adds the text output's dates to the API response. --output json returns only the API's fields.
type createOutput struct {
	*ephemeralapi.Cluster
	Pauses  string `json:"-"`
	Deleted string `json:"-"`
}

func (opts *CreateOpts) initExecutor() error {
	var err error
	opts.executor, err = api.NewDefaultExecutor(api.NewFormatter())
	return err
}

func (opts *CreateOpts) Run(ctx context.Context) error {
	r, err := ephemeralapi.Create(ctx, opts.executor, ephemeralapi.CreateOptions{Name: opts.name})
	if err != nil {
		return err
	}
	return opts.Print(newCreateOutput(r, opts.now()))
}

func newCreateOutput(c *ephemeralapi.Cluster, now time.Time) *createOutput {
	out := &createOutput{Cluster: c}
	if c.ExpiresAt != nil {
		out.Pauses = describeTime(*c.ExpiresAt, now)
		out.Deleted = describeTime(c.ExpiresAt.Add(deleteAfterPause), now)
	}
	return out
}

// describeTime formats t as its UTC date and how far it is from now, for example "2027-01-22 (in 48 hours)".
func describeTime(t, now time.Time) string {
	const hoursPerDay = 24
	date := t.UTC().Format(time.DateOnly)
	hours := int(t.Sub(now).Round(time.Hour).Hours())
	switch {
	case hours <= 0:
		return date
	case hours == 1:
		return date + " (in 1 hour)"
	case hours <= 2*hoursPerDay:
		return fmt.Sprintf("%s (in %d hours)", date, hours)
	default:
		return fmt.Sprintf("%s (in %d days)", date, (hours+hoursPerDay/2)/hoursPerDay)
	}
}

// atlas clusters ephemeral create [--name name].
func CreateBuilder() *cobra.Command {
	opts := &CreateOpts{now: time.Now}
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create an Atlas Ephemeral cluster without an Atlas account or API keys.",
		Long: `Prints the cluster ID, a ready-to-use connection string and a claim URL. The connection string includes the password for an automatically generated database user, and Atlas returns that password only once, so save it.

The cluster runs on AWS us-east-1 and accepts connections from any IP address. Until you claim it, you can read and write data but can't scale the cluster, add database users or restrict IP access.

Unless you claim the cluster, Atlas pauses it 48 hours after creation and deletes it 7 days after creation. To keep it, a person must open the claim URL in a browser and sign in to Atlas.

` + previewNote,
		Args: require.NoArgs,
		Annotations: map[string]string{
			"output":  createTemplate,
			"preview": "true",
		},
		Example: `  # Create an Ephemeral cluster:
  atlas clusters ephemeral create

  # Create an Ephemeral cluster named my-app-db:
  atlas clusters ephemeral create --name my-app-db

  # Create an Ephemeral cluster and return JSON for a script or agent:
  atlas clusters ephemeral create --output json`,
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			return opts.PreRunE(
				opts.initExecutor,
				opts.InitOutput(cmd.OutOrStdout(), createTemplate),
			)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return opts.Run(cmd.Context())
		},
	}

	cmd.Flags().StringVar(&opts.name, flag.Name, "", usage.EphemeralClusterName)

	opts.AddOutputOptFlags(cmd)

	return cmd
}
