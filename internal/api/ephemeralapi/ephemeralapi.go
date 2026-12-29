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

// Package ephemeralapi creates Atlas Ephemeral clusters through the generated API command
// definitions, since atlas-sdk-go has no Ephemeral cluster client. The endpoint is
// unauthenticated, so callers don't need a profile or a login.
package ephemeralapi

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
	shared_api "github.com/mongodb/mongodb-atlas-cli/atlascli/tools/shared/api"
)

// createOperationID must match api.Commands. It isn't compiler checked, so a test covers it.
const (
	createOperationID = "createEphemeralCluster"
	jsonFormat        = "json"
)

var (
	// ErrRateLimited is returned when the API responds 429.
	ErrRateLimited = errors.New("too many Ephemeral clusters were created recently, wait a few minutes and try again")

	ErrCommandNotFound = errors.New("api command not found")
	ErrNoVersions      = errors.New("api command has no versions")
	ErrMissingExecutor = errors.New("command executor is nil")
)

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

// CreateOptions are the supported create request fields.
type CreateOptions struct {
	// Name is the cluster name. When empty, Atlas uses its default name.
	Name string
}

type createRequest struct {
	ClusterName string `json:"clusterName,omitempty"`
}

// findCommand looks up a command by its operation ID in the generated definitions.
func findCommand(operationID string) (shared_api.Command, error) {
	for _, group := range api.Commands {
		for _, command := range group.Commands {
			if command.OperationID == operationID {
				return command, nil
			}
		}
	}

	return shared_api.Command{}, fmt.Errorf("%w: %q", ErrCommandNotFound, operationID)
}

// NewCreateCommandRequest builds the createEphemeralCluster request.
func NewCreateCommandRequest(o CreateOptions) (api.CommandRequest, error) {
	command, err := findCommand(createOperationID)
	if err != nil {
		return api.CommandRequest{}, err
	}

	// The endpoint only has a preview version, which sorts last.
	nVersions := len(command.Versions)
	if nVersions == 0 {
		return api.CommandRequest{}, fmt.Errorf("%w: %q", ErrNoVersions, command.OperationID)
	}

	body, err := json.Marshal(createRequest{ClusterName: o.Name})
	if err != nil {
		return api.CommandRequest{}, err
	}

	return api.CommandRequest{
		Command: command,
		Content: bytes.NewReader(body),
		Format:  jsonFormat,
		// Executor.SetContentType would derive this, but it is needed for direct conversion.
		ContentType: jsonFormat,
		Parameters:  map[string][]string{},
		Version:     command.Versions[nVersions-1].Version,
	}, nil
}

// Create creates an Ephemeral cluster and returns as soon as the API responds, usually while
// the cluster is still provisioning.
func Create(ctx context.Context, executor api.CommandExecutor, o CreateOptions) (*Cluster, error) {
	if executor == nil {
		return nil, ErrMissingExecutor
	}

	commandRequest, err := NewCreateCommandRequest(o)
	if err != nil {
		return nil, err
	}

	response, err := executor.ExecuteCommand(ctx, commandRequest)
	if err != nil {
		return nil, err
	}
	defer response.Output.Close()

	if !response.IsSuccess {
		if response.HTTPCode == http.StatusTooManyRequests {
			return nil, ErrRateLimited
		}

		body, _ := io.ReadAll(response.Output)
		return nil, fmt.Errorf("failed to create Ephemeral cluster (HTTP %d): %s", response.HTTPCode, body)
	}

	var result Cluster
	if err := json.NewDecoder(response.Output).Decode(&result); err != nil {
		return nil, err
	}

	return &result, nil
}
