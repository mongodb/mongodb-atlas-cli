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
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/iancoleman/strcase"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/shared/api"
)

// errBodyNotSimple signals that a request body schema cannot be flattened
// into a set of flags. Commands with such bodies fall back to --file/stdin.
//
// A body is "simple" when it contains only scalars, objects and arrays of
// scalars. It is not simple when it contains an array of objects, a
// oneOf/anyOf, a free-form map (additionalProperties) or a schema-less value.
var errBodyNotSimple = errors.New("request body is not simple")

// flattenBodySchema flattens a request body schema into flags.
//
// Flag names are derived from the JSON path: nested objects flatten with '-',
// camelCase becomes kebab-case, and arrays become repeatable flags. For
// example the property `serviceAccount.roles` becomes `--service-account-role`
// and can be repeated.
func flattenBodySchema(schemaRef *openapi3.SchemaRef) ([]api.Parameter, error) {
	parameters, err := flattenSchema(schemaRef, nil, true)
	if err != nil {
		return nil, err
	}

	// Sort by JSON path so the generated output is deterministic.
	sort.Slice(parameters, func(i, j int) bool {
		return parameters[i].Property < parameters[j].Property
	})

	return parameters, nil
}

// flattenSchema flattens a schema at the given JSON path into parameters.
// required is true when every object on the path lists the child property as required.
func flattenSchema(schemaRef *openapi3.SchemaRef, path []string, required bool) ([]api.Parameter, error) {
	if schemaRef == nil || schemaRef.Value == nil {
		return nil, errBodyNotSimple
	}

	schema := schemaRef.Value

	// Unions of schemas cannot be expressed as a fixed flag set.
	if len(schema.OneOf) > 0 || len(schema.AnyOf) > 0 {
		return nil, errBodyNotSimple
	}

	// allOf merges: flatten every member as if their properties were combined.
	if len(schema.AllOf) > 0 {
		parameters := make([]api.Parameter, 0)
		for _, member := range schema.AllOf {
			memberParameters, err := flattenSchema(member, path, required)
			if err != nil {
				return nil, err
			}
			parameters = append(parameters, memberParameters...)
		}
		return dedupeParameters(parameters)
	}

	switch {
	case schema.Type.Is("object"):
		return flattenObject(schema, path, required)
	case schema.Type.Is("array"):
		return flattenArray(schema, path, required)
	default:
		return flattenScalar(schema, path, required, false)
	}
}

func flattenObject(schema *openapi3.Schema, path []string, required bool) ([]api.Parameter, error) {
	// Free-form maps (additionalProperties) have no fixed flag set.
	if schema.AdditionalProperties.Schema != nil || (schema.AdditionalProperties.Has != nil && *schema.AdditionalProperties.Has) {
		return nil, errBodyNotSimple
	}

	if len(schema.Properties) == 0 {
		// An object without properties is free-form (or empty); it cannot be
		// described by flags, except at the root where it is simply empty.
		if len(path) == 0 {
			return nil, nil
		}
		return nil, errBodyNotSimple
	}

	// Collect property names so the walk is deterministic.
	names := make([]string, 0, len(schema.Properties))
	for name := range schema.Properties {
		names = append(names, name)
	}
	sort.Strings(names)

	parameters := make([]api.Parameter, 0, len(names))
	for _, name := range names {
		childRequired := required && slices.Contains(schema.Required, name)
		childParameters, err := flattenSchema(schema.Properties[name], append(path, name), childRequired)
		if err != nil {
			return nil, err
		}
		parameters = append(parameters, childParameters...)
	}

	return dedupeParameters(parameters)
}

func flattenArray(schema *openapi3.Schema, path []string, required bool) ([]api.Parameter, error) {
	if schema.Items == nil || schema.Items.Value == nil {
		return nil, errBodyNotSimple
	}

	items := schema.Items.Value

	// Arrays of objects cannot be reduced to a flag set.
	if items.Type.Is("object") || items.Type.Is("array") || len(items.AllOf) > 0 {
		return nil, errBodyNotSimple
	}

	// Arrays of oneOf/anyOf cannot either.
	if len(items.OneOf) > 0 || len(items.AnyOf) > 0 {
		return nil, errBodyNotSimple
	}

	parameters, err := flattenScalar(items, path, required, true)
	if err != nil {
		return nil, err
	}

	// Prefer the description of the array itself over the one of its items.
	if schema.Description != "" {
		description, err := Clean(schema.Description)
		if err != nil {
			return nil, fmt.Errorf("failed to clean description: %w", err)
		}
		parameters[0].Description = description
	}

	return parameters, nil
}

func flattenScalar(schema *openapi3.Schema, path []string, required bool, isArray bool) ([]api.Parameter, error) {
	concreteType, err := scalarConcreteType(schema)
	if err != nil {
		return nil, err
	}

	property := strings.Join(path, ".")
	flagName := flagNameForPath(path)

	description, err := Clean(schema.Description)
	if err != nil {
		return nil, fmt.Errorf("failed to clean description: %w", err)
	}

	return []api.Parameter{{
		Name:        flagName,
		Description: description,
		Required:    required,
		Type: api.ParameterType{
			IsArray: isArray,
			Type:    concreteType,
		},
		Property: property,
	}}, nil
}

func scalarConcreteType(schema *openapi3.Schema) (api.ParameterConcreteType, error) {
	switch {
	case schema.Type.Is("string"):
		return api.TypeString, nil
	case schema.Type.Is("integer"):
		return api.TypeInt, nil
	case schema.Type.Is("boolean"):
		return api.TypeBool, nil
	case schema.Type.Is("number"):
		return api.TypeFloat, nil
	default:
		return "", errBodyNotSimple
	}
}

// flagNameForPath converts a JSON path into a flag name: each segment becomes
// kebab-case and segments are joined with '-'.
func flagNameForPath(path []string) string {
	segments := make([]string, 0, len(path))
	for _, segment := range path {
		segments = append(segments, strcase.ToKebab(segment))
	}
	return strings.Join(segments, "-")
}

// dedupeParameters merges parameters that share a JSON path (which can happen
// through allOf merges). Conflicting types or requiredness make the body not simple.
func dedupeParameters(parameters []api.Parameter) ([]api.Parameter, error) {
	byProperty := make(map[string]api.Parameter)
	result := make([]api.Parameter, 0, len(parameters))

	for _, parameter := range parameters {
		existing, ok := byProperty[parameter.Property]
		if !ok {
			byProperty[parameter.Property] = parameter
			result = append(result, parameter)
			continue
		}

		if existing.Type != parameter.Type || existing.Required != parameter.Required || existing.Name != parameter.Name {
			return nil, errBodyNotSimple
		}
	}

	return result, nil
}
