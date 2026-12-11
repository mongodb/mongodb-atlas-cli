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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/cmd/genevergreen/generate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testDistros is a fixed distro list, so tests don't change when distros.json does.
var testDistros = []string{"amazon2023", "debian12", "debian13", "rhel10", "rhel80", "rhel90", "suse15", "suse16", "ubuntu2204", "ubuntu2404", "ubuntu2604"}

func baseMatrix() generate.ServerMatrix {
	return generate.ServerMatrix{
		"8.0": {"rhel80"},
		"9.0": {"rhel80"},
	}
}

func TestUpdate(t *testing.T) {
	// newos2 is s390x only, so it's not considered and doesn't fail the update.
	res, err := update(t.Context(), baseMatrix(), fixtureFeed(t), nil, testDistros)
	require.NoError(t, err)

	assert.Equal(t, generate.ServerMatrix{
		// rhel10 added to an existing version; rhel82 maps to rhel80; ubuntu2004 skipped.
		"8.0": {"rhel10", "rhel80"},
		// Union of 9.0.1 and 9.0.2; rhel8 and rhel93 mapped; macos skipped; RC ubuntu2604 ignored.
		"9.0": {"debian12", "debian13", "rhel80", "rhel90"},
		// New version newer than 9.0; rhel9 mapped; windows skipped.
		"10.0": {"amazon2023", "rhel90"},
		// 7.0 and 8.1 are older than 9.0 and not in the matrix, so not added.
	}, res.Matrix)
	assert.Equal(t, []string{"10.0"}, res.AddedVersions)
	assert.Equal(t, []pair{
		{"8.0", "rhel10"},
		{"9.0", "debian12"},
		{"9.0", "debian13"},
		{"9.0", "rhel90"},
		{"10.0", "amazon2023"},
		{"10.0", "rhel90"},
	}, res.AddedPairs)
	assert.Empty(t, res.RemovedPairs)
}

func TestUpdateFailsOnUnknownTarget(t *testing.T) {
	f := &feed{Versions: []release{
		{Version: "9.0.1", ProductionRelease: true, Downloads: []download{
			{Arch: "x86_64", Target: "rhel80"},
			{Arch: "x86_64", Target: "newos1"},
			// Older than the family's newest distro, so not adopted.
			{Arch: "x86_64", Target: "debian9"},
			{Arch: "s390x", Target: "newos2"},
		}},
		{Version: "10.0.0", ProductionRelease: true, Downloads: []download{{Arch: "aarch64", Target: "newos3"}}},
		// 7.0 is older than the matrix's newest version, so its targets aren't considered.
		{Version: "7.0.1", ProductionRelease: true, Downloads: []download{{Arch: "x86_64", Target: "newos4"}}},
	}}
	_, err := update(t.Context(), baseMatrix(), f, nil, testDistros)
	require.EqualError(t, err, "unknown feed targets 9.0/debian9, 9.0/newos1, 10.0/newos3: add to distros or skippedTargets")
}

// ga is a GA release listing targets for x86_64.
func ga(version string, targets ...string) release {
	r := release{Version: version, ProductionRelease: true}
	for _, t := range targets {
		r.Downloads = append(r.Downloads, download{Arch: "x86_64", Target: t})
	}
	return r
}

func TestUpdateKeepsPairsWithFewerPatches(t *testing.T) {
	current := generate.ServerMatrix{"9.0": {"suse16"}}
	f := &feed{Versions: []release{ga("9.0.1", "rhel80"), ga("9.0.2", "rhel80")}}
	res, err := update(t.Context(), current, f, nil, testDistros)
	require.NoError(t, err)
	assert.Equal(t, generate.ServerMatrix{"9.0": {"rhel80", "suse16"}}, res.Matrix)
	assert.Empty(t, res.RetiredPairs)
}

