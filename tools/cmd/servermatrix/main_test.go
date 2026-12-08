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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/cmd/genevergreen/generate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRun(t *testing.T) {
	srv := httptest.NewServer(http.FileServer(http.Dir("testdata")))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	matrixPath := filepath.Join(dir, "server-matrix.json")
	exceptionsPath := filepath.Join(dir, "exceptions.yaml")
	prTextPath := filepath.Join(dir, "pr.json")
	m, err := marshalMatrix(baseMatrix())
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(matrixPath, m, 0o600))
	require.NoError(t, os.WriteFile(exceptionsPath, nil, 0o600))

	args := []string{
		"-feed", srv.URL + "/full.json",
		"-matrix", matrixPath,
		"-exceptions", exceptionsPath,
		"-pr-text", prTextPath,
	}
	readPRText := func() prText {
		b, err := os.ReadFile(prTextPath)
		require.NoError(t, err)
		var pr prText
		require.NoError(t, json.Unmarshal(b, &pr))
		return pr
	}

	var out bytes.Buffer
	require.NoError(t, run(t.Context(), args, &out))
	updated, err := generate.LoadServerMatrix(matrixPath)
	require.NoError(t, err)
	assert.Equal(t, generate.ServerMatrix{
		"8.0":  {"rhel10", "rhel80"},
		"9.0":  {"debian12", "debian13", "rhel80", "rhel90"},
		"10.0": {"amazon2023", "rhel90"},
	}, updated)
	pr := readPRText()
	assert.Equal(t, "add MongoDB 10.0; add debian12 to 9.0; add debian13 to 9.0; add rhel10 to 8.0; add rhel90 to 9.0", pr.Title)
	assert.Contains(t, pr.Body, fixtureFeedSHA256(t))

	// A second run against the same feed changes nothing.
	out.Reset()
	require.NoError(t, run(t.Context(), args, &out))
	assert.Equal(t, prText{}, readPRText())
	assert.Equal(t, "server matrix unchanged\n", out.String())
}
