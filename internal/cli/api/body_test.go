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
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/api"
	shared_api "github.com/mongodb/mongodb-atlas-cli/atlascli/tools/shared/api"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func bodyCommand(t *testing.T, args string, parameters []shared_api.Parameter) (*cobra.Command, error) {
	t.Helper()

	cmd := new(cobra.Command)
	// The file flag is registered by convertAPIToCobraCommand for commands
	// with a request body; register it here so tests can pass --file.
	cmd.Flags().String("file", "", "")
	for _, parameter := range parameters {
		require.NoError(t, registerFlag(cmd, parameter))
	}
	err := cmd.ParseFlags(strings.Split(args, " "))
	return cmd, err
}

func TestBodyFromFlagsScalarsAndNesting(t *testing.T) {
	parameters := []shared_api.Parameter{
		{Name: "name", Type: shared_api.ParameterType{Type: shared_api.TypeString}, Property: "name"},
		{Name: "disk-size-gb", Type: shared_api.ParameterType{Type: shared_api.TypeInt}, Property: "diskSizeGB"},
		{Name: "enabled", Type: shared_api.ParameterType{Type: shared_api.TypeBool}, Property: "enabled"},
		{Name: "service-account-description", Type: shared_api.ParameterType{Type: shared_api.TypeString}, Property: "serviceAccount.description"},
		{Name: "service-account-name", Type: shared_api.ParameterType{Type: shared_api.TypeString}, Property: "serviceAccount.name"},
	}

	cmd, err := bodyCommand(t, "--name my-cluster --disk-size-gb 20 --enabled --service-account-description ci --service-account-name bot", parameters)
	require.NoError(t, err)

	reader, err := bodyFromFlags(cmd, parameters)
	require.NoError(t, err)

	data, err := io.ReadAll(reader)
	require.NoError(t, err)

	var body map[string]any
	require.NoError(t, json.Unmarshal(data, &body))
	require.Equal(t, map[string]any{
		"name":       "my-cluster",
		"diskSizeGB": float64(20),
		"enabled":    true,
		"serviceAccount": map[string]any{
			"description": "ci",
			"name":        "bot",
		},
	}, body)
}

func TestBodyFromFlagsArrays(t *testing.T) {
	parameters := []shared_api.Parameter{
		{Name: "roles", Type: shared_api.ParameterType{IsArray: true, Type: shared_api.TypeString}, Property: "roles"},
		{Name: "page-nums", Type: shared_api.ParameterType{IsArray: true, Type: shared_api.TypeInt}, Property: "pageNums"},
	}

	cmd, err := bodyCommand(t, "--roles ORG_OWNER --roles ORG_MEMBER --page-nums 1 --page-nums 2", parameters)
	require.NoError(t, err)

	reader, err := bodyFromFlags(cmd, parameters)
	require.NoError(t, err)

	data, err := io.ReadAll(reader)
	require.NoError(t, err)

	var body map[string]any
	require.NoError(t, json.Unmarshal(data, &body))
	require.Equal(t, map[string]any{
		"roles":    []any{"ORG_OWNER", "ORG_MEMBER"},
		"pageNums": []any{float64(1), float64(2)},
	}, body)
}

func TestBodyFromFlagsUnsetFlagsAreOmitted(t *testing.T) {
	parameters := []shared_api.Parameter{
		{Name: "name", Type: shared_api.ParameterType{Type: shared_api.TypeString}, Property: "name"},
		{Name: "description", Type: shared_api.ParameterType{Type: shared_api.TypeString}, Property: "description"},
	}

	cmd, err := bodyCommand(t, "--name my-cluster", parameters)
	require.NoError(t, err)

	reader, err := bodyFromFlags(cmd, parameters)
	require.NoError(t, err)

	data, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.JSONEq(t, `{"name": "my-cluster"}`, string(data))
}

func TestBodyInputConflictWithFile(t *testing.T) {
	parameters := []shared_api.Parameter{
		{Name: "name", Type: shared_api.ParameterType{Type: shared_api.TypeString}, Property: "name"},
	}

	cmd, err := bodyCommand(t, "--name my-cluster --file body.json", parameters)
	require.NoError(t, err)

	_, err = bodyInput(cmd, shared_api.Command{RequestParameters: shared_api.RequestParameters{BodyParameters: parameters}})
	require.ErrorIs(t, err, errBodyFlagConflict)
}

func TestBodyInputMissing(t *testing.T) {
	parameters := []shared_api.Parameter{
		{Name: "name", Type: shared_api.ParameterType{Type: shared_api.TypeString}, Property: "name"},
	}

	cmd, err := bodyCommand(t, "", parameters)
	require.NoError(t, err)

	_, err = bodyInput(cmd, shared_api.Command{RequestParameters: shared_api.RequestParameters{BodyParameters: parameters}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "provide --file, piped input, or at least one body flag")
}

func TestBodyFlagsToHTTPRequest(t *testing.T) {
	bodyParameters := []shared_api.Parameter{
		{Name: "name", Type: shared_api.ParameterType{Type: shared_api.TypeString}, Property: "name"},
		{Name: "database", Type: shared_api.ParameterType{Type: shared_api.TypeString}, Property: "database"},
		{Name: "collection-name", Type: shared_api.ParameterType{Type: shared_api.TypeString}, Property: "collectionName"},
	}
	apiCommand := shared_api.Command{
		OperationID: "createClusterSearchIndex",
		RequestParameters: shared_api.RequestParameters{
			URL: "/api/atlas/v2/groups/{groupId}/clusters/{clusterName}/search/indexes",
			URLParameters: []shared_api.Parameter{
				{Name: "groupId", Type: shared_api.ParameterType{Type: shared_api.TypeString}},
				{Name: "clusterName", Type: shared_api.ParameterType{Type: shared_api.TypeString}},
			},
			BodyParameters: bodyParameters,
			Verb:           "http.MethodPost",
		},
		Versions: []shared_api.CommandVersion{
			{
				Version:              shared_api.NewStableVersion(2024, 8, 5),
				RequestContentType:   "json",
				ResponseContentTypes: []string{"json"},
			},
		},
	}

	cmd, err := bodyCommand(t, "--groupId 32b6e34b3d91647abb20e7b8 --clusterName my-cluster --name idx --database db --collection-name col",
		append(apiCommand.RequestParameters.URLParameters, bodyParameters...))
	require.NoError(t, err)

	content, err := bodyInput(cmd, apiCommand)
	require.NoError(t, err)
	defer content.Close()

	apiVersion, err := shared_api.ParseVersion("2024-08-05")
	require.NoError(t, err)

	commandRequest, err := NewCommandRequestFromCobraCommand(cmd, apiCommand, content, "json", apiVersion)
	require.NoError(t, err)
	commandRequest.ContentType = "json"

	httpRequest, err := api.ConvertToHTTPRequest("https://cloud.mongodb.com", *commandRequest)
	require.NoError(t, err)

	require.Equal(t, "https://cloud.mongodb.com/api/atlas/v2/groups/32b6e34b3d91647abb20e7b8/clusters/my-cluster/search/indexes", httpRequest.URL.String())

	var body map[string]any
	require.NoError(t, json.NewDecoder(httpRequest.Body).Decode(&body))
	require.Equal(t, map[string]any{
		"name":           "idx",
		"database":       "db",
		"collectionName": "col",
	}, body)
}
