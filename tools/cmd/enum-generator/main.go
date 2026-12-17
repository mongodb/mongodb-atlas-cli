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

// enum-generator writes the enum values of a query parameter from the OpenAPI spec
// as a Go string slice, so hand-written commands can validate flags against the spec.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/format"
	"io"
	"os"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/spf13/cobra"
)

const header = `// Copyright 2026 MongoDB Inc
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

// Code generated using ` + "`make gen-api-commands`" + `. DO NOT EDIT.
// Don't make any manual changes to this file.
`

type options struct {
	specPath    string
	operationID string
	param       string
	pkg         string
	varName     string
}

func main() {
	opts := options{}
	cmd := &cobra.Command{
		Use:   "enum-generator",
		Short: "Generate a Go string slice from the enum of an OpenAPI query parameter",
		RunE: func(cmd *cobra.Command, _ []string) error {
			spec, err := openapi3.NewLoader().LoadFromFile(opts.specPath)
			if err != nil {
				return fmt.Errorf("failed to load spec: %w", err)
			}
			return generate(spec, opts, cmd.OutOrStdout())
		},
	}
	cmd.Flags().StringVar(&opts.specPath, "spec", "", "Path to the OpenAPI spec")
	cmd.Flags().StringVar(&opts.operationID, "operation-id", "", "operationId of the endpoint")
	cmd.Flags().StringVar(&opts.param, "param", "", "Name of the query parameter")
	cmd.Flags().StringVar(&opts.pkg, "package", "", "Go package of the generated file")
	cmd.Flags().StringVar(&opts.varName, "var", "", "Name of the generated variable")
	for _, f := range []string{"spec", "operation-id", "param", "package", "var"} {
		_ = cmd.MarkFlagRequired(f)
	}

	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func generate(spec *openapi3.T, opts options, w io.Writer) error {
	values, err := enumValues(spec, opts.operationID, opts.param)
	if err != nil {
		return err
	}

	var buf bytes.Buffer
	buf.WriteString(header)
	fmt.Fprintf(&buf, "\npackage %s\n\n", opts.pkg)
	fmt.Fprintf(&buf, "// %s holds the enum of the %q query parameter of %s.\n", opts.varName, opts.param, opts.operationID)
	fmt.Fprintf(&buf, "var %s = []string{\n", opts.varName)
	for _, v := range values {
		fmt.Fprintf(&buf, "%q,\n", v)
	}
	buf.WriteString("}\n")

	src, err := format.Source(buf.Bytes())
	if err != nil {
		return err
	}
	_, err = w.Write(src)
	return err
}

func enumValues(spec *openapi3.T, operationID, param string) ([]string, error) {
	for _, item := range spec.Paths.Map() {
		for _, op := range item.Operations() {
			if op.OperationID != operationID {
				continue
			}
			p := op.Parameters.GetByInAndName(openapi3.ParameterInQuery, param)
			if p == nil || p.Schema == nil || p.Schema.Value == nil {
				return nil, fmt.Errorf("operation %s has no query parameter %q", operationID, param)
			}
			schema := p.Schema.Value
			// Array parameters such as "m" carry the enum on their items.
			if schema.Items != nil && schema.Items.Value != nil {
				schema = schema.Items.Value
			}
			if len(schema.Enum) == 0 {
				return nil, fmt.Errorf("query parameter %q of %s has no enum", param, operationID)
			}
			values := make([]string, 0, len(schema.Enum))
			for _, e := range schema.Enum {
				s, ok := e.(string)
				if !ok {
					return nil, fmt.Errorf("enum value %v of %q is not a string", e, param)
				}
				values = append(values, s)
			}
			return values, nil
		}
	}
	return nil, errors.New("operation " + operationID + " not found in spec")
}
