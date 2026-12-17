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

package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

const testSpec = `
openapi: 3.0.1
info: {title: test, version: "1"}
paths:
  /measurements:
    get:
      operationId: getMeasurements
      parameters:
        - in: query
          name: m
          schema:
            type: array
            items:
              type: string
              enum: [B_METRIC, A_METRIC]
        - in: query
          name: plain
          schema:
            type: string
      responses:
        "200": {description: ok}
`

func loadTestSpec(t *testing.T) *openapi3.T {
	t.Helper()
	spec, err := openapi3.NewLoader().LoadFromData([]byte(testSpec))
	if err != nil {
		t.Fatalf("load spec: %v", err)
	}
	return spec
}

func TestGenerate(t *testing.T) {
	var out bytes.Buffer
	opts := options{operationID: "getMeasurements", param: "m", pkg: "foo", varName: "validTypes"}
	if err := generate(loadTestSpec(t), opts, &out); err != nil {
		t.Fatalf("generate: %v", err)
	}
	got := out.String()
	for _, want := range []string{"DO NOT EDIT", "package foo", "var validTypes = []string{", "\"B_METRIC\",\n\t\"A_METRIC\","} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

func TestEnumValues_Errors(t *testing.T) {
	spec := loadTestSpec(t)
	tests := map[string]struct{ op, param, wantErr string }{
		"unknown operation":  {op: "nope", param: "m", wantErr: "not found"},
		"unknown param":      {op: "getMeasurements", param: "x", wantErr: "no query parameter"},
		"param without enum": {op: "getMeasurements", param: "plain", wantErr: "no enum"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := enumValues(spec, tt.op, tt.param)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}