func TestUpdateRetires(t *testing.T) {
	current := generate.ServerMatrix{"9.0": {"debian12", "debian13", "rhel80", "rhel90"}}
	f := &feed{Versions: []release{
		// rhel9 skipped by the two newest patches isn't retired.
		ga("9.0.10", "debian13", "rhel8"),
		ga("9.0.1", "debian12", "debian13", "rhel8", "rhel9"),
		ga("9.0.3", "debian13", "rhel8"),
		ga("9.0.2", "debian13", "rhel8", "rhel9"),
	}}
	res, err := update(t.Context(), current, f, nil, testDistros)
	require.NoError(t, err)
	assert.Equal(t, generate.ServerMatrix{"9.0": {"debian13", "rhel80", "rhel90"}}, res.Matrix)
	assert.Equal(t, []pair{{"9.0", "debian12"}}, res.RetiredPairs)
	assert.Empty(t, res.RemovedPairs)
}

func TestUpdateIgnoresPlatformOnlyInOldPatches(t *testing.T) {
	// No upstreams: a candidate would show up in NotAdopted.
	fakeUpstreams(t, nil)
	current := generate.ServerMatrix{"9.0": {"debian13", "rhel80"}}
	f := &feed{Versions: []release{
		ga("9.0.1", "debian13", "debian99", "rhel8"),
		ga("9.0.2", "debian13", "rhel8"),
		ga("9.0.3", "debian13", "rhel8"),
		ga("9.0.4", "debian13", "rhel8"),
	}}
	res, err := update(t.Context(), current, f, nil, testDistros)
	require.NoError(t, err)
	assert.Empty(t, res.Adopted)
	assert.Empty(t, res.NotAdopted)
	assert.False(t, res.changed())
}

func TestUpdateRetiringLastDistroOfFamily(t *testing.T) {
	current := generate.ServerMatrix{"9.0": {"debian12", "rhel80"}}
	f := &feed{Versions: []release{ga("9.0.1", "rhel8"), ga("9.0.2", "rhel8"), ga("9.0.3", "rhel8")}}

	_, err := update(t.Context(), current, f, nil, testDistros)
	require.EqualError(t, err, "retiring 9.0/debian12 leaves no distro of its family: add an exception to keep or remove it")

	res, err := update(t.Context(), current, f, []exception{{Version: "9.0", Distro: "debian12", Action: actionAdd, Jira: "CLOUDP-1"}}, testDistros)
	require.NoError(t, err)
	assert.Equal(t, current, res.Matrix)
	assert.False(t, res.changed())

	res, err = update(t.Context(), current, f, []exception{{Version: "9.0", Distro: "debian12", Action: actionRemove, Jira: "CLOUDP-1"}}, testDistros)
	require.NoError(t, err)
	assert.Equal(t, generate.ServerMatrix{"9.0": {"rhel80"}}, res.Matrix)
	assert.Empty(t, res.RetiredPairs)
	assert.Equal(t, []pair{{"9.0", "debian12"}}, res.RemovedPairs)
}

func TestUpdateNewVersionWithoutSupportedDistro(t *testing.T) {
	f := &feed{Versions: []release{{Version: "10.0.0", ProductionRelease: true, Downloads: []download{
		{Arch: "x86_64", Target: "macos"},
		{Arch: "x86_64", Target: "windows"},
	}}}}
	_, err := update(t.Context(), baseMatrix(), f, nil, testDistros)
	require.EqualError(t, err, "new version 10.0 has no distro Atlas CLI publishes to")
}

func TestUpdateRejectsFeed(t *testing.T) {
	tests := map[string]*feed{
		"no GA releases":     {Versions: []release{{Version: "10.0.0-rc0"}}},
		"empty feed":         {},
		"invalid GA version": {Versions: []release{{Version: "9.0", ProductionRelease: true}}},
	}
	for name, f := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := update(t.Context(), baseMatrix(), f, nil, testDistros)
			assert.Error(t, err)
		})
	}
}

