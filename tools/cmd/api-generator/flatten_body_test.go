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

package main

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/shared/api"
	"github.com/stretchr/testify/require"
)

func schemaRef(t *testing.T, jsonSchema string) *openapi3.SchemaRef {
	t.Helper()

	var ref openapi3.SchemaRef
	require.NoError(t, ref.UnmarshalJSON([]byte(jsonSchema)))

	return &ref
}

func TestFlattenBodySchemaScalars(t *testing.T) {
	ref := schemaRef(t, `{
		"type": "object",
		"required": ["name"],
		"properties": {
			"name":       {"type": "string"},
			"diskSizeGB": {"type": "integer"},
			"enabled":    {"type": "boolean"},
			"ratio":      {"type": "number"}
		}
	}`)

	parameters, err := flattenBodySchema(ref)
	require.NoError(t, err)
	require.Equal(t, []api.Parameter{
		{Name: "disk-size-gb", Required: false, Type: api.ParameterType{Type: api.TypeInt}, Property: "diskSizeGB"},
		{Name: "enabled", Required: false, Type: api.ParameterType{Type: api.TypeBool}, Property: "enabled"},
		{Name: "name", Required: true, Type: api.ParameterType{Type: api.TypeString}, Property: "name"},
		{Name: "ratio", Required: false, Type: api.ParameterType{Type: api.TypeFloat}, Property: "ratio"},
	}, parameters)
}

func TestFlattenBodySchemaNestedObjectsAndArrays(t *testing.T) {
	ref := schemaRef(t, `{
		"type": "object",
		"required": ["apiKey"],
		"properties": {
			"apiKey": {
				"type": "object",
				"required": ["desc"],
				"properties": {
					"desc":  {"type": "string"},
					"roles": {
						"type": "array",
						"items": {"type": "string"},
						"description": "List of `+"`"+`role`+"`"+` names."
					}
				}
			}
		}
	}`)

	parameters, err := flattenBodySchema(ref)
	require.NoError(t, err)
	require.Equal(t, []api.Parameter{
		{Name: "api-key-desc", Required: true, Type: api.ParameterType{Type: api.TypeString}, Property: "apiKey.desc"},
		{
			Name:        "api-key-roles",
			Description: "List of role names.",
			Type:        api.ParameterType{IsArray: true, Type: api.TypeString},
			Property:    "apiKey.roles",
		},
	}, parameters)
}

func TestFlattenBodySchemaArrayOfObjectsIsNotSimple(t *testing.T) {
	ref := schemaRef(t, `{
		"type": "object",
		"properties": {
			"replicationSpecs": {
				"type": "array",
				"items": {
					"type": "object",
					"properties": {
						"regionName": {"type": "string"}
					}
				}
			}
		}
	}`)

	_, err := flattenBodySchema(ref)
	require.ErrorIs(t, err, errBodyNotSimple)
}

func TestFlattenBodySchemaOneOfIsNotSimple(t *testing.T) {
	ref := schemaRef(t, `{
		"oneOf": [
			{"type": "object", "properties": {"name": {"type": "string"}}},
			{"type": "object", "properties": {"id": {"type": "string"}}}
		]
	}`)

	_, err := flattenBodySchema(ref)
	require.ErrorIs(t, err, errBodyNotSimple)
}

func TestFlattenBodySchemaFreeFormMapIsNotSimple(t *testing.T) {
	ref := schemaRef(t, `{
		"type": "object",
		"properties": {
			"labels": {
				"type": "object",
				"additionalProperties": {"type": "string"}
			}
		}
	}`)

	_, err := flattenBodySchema(ref)
	require.ErrorIs(t, err, errBodyNotSimple)
}

func TestFlattenBodySchemaAllOfMerges(t *testing.T) {
	ref := schemaRef(t, `{
		"allOf": [
			{"type": "object", "required": ["name"], "properties": {"name": {"type": "string"}}},
			{"type": "object", "properties": {"description": {"type": "string"}}}
		]
	}`)

	parameters, err := flattenBodySchema(ref)
	require.NoError(t, err)
	require.Equal(t, []api.Parameter{
		{Name: "description", Required: false, Type: api.ParameterType{Type: api.TypeString}, Property: "description"},
		{Name: "name", Required: true, Type: api.ParameterType{Type: api.TypeString}, Property: "name"},
	}, parameters)
}

func TestFlattenBodySchemaEmptyObject(t *testing.T) {
	ref := schemaRef(t, `{"type": "object"}`)

	parameters, err := flattenBodySchema(ref)
	require.NoError(t, err)
	require.Empty(t, parameters)
}

func TestFlagNameForPath(t *testing.T) {
	require.Equal(t, "name", flagNameForPath([]string{"name"}))
	require.Equal(t, "api-key-desc", flagNameForPath([]string{"apiKey", "desc"}))
	require.Equal(t, "disk-size-gb", flagNameForPath([]string{"diskSizeGB"}))
}
