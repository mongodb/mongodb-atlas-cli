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
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/cmd/genevergreen/generate"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsePlatform(t *testing.T) {
	tests := map[string]platform{
		"amazon2023": {"amazon", 2023},
		"debian13":   {"debian", 13},
		"debian99":   {"debian", 99},
		"rhel8":      {"rhel", 8},
		"rhel80":     {"rhel", 8},
		"rhel82":     {"rhel", 8},
		"rhel93":     {"rhel", 9},
		"rhel10":     {"rhel", 10},
		"rhel101":    {"rhel", 10},
		"rhel11":     {"rhel", 11},
		"suse16":     {"suse", 16},
		"ubuntu2604": {"ubuntu", 2604},
	}
	for s, want := range tests {
		got, ok := parsePlatform(s)
		assert.True(t, ok, s)
		assert.Equal(t, want, got, s)
	}
	for _, s := range []string{"macos", "windows", "amazon2", "centos8", "rhel1", "ubuntu26", "debian"} {
		_, ok := parsePlatform(s)
		assert.False(t, ok, s)
	}
}

func TestPublishDistrosAreDistinctPlatforms(t *testing.T) {
	seen := map[platform]string{}
	for _, d := range generate.PublishDistros() {
		p, ok := parsePlatform(d)
		if !assert.True(t, ok, "distro %s has no family", d) {
			continue
		}
		assert.NotContains(t, seen, p, "%s and %s are the same platform", d, seen[p])
		seen[p] = d
	}
}

func TestDistroFor(t *testing.T) {
	distros := []string{"rhel10", "rhel80", "ubuntu2604"}
	// An empty want means no distro: rhel 9 isn't in distros.
	tests := map[string]string{
		"rhel82":     "rhel80",
		"rhel101":    "rhel10",
		"ubuntu2604": "ubuntu2604",
		"rhel93":     "",
		"debian99":   "",
		"macos":      "",
	}
	for target, want := range tests {
		d, ok := distroFor(target, distros)
		assert.Equal(t, want != "", ok, target)
		assert.Equal(t, want, d, target)
	}
}

// debian99Upstreams makes Debian 99 (zebra) stable with MongoDB 9.0 published, and returns the debian99 feed URL.
func debian99Upstreams(t *testing.T) string {
	t.Helper()
	feedJSON, err := os.ReadFile(filepath.Join("testdata", "full-debian99.json"))
	require.NoError(t, err)
	srv := fakeUpstreams(t, map[string]string{
		"/feed.json":                   string(feedJSON),
		"/debian/dists/stable/Release": "Version: 99.1\nCodename: zebra\n",
		"/repo/apt/debian/dists/zebra/mongodb-org/9.0/Release": "",
	})
	return srv + "/feed.json"
}

func TestAdopt(t *testing.T) {
	fakeUpstreams(t, map[string]string{
		"/debian/dists/stable/Release":                                   "Version: 99.1\nCodename: zebra\n",
		"/repo/apt/debian/dists/zebra/mongodb-org/9.0/Release":           "",
		"/repo/yum/redhat/11/mongodb-org/9.0/x86_64/repodata/repomd.xml": "",
	})
	targets := map[string][]map[string]bool{
		// The probe checks the newest minor version listing debian99, so 8.0 needs no repo.
		"8.0": {{"debian99": true}},
		"9.0": {{"debian13": true, "debian99": true, "rhel11": true, "rhel111": true, "macos": true}},
	}
	adopted, skipped := adopt(t.Context(), targets, testDistros)
	assert.Equal(t, []newDistro{
		{ID: "debian99", Template: "debian13", Codename: "zebra"},
		{ID: "rhel11", Template: "rhel10"},
	}, adopted)
	assert.Empty(t, skipped)
}

func TestAdoptIgnoresKnownOldAndUnsupported(t *testing.T) {
	fakeUpstreams(t, nil)
	targets := map[string][]map[string]bool{
		"9.0": {{"debian13": true, "debian9": true, "ubuntu2004": true, "centos9": true, "rhel93": true}},
	}
	adopted, skipped := adopt(t.Context(), targets, testDistros)
	assert.Empty(t, adopted)
	assert.Empty(t, skipped)
}

