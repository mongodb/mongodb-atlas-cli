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
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// fakeCompassEnv and fakeCompassArgsFileEnv make the test binary re-exec itself
// as a stand-in Compass.
const (
	fakeCompassEnv         = "ATLAS_CLI_TEST_FAKE_COMPASS"           //nolint:gosec // env var name, not a credential
	fakeCompassArgsFileEnv = "ATLAS_CLI_TEST_FAKE_COMPASS_ARGS_FILE" //nolint:gosec // env var name, not a credential
)

func TestMain(m *testing.M) {
	if os.Getenv(fakeCompassEnv) == "1" {
		f, err := os.OpenFile(os.Getenv(fakeCompassArgsFileEnv), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // test-controlled path from t.TempDir()
		if err != nil {
			os.Exit(1)
		}
		for _, a := range os.Args[1:] {
			fmt.Fprintln(f, a)
		}
		f.Close()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeCompass returns the path to a stand-in Compass binary (the test binary itself,
// re-exec'd) that records its arguments, one per line, to argsFile.
func fakeCompass(t *testing.T, argsFile string) string {
	t.Helper()
	bin, err := os.Executable()
	require.NoError(t, err)
	t.Setenv(fakeCompassEnv, "1")
	t.Setenv(fakeCompassArgsFileEnv, argsFile)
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
			marker := dir + string(os.PathSeparator) + "pwned"
			argsFile := dir + string(os.PathSeparator) + "args"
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
	argsFile := t.TempDir() + string(os.PathSeparator) + "args"
	cmd := compassCmd(fakeCompass(t, argsFile), "", "", "mongodb://localhost:27017")
	require.NoError(t, cmd.Run())

	got, err := os.ReadFile(argsFile)
	require.NoError(t, err)
	require.Equal(t, "mongodb://localhost:27017\n", string(got))
}
