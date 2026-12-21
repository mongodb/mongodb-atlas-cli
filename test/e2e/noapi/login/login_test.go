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

package login

import (
	"os"
	"os/exec"
	"testing"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/test/internal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Agents and CI run the CLI with stdin that is not a terminal. exec.Command with a nil Stdin
// reads from the null device, which is what reproduces the bare "EOF" from the auth type prompt.
func TestLoginWithoutTerminal(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode")
	}

	_ = internal.TempConfigFolder(t)
	for _, name := range []string{
		"MONGODB_ATLAS_PUBLIC_API_KEY",
		"MONGODB_ATLAS_PRIVATE_API_KEY",
		"MONGODB_ATLAS_CLIENT_ID",
		"MONGODB_ATLAS_CLIENT_SECRET",
		"MONGODB_ATLAS_ACCESS_TOKEN",
		"MONGODB_ATLAS_REFRESH_TOKEN",
	} {
		t.Setenv(name, "")
	}

	cliPath, err := internal.AtlasCLIBin()
	require.NoError(t, err)

	for _, args := range [][]string{
		{"auth", "login"},
		{"setup"},
	} {
		t.Run(args[0], func(t *testing.T) {
			cmd := exec.Command(cliPath, args...)
			cmd.Env = os.Environ()

			resp, err := cmd.CombinedOutput()
			require.Error(t, err, string(resp))
			out := string(resp)
			assert.Contains(t, out, "Error: cannot prompt for an authentication type because stdin is not a terminal")
			assert.Contains(t, out, "atlas auth login --authType ServiceAccount --clientId <clientId> --clientSecret <clientSecret>")
			assert.NotContains(t, out, "--output")
			assert.NotContains(t, out, "Select authentication type")
			assert.NotContains(t, out, "EOF")
		})
	}
}