func TestAdoptSkipsUnconfirmed(t *testing.T) {
	debian99Upstreams(t)
	targets := map[string][]map[string]bool{
		"9.1": {{"debian99": true}},
		"9.0": {{"ubuntu2804": true, "rhel11": true}},
	}
	adopted, skipped := adopt(t.Context(), targets, testDistros)
	assert.Empty(t, adopted)
	require.Len(t, skipped, 3)
	assert.Equal(t, "debian99", skipped[0].Target)
	assert.Contains(t, skipped[0].Reason, "/apt/debian/dists/zebra/mongodb-org/9.1/Release: 404")
	// RPM families have no codename but are still probed.
	assert.Equal(t, "rhel11", skipped[1].Target)
	assert.Contains(t, skipped[1].Reason, "/yum/redhat/11/mongodb-org/9.0/x86_64/repodata/repomd.xml: 404")
	assert.Equal(t, "ubuntu2804", skipped[2].Target)
	assert.Contains(t, skipped[2].Reason, "404")
}

// Trimmed copies of the real upstream files.
const (
	ubuntuReleases = `Dist: noble
Name: Noble Numbat
Version: 24.04.5 LTS
Supported: 1

Dist: resolute
Name: Resolute Raccoon
Version: 26.04 LTS
Supported: 1
`
	debianStable = `Origin: Debian
Suite: stable
Version: 13.8
Codename: trixie
MD5Sum:
 0f2fd4a6ec9e5e7ba8e1d1a3d1b6c0a8   1194 contrib/Contents-all
`
	debianOldstable = `Origin: Debian
Suite: oldstable
Version: 12.15
Codename: bookworm
`
)

// fakeUpstreams serves files by URL path, points the upstream URLs at them and returns the server URL.
func fakeUpstreams(t *testing.T, files map[string]string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	for u, path := range map[*string]string{
		&ubuntuReleasesURL: "/ubuntu/meta-release-lts",
		&debianDistsURL:    "/debian/dists",
		&mongoRepoURL:      "/repo",
	} {
		old := *u
		*u = srv.URL + path
		t.Cleanup(func() { *u = old })
	}
	return srv.URL
}

func realUpstreams(t *testing.T) {
	t.Helper()
	fakeUpstreams(t, map[string]string{
		"/ubuntu/meta-release-lts":                                       ubuntuReleases,
		"/debian/dists/stable/Release":                                   debianStable,
		"/debian/dists/oldstable/Release":                                debianOldstable,
		"/repo/apt/debian/dists/trixie/mongodb-org/8.0/Release":          "",
		"/repo/yum/redhat/10/mongodb-org/9.0/x86_64/repodata/repomd.xml": "",
	})
}

func TestStanzas(t *testing.T) {
	s := stanzas([]byte(debianStable + "\n" + debianOldstable))
	require.Len(t, s, 2)
	assert.Equal(t, map[string]string{"Origin": "Debian", "Suite": "stable", "Version": "13.8", "Codename": "trixie", "MD5Sum": ""}, s[0])
	assert.Equal(t, "bookworm", s[1]["Codename"])
}

func TestUbuntuCodename(t *testing.T) {
	realUpstreams(t)
	for version, want := range map[int]string{2404: "noble", 2604: "resolute"} {
		got, err := ubuntuCodename(t.Context(), version)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
	_, err := ubuntuCodename(t.Context(), 2804)
	require.ErrorContains(t, err, "version 28.04 is not in")
}

func TestDebianCodename(t *testing.T) {
	realUpstreams(t)
	for version, want := range map[int]string{13: "trixie", 12: "bookworm"} {
		got, err := debianCodename(t.Context(), version)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
	_, err := debianCodename(t.Context(), 14)
	require.ErrorContains(t, err, "version 14 is not in")
}

func TestDebianCodenameUpstreamDown(t *testing.T) {
	fakeUpstreams(t, nil)
	_, err := debianCodename(t.Context(), 13)
	require.ErrorContains(t, err, "404")
}

func TestCheckCodename(t *testing.T) {
	for _, c := range []string{"", "Trixie", "../trixie", "trixie/x"} {
		_, err := checkCodename(c)
		assert.Error(t, err, c)
	}
}

func TestProbeRepo(t *testing.T) {
	realUpstreams(t)
	family := func(name string) family {
		return families[slices.IndexFunc(families, func(f family) bool { return f.name == name })]
	}
	require.NoError(t, probeRepo(t.Context(), family("debian"), 13, "trixie", "8.0"))
	require.ErrorContains(t, probeRepo(t.Context(), family("debian"), 13, "trixie", "9.0"), "404")
	require.NoError(t, probeRepo(t.Context(), family("rhel"), 10, "", "9.0"))
	require.ErrorContains(t, probeRepo(t.Context(), family("rhel"), 11, "", "9.0"), "/repo/yum/redhat/11/mongodb-org/9.0/x86_64/repodata/repomd.xml: 404")
}
