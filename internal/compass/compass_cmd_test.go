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

package compass

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// fakeCompass writes a stand-in Compass binary that records its arguments, one per line.
func fakeCompass(t *testing.T, argsFile string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "compass")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\" >> '" + argsFile + "'; done\n"
	require.NoError(t, os.WriteFile(bin, []byte(script), 0o700)) //nolint:gosec // test helper must be executable
	return bin
}

func TestCompassCmd_DoesNotExecuteShellMetacharacters(t *testing.T) {
	payloads := []string{
		"mongodb+srv://c.mongodb.net/ ; touch %s",
		"mongodb+srv://c.mongodb.net/ && touch %s",
		"mongodb+srv://c.mongodb.net/ | touch %s",
		"mongodb+srv://c.mongodb.net/$(touch %s)",
		"mongodb+srv://c.mongodb.net/`touch %s`",
		"mongodb+srv://c.mongodb.net/\n touch %s",
	}

	for _, p := range payloads {
		t.Run(p, func(t *testing.T) {
			dir := t.TempDir()
			marker := filepath.Join(dir, "pwned")
			argsFile := filepath.Join(dir, "args")
			uri := strings.ReplaceAll(p, "%s", marker)

			cmd := compassCmd(fakeCompass(t, argsFile), "user", "p@ss $word", uri)
			require.NoError(t, cmd.Run())

			require.NoFileExists(t, marker, "connection string was interpreted by a shell")

			got, err := os.ReadFile(argsFile)
			require.NoError(t, err)
			require.Equal(t, "--username\nuser\n--password\np@ss $word\n"+uri+"\n", string(got))
		})
	}
}

func TestCompassCmd_NoCredentials(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args")
	cmd := compassCmd(fakeCompass(t, argsFile), "", "", "mongodb://localhost:27017")
	require.NoError(t, cmd.Run())

	got, err := os.ReadFile(argsFile)
	require.NoError(t, err)
	require.Equal(t, "mongodb://localhost:27017\n", string(got))
}
