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
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	shared_api "github.com/mongodb/mongodb-atlas-cli/atlascli/tools/shared/api"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var errBodyFlagConflict = errors.New("cannot combine --file (or piped input) with body flags")

// addBodyParameters registers the request body fields as flags. Unlike URL and
// query parameters, required body fields are not marked as cobra-required:
// the user can satisfy the request through --file/stdin instead of flags.
func addBodyParameters(cmd *cobra.Command, parameters []shared_api.Parameter) error {
	for _, parameter := range parameters {
		if err := registerFlag(cmd, parameter); err != nil {
			return err
		}
	}

	return nil
}

// bodyInput builds the request body reader for a command.
//
// When the user set at least one body flag, the body is synthesized from the
// flags. Otherwise it falls back to the --file/stdin input. Setting both is
// an error.
func bodyInput(cmd *cobra.Command, apiCommand shared_api.Command) (io.ReadCloser, error) {
	bodyParameters := apiCommand.RequestParameters.BodyParameters

	if len(bodyParameters) > 0 {
		if anyBodyFlagChanged(cmd, bodyParameters) {
			fileChanged := cmd.Flags().Changed("file")
			stdinPiped, err := IsStdInPiped()
			if err != nil {
				return nil, err
			}
			if fileChanged || stdinPiped {
				return nil, errBodyFlagConflict
			}

			return bodyFromFlags(cmd, bodyParameters)
		}

		// No body flags set: fall back to --file/stdin, and point at the flags
		// when neither is provided.
		content, err := handleInput(cmd)
		if err != nil {
			return nil, fmt.Errorf("provide --file, piped input, or at least one body flag: %w", err)
		}
		return content, nil
	}

	return handleInput(cmd)
}

// anyBodyFlagChanged reports whether the user set at least one body flag.
func anyBodyFlagChanged(cmd *cobra.Command, bodyParameters []shared_api.Parameter) bool {
	for _, parameter := range bodyParameters {
		if f := cmd.Flags().Lookup(parameter.Name); f != nil && f.Changed {
			return true
		}
	}

	return false
}

// bodyFromFlags synthesizes the JSON request body from the body flags.
// Each flag contributes its value at the JSON path stored in Parameter.Property;
// nested objects are created on demand and arrays come from repeatable flags.
func bodyFromFlags(cmd *cobra.Command, bodyParameters []shared_api.Parameter) (io.ReadCloser, error) {
	root := make(map[string]any)

	for _, parameter := range bodyParameters {
		f := cmd.Flags().Lookup(parameter.Name)
		if f == nil || !f.Changed {
			continue
		}

		var rawValues []string
		if sliceValue, ok := f.Value.(pflag.SliceValue); ok {
			rawValues = sliceValue.GetSlice()
		} else {
			rawValues = []string{f.Value.String()}
		}

		value, err := convertFlagValues(rawValues, parameter.Type)
		if err != nil {
			return nil, fmt.Errorf("failed to parse value of flag --%s: %w", parameter.Name, err)
		}

		if err := setJSONPathValue(root, strings.Split(parameter.Property, "."), value); err != nil {
			return nil, fmt.Errorf("failed to set value of flag --%s: %w", parameter.Name, err)
		}
	}

	data, err := json.Marshal(root)
	if err != nil {
		return nil, fmt.Errorf("failed to build request body: %w", err)
	}

	return io.NopCloser(bytes.NewReader(data)), nil
}

func convertFlagValues(values []string, parameterType shared_api.ParameterType) (any, error) {
	if parameterType.IsArray {
		converted := make([]any, 0, len(values))
		for _, value := range values {
			scalar, err := convertFlagValue(value, parameterType.Type)
			if err != nil {
				return nil, err
			}
			converted = append(converted, scalar)
		}
		return converted, nil
	}

	if len(values) != 1 {
		return nil, fmt.Errorf("expected a single value, got %d", len(values))
	}

	return convertFlagValue(values[0], parameterType.Type)
}

func convertFlagValue(value string, concreteType shared_api.ParameterConcreteType) (any, error) {
	switch concreteType {
	case shared_api.TypeString:
		return value, nil
	case shared_api.TypeInt:
		intValue, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return nil, err
		}
		return intValue, nil
	case shared_api.TypeBool:
		boolValue, err := strconv.ParseBool(value)
		if err != nil {
			return nil, err
		}
		return boolValue, nil
	case shared_api.TypeFloat:
		floatValue, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return nil, err
		}
		return floatValue, nil
	default:
		return nil, fmt.Errorf("%w: %s", errUnsupportedType, concreteType)
	}
}

// setJSONPathValue sets value at the dotted JSON path inside target, creating
// intermediate objects on demand.
func setJSONPathValue(target map[string]any, path []string, value any) error {
	current := target
	for _, segment := range path[:len(path)-1] {
		next, ok := current[segment]
		if !ok {
			next = make(map[string]any)
			current[segment] = next
		}

		current, ok = next.(map[string]any)
		if !ok {
			return fmt.Errorf("conflicting types at '%s'", segment)
		}
	}

	leaf := path[len(path)-1]
	if _, exists := current[leaf]; exists {
		return fmt.Errorf("conflicting values at '%s'", leaf)
	}
	current[leaf] = value

	return nil
}
