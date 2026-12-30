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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/api"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/cli"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/cli/require"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/flag"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/usage"
	shared_api "github.com/mongodb/mongodb-atlas-cli/atlascli/tools/shared/api"
	"github.com/spf13/cobra"
)

const (
	createOperationID = "createEphemeralCluster"
	// The API returns only the pause time (expiresAt, 2 days after creation). Atlas deletes the
	// cluster 7 days after creation, as documented for createEphemeralCluster.
	deleteAfterPause = 5 * 24 * time.Hour
)

var ErrRateLimited = errors.New("too many Ephemeral clusters were created recently, wait a few minutes and try again")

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

// Cluster is the API's response to creating an Ephemeral cluster.
type Cluster struct {
	ClaimURL  string `json:"claimUrl,omitempty"`
	ClusterID string `json:"clusterId,omitempty"`
	// ConnectionString includes the database user's password. Only the create response returns it.
	ConnectionString string `json:"connectionString,omitempty"`
	// ExpiresAt is when Atlas pauses the cluster unless it's claimed.
	ExpiresAt      *time.Time `json:"expiresAt,omitempty"`
	Status         string     `json:"status,omitempty"`
	TermsOfService string     `json:"termsOfService,omitempty"`
}

type CreateOpts struct {
	cli.PreRunOpts
	cli.OutputOpts
	name     string
	executor api.CommandExecutor
	now      func() time.Time
}

// createOutput adds the text output's dates to the API response. --output json returns only the API's fields.
type createOutput struct {
	*Cluster
	Pauses  string `json:"-"`
	Deleted string `json:"-"`
}

func (opts *CreateOpts) initExecutor() error {
	var err error
	opts.executor, err = api.NewDefaultExecutor(api.NewFormatter())
	return err
}

func (opts *CreateOpts) Run(ctx context.Context) error {
	c, err := Create(ctx, opts.executor, opts.name)
	if err != nil {
		return err
	}

	out := &createOutput{Cluster: c}
	if c.ExpiresAt != nil {
		out.Pauses = describeTime(*c.ExpiresAt, opts.now())
		out.Deleted = describeTime(c.ExpiresAt.Add(deleteAfterPause), opts.now())
	}
	return opts.Print(out)
}

// Create creates an Ephemeral cluster without authentication and returns as soon as the API
// responds, usually while the cluster is still provisioning. An empty name uses Atlas's default.
// The versioned SDK has no Ephemeral cluster client, so this goes through the atlas api executor.
func Create(ctx context.Context, executor api.CommandExecutor, name string) (*Cluster, error) {
	body, err := json.Marshal(struct {
		ClusterName string `json:"clusterName,omitempty"`
	}{name})
	if err != nil {
		return nil, err
	}

	response, err := executor.ExecuteCommand(ctx, api.CommandRequest{
		Command:     createCommand(),
		Content:     bytes.NewReader(body),
		Format:      "json",
		ContentType: "json",
		Version:     shared_api.NewPreviewVersion(),
	})
	if err != nil {
		return nil, err
	}
	defer response.Output.Close()

	if response.HTTPCode == http.StatusTooManyRequests {
		return nil, ErrRateLimited
	}
	if !response.IsSuccess {
		b, _ := io.ReadAll(response.Output)
		return nil, fmt.Errorf("failed to create Ephemeral cluster (HTTP %d): %s", response.HTTPCode, b)
	}

	var c Cluster
	if err := json.NewDecoder(response.Output).Decode(&c); err != nil {
		return nil, err
	}
	return &c, nil
}

func createCommand() shared_api.Command {
	for _, group := range api.Commands {
		for _, command := range group.Commands {
			if command.OperationID == createOperationID {
				return command
			}
		}
	}
	return shared_api.Command{}
}

// describeTime formats t as its UTC date and how far it is from now, for example "2027-01-22 (in 48 hours)".
func describeTime(t, now time.Time) string {
	const day = 24 * time.Hour
	date := t.UTC().Format(time.DateOnly)
	d := t.Sub(now).Round(time.Hour)
	if d <= 2*day {
		return fmt.Sprintf("%s (in %d hours)", date, int(d.Hours()))
	}
	return fmt.Sprintf("%s (in %d days)", date, int(d.Round(day)/day))
}

// atlas clusters ephemeral create [--name name].
func CreateBuilder() *cobra.Command {
	opts := &CreateOpts{now: time.Now}
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create an Atlas Ephemeral cluster without an Atlas account or API keys.",
		Long: `Prints the cluster ID, a ready-to-use connection string and a claim URL. The connection string includes the password for an automatically generated database user, and Atlas returns that password only once, so save it. Treat the connection string, claim URL and cluster ID as secrets.

The cluster runs on AWS us-east-1 and accepts connections from any IP address. Until you claim it, you can read and write data but can't scale the cluster, add database users or restrict IP access.

Unless you claim the cluster, Atlas pauses it 48 hours after creation and deletes it 7 days after creation. To keep it, a person must open the claim URL in a browser and sign in to Atlas.

To connect this cluster to your application, review driver connection documentation here: https://www.mongodb.com/docs/drivers/ Other tools to work with your cluster can be found here: https://www.mongodb.com/docs/tools-and-connectors/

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