func TestUpdateAppliesExceptions(t *testing.T) {
	exceptions := []exception{
		{Version: "9.0", Distro: "rhel90", Action: actionRemove, Jira: "CLOUDP-1"},
		{Version: "9.0", Distro: "suse16", Action: actionAdd, Jira: "CLOUDP-2"},
		{Version: "8.0", Distro: "rhel80", Action: actionRemove, Jira: "CLOUDP-3"},
	}
	res, err := update(t.Context(), baseMatrix(), fixtureFeed(t), exceptions, testDistros)
	require.NoError(t, err)
	assert.Equal(t, []string{"rhel10"}, res.Matrix["8.0"])
	assert.Equal(t, []string{"debian12", "debian13", "rhel80", "suse16"}, res.Matrix["9.0"])
	assert.Equal(t, []pair{{"8.0", "rhel80"}}, res.RemovedPairs)
}

func TestUpdateRejectsExceptions(t *testing.T) {
	tests := map[string]exception{
		"version not in matrix":   {Version: "7.0", Distro: "rhel80", Action: actionAdd, Jira: "CLOUDP-1"},
		"removes the last distro": {Version: "10.0", Distro: "amazon2023", Action: actionRemove, Jira: "CLOUDP-1"},
	}
	for name, e := range tests {
		t.Run(name, func(t *testing.T) {
			f := &feed{Versions: []release{{Version: "10.0.0", ProductionRelease: true, Downloads: []download{{Arch: "x86_64", Target: "amazon2023"}}}}}
			_, err := update(t.Context(), baseMatrix(), f, []exception{e}, testDistros)
			assert.Error(t, err)
		})
	}
}

func TestMarshalMatrixOrdersVersionsNumerically(t *testing.T) {
	m := generate.ServerMatrix{"10.0": {"rhel80"}, "9.0": {"debian12", "rhel80"}}
	out, err := marshalMatrix(m)
	require.NoError(t, err)
	s := string(out)
	assert.Less(t, strings.Index(s, `"9.0"`), strings.Index(s, `"10.0"`))

	parsed, err := generate.ParseServerMatrix(out)
	require.NoError(t, err)
	assert.Equal(t, m, parsed)
}

func TestMarshalMatrixRoundTrips(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "build", "ci", "server-matrix.json"))
	require.NoError(t, err)
	m, err := generate.ParseServerMatrix(b)
	require.NoError(t, err)
	out, err := marshalMatrix(m)
	require.NoError(t, err)
	assert.True(t, bytes.Equal(b, out), "server-matrix.json is not in servermatrix output format")
}

func TestUpdateAdoptsNewPlatform(t *testing.T) {
	debian99Upstreams(t)
	current := generate.ServerMatrix{"9.0": {"debian13", "rhel80"}}
	f := &feed{Versions: []release{ga("9.0.1", "debian13", "debian99", "rhel8")}}
	res, err := update(t.Context(), current, f, nil, testDistros)
	require.NoError(t, err)
	assert.Equal(t, generate.ServerMatrix{"9.0": {"debian13", "debian99", "rhel80"}}, res.Matrix)
	assert.Equal(t, []pair{{"9.0", "debian99"}}, res.AddedPairs)
	assert.Equal(t, []newDistro{{ID: "debian99", Template: "debian13", Codename: "zebra"}}, res.Adopted)
}

func TestUpdateLeavesOutUnconfirmedPlatform(t *testing.T) {
	fakeUpstreams(t, nil)
	current := generate.ServerMatrix{"9.0": {"debian13", "rhel80"}}
	f := &feed{Versions: []release{ga("9.0.1", "debian13", "debian99", "rhel8")}}
	res, err := update(t.Context(), current, f, nil, testDistros)
	require.NoError(t, err)
	assert.Equal(t, current, res.Matrix)
	assert.False(t, res.changed())
	require.Len(t, res.NotAdopted, 1)
	assert.Equal(t, "debian99", res.NotAdopted[0].Target)
}
