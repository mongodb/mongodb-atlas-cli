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
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fixtureFeed(t *testing.T) *feed {
	t.Helper()
	srv := httptest.NewServer(http.FileServer(http.Dir("testdata")))
	t.Cleanup(srv.Close)
	f, err := fetchFeed(t.Context(), srv.URL+"/full.json")
	require.NoError(t, err)
	return f
}

func fixtureFeedSHA256(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "full.json"))
	require.NoError(t, err)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestFetchFeedHashesBody(t *testing.T) {
	assert.Equal(t, fixtureFeedSHA256(t), fixtureFeed(t).SHA256)
}

func TestFetchFeedNotFound(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	_, err := fetchFeed(t.Context(), srv.URL)
	require.ErrorContains(t, err, "404")
}

func TestFeedTargetsOrdersPatchesNewestFirst(t *testing.T) {
	f := &feed{Versions: []release{
		ga("9.0.2", "rhel8"),
		ga("9.0.10", "debian12"),
		{Version: "9.0.11-rc0", Downloads: []download{{Arch: "x86_64", Target: "suse16"}}},
		{Version: "9.0.3", ProductionRelease: true, Downloads: []download{{Arch: "s390x", Target: "rhel9"}}},
	}}
	targets, err := feedTargets(f)
	require.NoError(t, err)
	assert.Equal(t, map[string][]map[string]bool{
		"9.0": {{"debian12": true}, {}, {"rhel8": true}},
	}, targets)
}
