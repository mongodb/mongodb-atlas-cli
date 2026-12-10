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
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"time"
)

var (
	gaVersionRe = regexp.MustCompile(`^(\d+\.\d+)\.(\d+)$`)

	// feedArchs are the architectures Atlas CLI publishes; distros lists the per-distro set.
	feedArchs = []string{"x86_64", "aarch64"}
)

type feed struct {
	Versions []release `json:"versions"`
	// SHA256 is the hex digest of the fetched feed body.
	SHA256 string `json:"-"`
}

type release struct {
	Version           string     `json:"version"`
	ProductionRelease bool       `json:"production_release"`
	Downloads         []download `json:"downloads"`
}

type download struct {
	Arch   string `json:"arch"`
	Target string `json:"target"`
}

func fetchFeed(ctx context.Context, url string) (*feed, error) {
	b, err := get(ctx, url)
	if err != nil {
		return nil, err
	}
	var f feed
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("decoding %s: %w", url, err)
	}
	sum := sha256.Sum256(b)
	f.SHA256 = hex.EncodeToString(sum[:])
	return &f, nil
}

// feedTargets returns the published targets of each GA patch, grouped by minor version, newest patch first.
func feedTargets(f *feed) (map[string][]map[string]bool, error) {
	type patch struct {
		number  int
		targets map[string]bool
	}
	byMinor := map[string][]patch{}
	for _, r := range f.Versions {
		if !r.ProductionRelease {
			continue
		}
		m := gaVersionRe.FindStringSubmatch(r.Version)
		if m == nil {
			return nil, fmt.Errorf("GA release has invalid version %q", r.Version)
		}
		n, err := strconv.Atoi(m[2])
		if err != nil {
			return nil, fmt.Errorf("GA release has invalid version %q", r.Version)
		}
		targets := map[string]bool{}
		for _, d := range r.Downloads {
			if slices.Contains(feedArchs, d.Arch) {
				targets[d.Target] = true
			}
		}
		byMinor[m[1]] = append(byMinor[m[1]], patch{n, targets})
	}
	if len(byMinor) == 0 {
		return nil, errors.New("feed has no GA releases")
	}
	out := map[string][]map[string]bool{}
	for minor, patches := range byMinor {
		slices.SortFunc(patches, func(a, b patch) int { return cmp.Compare(b.number, a.number) })
		for _, p := range patches {
			out[minor] = append(out[minor], p.targets)
		}
	}
	return out, nil
}

// union returns the targets listed by any of patches.
func union(patches []map[string]bool) map[string]bool {
	u := map[string]bool{}
	for _, ts := range patches {
		maps.Copy(u, ts)
	}
	return u
}

const fetchTimeout = 5 * time.Minute

// get returns the body of url, failing on any status but 200.
func get(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // G704: URLs are the -feed flag or fixed upstreams
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", url, err)
	}
	return b, nil
}
