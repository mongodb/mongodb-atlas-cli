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
	"os"
	"path/filepath"
	"testing"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/cmd/genevergreen/generate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseExceptions(t *testing.T) {
	e, err := parseExceptions([]byte(`
- {version: "8.2", distro: debian13, action: add, jira: CLOUDP-415313}
- {version: "7.0", distro: rhel10, action: remove, jira: CLOUDP-452014}
`), testDistros)
	require.NoError(t, err)
	assert.Equal(t, []exception{
		{Version: "8.2", Distro: "debian13", Action: actionAdd, Jira: "CLOUDP-415313"},
		{Version: "7.0", Distro: "rhel10", Action: actionRemove, Jira: "CLOUDP-452014"},
	}, e)

	e, err = parseExceptions(nil, testDistros)
	require.NoError(t, err)
	assert.Empty(t, e)
}

func TestParseExceptionsRejects(t *testing.T) {
	tests := map[string]string{
		"patch version":  `- {version: "8.2.1", distro: debian13, action: add, jira: CLOUDP-1}`,
		"unknown distro": `- {version: "8.2", distro: rhel70, action: add, jira: CLOUDP-1}`,
		"invalid action": `- {version: "8.2", distro: debian13, action: skip, jira: CLOUDP-1}`,
		"missing jira":   `- {version: "8.2", distro: debian13, action: add}`,
		"invalid jira":   `- {version: "8.2", distro: debian13, action: add, jira: cloudp-1}`,
		"unknown field":  `- {version: "8.2", distro: debian13, action: add, jira: CLOUDP-1, reason: x}`,
		"second document": `- {version: "8.2", distro: debian13, action: add, jira: CLOUDP-1}
---
- {version: "7.0", distro: rhel10, action: remove, jira: CLOUDP-2}`,
		"duplicate": `- {version: "8.2", distro: debian13, action: add, jira: CLOUDP-1}
- {version: "8.2", distro: debian13, action: remove, jira: CLOUDP-2}`,
	}
	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := parseExceptions([]byte(input), testDistros)
			assert.Error(t, err)
		})
	}
}

func TestCommittedExceptionsAreValid(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "build", "ci", "server-matrix-exceptions.yaml"))
	require.NoError(t, err)
	_, err = parseExceptions(b, generate.PublishDistros())
	require.NoError(t, err)
}
