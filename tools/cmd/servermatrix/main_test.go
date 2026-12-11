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
	"flag"
	"go/format"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/cmd/genevergreen/generate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRun(t *testing.T) {
	testdata, err := filepath.Abs("testdata")
	require.NoError(t, err)
	feedSHA256 := fixtureFeedSHA256(t)
	srv := httptest.NewServer(http.FileServer(http.Dir(testdata)))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	distrosPath := filepath.Join(dir, filepath.FromSlash(generate.DistrosFile))
	require.NoError(t, os.MkdirAll(filepath.Dir(distrosPath), 0o700))
	require.NoError(t, os.WriteFile(distrosPath, []byte(`[{"id":"amazon2023","ext":"rpm","archs":["x86_64"],"image":"amazonlinux2023","tested":false,"family":"Amazon Linux","version":"2023"},
{"id":"debian12","ext":"deb","archs":["x86_64"],"image":"debian12","tested":true,"family":"Debian","version":"12"},
{"id":"debian13","ext":"deb","archs":["x86_64"],"image":"debian13","tested":true,"family":"Debian","version":"13"},
{"id":"rhel10","ext":"rpm","archs":["x86_64"],"image":"rhel10","tested":true,"family":"Red Hat + CentOS","version":"10"},
{"id":"rhel80","ext":"rpm","archs":["x86_64"],"image":"centos8","tested":true,"family":"Red Hat + CentOS","version":"8"},
{"id":"rhel90","ext":"rpm","archs":["x86_64"],"image":"rhel9","tested":true,"family":"Red Hat + CentOS","version":"9"}]`), 0o600))
	// servermatrix reads distros.json relative to the repo root.
	t.Chdir(dir)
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
	assert.Contains(t, pr.Body, feedSHA256)

	// A second run against the same feed changes nothing.
	out.Reset()
	require.NoError(t, run(t.Context(), args, &out))
	assert.Equal(t, prText{}, readPRText())
	assert.Equal(t, "server matrix unchanged\n", out.String())
}

var updateGolden = flag.Bool("update", false, "rewrite testdata/golden/out")

// TestRunAdoptsPlatform runs on trimmed copies of the repo files in testdata/golden/in. testdata/golden/out holds the files
// it changes or adds; every other file must be unchanged.
func TestRunAdoptsPlatform(t *testing.T) {
	feedURL := debian99Upstreams(t)
	in, err := filepath.Abs(filepath.Join("testdata", "golden", "in"))
	require.NoError(t, err)
	out, err := filepath.Abs(filepath.Join("testdata", "golden", "out"))
	require.NoError(t, err)
	dir := t.TempDir()
	require.NoError(t, os.CopyFS(dir, os.DirFS(in)))
	t.Chdir(dir)

	var summary bytes.Buffer
	require.NoError(t, run(t.Context(), []string{"-feed", feedURL}, &summary))
	assert.Equal(t, "added 9.0/debian99\nadopted debian99 from debian13\n", summary.String())

	got := readTree(t, dir)
	before := readTree(t, in)
	if *updateGolden {
		require.NoError(t, os.RemoveAll(out))
		for path, content := range got {
			if before[path] != content {
				require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(out, path)), 0o700))
				require.NoError(t, os.WriteFile(filepath.Join(out, path), []byte(content), 0o600))
			}
		}
	}
	want := before
	maps.Copy(want, readTree(t, out))
	assert.Equal(t, want, got)
}

// TestAddPlatformFilesForEveryFamily adopts a mock version of each family on the current repo files.
func TestAddPlatformFilesForEveryFamily(t *testing.T) {
	repo := filepath.Join("..", "..", "..")
	b, err := os.ReadFile(filepath.Join(repo, generate.DistrosFile))
	require.NoError(t, err)
	ds, err := generate.ParseDistros(b)
	require.NoError(t, err)
	newest := map[string]platform{}
	templates := map[string]string{}
	for _, d := range ds {
		if p, ok := parsePlatform(d.ID); ok && p.version > newest[p.family].version {
			newest[p.family], templates[p.family] = p, d.ID
		}
	}
	// Far above any real version, so adopting them never collides with the repo files.
	mock := map[string]string{"amazon": "amazon2099", "debian": "debian99", "rhel": "rhel19", "suse": "suse99", "ubuntu": "ubuntu9904"}
	for _, f := range families {
		d := newDistro{ID: mock[f.name], Template: templates[f.name]}
		if f.codename != nil {
			d.Codename = "zebra"
		}
		t.Run(d.ID, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.CopyFS(filepath.Join(dir, "build", "package", "docker"), os.DirFS(filepath.Join(repo, "build", "package", "docker"))))
			for _, f := range []string{generate.DistrosFile, repoConfigYAML} {
				b, err := os.ReadFile(filepath.Join(repo, f))
				require.NoError(t, err)
				require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o700))
				require.NoError(t, os.WriteFile(filepath.Join(dir, f), b, 0o600)) //nolint:gosec // test file permissions
			}

			ws := newWorkspace(dir)
			require.NoError(t, addPlatformFiles(ws, d))
			for path, b := range ws.files {
				assertTidy(t, dir, path, string(b))
			}
			assert.Contains(t, string(ws.files[generate.DistrosFile]), `{"id":"`+d.ID+`",`)
			assert.Contains(t, string(ws.files[repoConfigYAML]), "- name: "+d.ID+"\n")
			var dockerfiles int
			for f := range ws.files {
				if strings.HasSuffix(f, ".Dockerfile") {
					dockerfiles++
				}
			}
			assert.Equal(t, len(dockerfileDirs), dockerfiles)
		})
	}
}

// assertTidy checks an edit keeps the file's layout: one trailing newline, no new blank-line runs and gofmt'd Go.
func assertTidy(t *testing.T, dir, path, content string) {
	t.Helper()
	assert.True(t, strings.HasSuffix(content, "\n") && !strings.HasSuffix(content, "\n\n"), "%s must end with one newline", path)
	if orig, err := os.ReadFile(filepath.Join(dir, path)); err == nil {
		assert.Equal(t, strings.Count(string(orig), "\n\n\n"), strings.Count(content, "\n\n\n"), "%s gained blank-line runs", path)
	}
	if strings.HasSuffix(path, ".go") {
		formatted, err := format.Source([]byte(content))
		require.NoError(t, err, path)
		assert.Equal(t, string(formatted), content, "%s isn't gofmt'd", path)
	}
}

// readTree returns every file under dir by slash-separated relative path.
func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	require.NoError(t, fs.WalkDir(os.DirFS(dir), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(filepath.Join(dir, path))
		files[path] = string(b)
		return err
	}))
	return files
}
