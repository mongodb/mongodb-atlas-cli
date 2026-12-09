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
	"slices"
	"testing"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/cmd/genevergreen/generate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWorkspace(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a"), []byte("disk"), 0o600))
	ws := newWorkspace(dir)

	b, err := ws.read("a")
	require.NoError(t, err)
	assert.Equal(t, "disk", string(b))
	assert.False(t, ws.exists("b"))

	ws.write("a", []byte("pending"))
	ws.write("b", []byte("new"))
	b, err = ws.read("a")
	require.NoError(t, err)
	assert.Equal(t, "pending", string(b))
	assert.True(t, ws.exists("b"))
	b, err = os.ReadFile(filepath.Join(dir, "a"))
	require.NoError(t, err)
	assert.Equal(t, "disk", string(b), "nothing is written before commit")

	require.NoError(t, ws.commit())
	b, err = os.ReadFile(filepath.Join(dir, "b"))
	require.NoError(t, err)
	assert.Equal(t, "new", string(b))
}

func TestCopier(t *testing.T) {
	c := newCopier(platform{"ubuntu", 2604}, platform{"ubuntu", 2804}, "resolute", "zesty")
	got := c.copy("ubuntu2604 ubuntu:26.04 apt/ubuntu resolute/x 126.04 26045 irresolute")
	assert.Equal(t, "ubuntu2804 ubuntu:28.04 apt/ubuntu zesty/x 126.04 26045 irresolute", got)

	c = newCopier(platform{"rhel", 10}, platform{"rhel", 11}, "", "")
	assert.Equal(t, "ubi11/ubi yum/redhat/11Server x86_64 100", c.copy("ubi10/ubi yum/redhat/10Server x86_64 100"))
}

func goldenInput() *workspace {
	return newWorkspace(filepath.Join("testdata", "golden", "in"))
}

func TestTemplateCodename(t *testing.T) {
	c, err := templateCodename(goldenInput(), "debian13")
	require.NoError(t, err)
	assert.Equal(t, "trixie", c)

	_, err = templateCodename(goldenInput(), "debian98")
	require.ErrorContains(t, err, "no repo debian98")

	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "build", "ci"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, repoConfigYAML), []byte("repos:\n  - name: debian13\n    code_name: trixie\n"), 0o600))
	c, err = templateCodename(newWorkspace(dir), "debian13")
	require.NoError(t, err, "unquoted code_name")
	assert.Equal(t, "trixie", c)

	_, err = templateCodename(goldenInput(), "amazon2023")
	require.ErrorContains(t, err, "repo amazon2023 has no code_name")
}

func TestAddRepoConfigWithoutTemplate(t *testing.T) {
	err := addRepoConfig(goldenInput(), newDistro{ID: "debian99", Template: "debian98"}, copier{})
	require.ErrorContains(t, err, "no repo debian98")
}

func TestAddDockerfilesErrors(t *testing.T) {
	c := newCopier(platform{"debian", 13}, platform{"debian", 12}, "trixie", "bookworm")
	require.ErrorContains(t, addDockerfiles(goldenInput(), "debian13", c), "debian12-deb.Dockerfile already exists")

	require.ErrorContains(t, addDockerfiles(goldenInput(), "debian11", c), "want one Dockerfile for debian11, found 0")

	// Without a version or codename to rewrite, the copy would just duplicate the template.
	c = newCopier(platform{"debian", 98}, platform{"debian", 99}, "", "")
	require.ErrorContains(t, addDockerfiles(goldenInput(), "debian13", c), "no version or codename to rewrite")
}

func TestAddDistro(t *testing.T) {
	ws := goldenInput()
	c := newCopier(platform{"ubuntu", 2604}, platform{"ubuntu", 2804}, "resolute", "zesty")
	image, err := addDistro(ws, newDistro{ID: "ubuntu2804", Template: "ubuntu2604", Codename: "zesty"}, c)
	require.NoError(t, err)
	assert.Equal(t, "ubuntu26.04", image)
	ds, err := generate.ParseDistros(ws.files[generate.DistrosFile])
	require.NoError(t, err)
	i := slices.IndexFunc(ds, func(d generate.Distro) bool { return d.ID == "ubuntu2804" })
	require.Positive(t, i)
	assert.Equal(t, "ubuntu2604", ds[i-1].ID, "inserted after its template")
	assert.Equal(t, generate.Distro{ID: "ubuntu2804", Extension: "deb", Architectures: []string{"x86_64", "arm64"}, Image: "ubuntu28.04", Tested: true, Family: "Ubuntu", Version: "28.04"}, ds[i])

	_, err = addDistro(goldenInput(), newDistro{ID: "debian99", Template: "debian98"}, c)
	require.ErrorContains(t, err, "no distro debian98")
}
