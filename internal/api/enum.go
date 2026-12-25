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

package api

import "slices"

// ParameterEnum returns the values the OpenAPI spec allows for a query or URL
// parameter of an operation, or nil when the operation, parameter, or enum doesn't exist.
func ParameterEnum(operationID, parameterName string) []string {
	for _, group := range Commands {
		for _, command := range group.Commands {
			if command.OperationID != operationID {
				continue
			}
			params := slices.Concat(command.RequestParameters.QueryParameters, command.RequestParameters.URLParameters)
			for _, p := range params {
				if p.Name == parameterName {
					return p.Type.Enum
				}
			}
			return nil
		}
	}
	return nil
}
