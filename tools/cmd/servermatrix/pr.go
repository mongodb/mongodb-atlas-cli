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
	"fmt"
	"maps"
	"slices"
	"strings"
)

// prText is the title and description of the update-server-matrix bot PR.
type prText struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// newPRText describes res. Title and body are empty when the matrix is unchanged.
func newPRText(res *result, feedSHA256 string) prText {
	if !res.changed() {
		return prText{}
	}
	// Pairs of a new version are covered by its "add MongoDB" entry.
	addedToExisting := slices.DeleteFunc(slices.Clone(res.AddedPairs), func(p pair) bool {
		return slices.Contains(res.AddedVersions, p.Version)
	})
	added := versionsByDistro(addedToExisting)
	retired := versionsByDistro(res.RetiredPairs)
	removed := versionsByDistro(res.RemovedPairs)
	addedDistros := slices.Sorted(maps.Keys(added))
	retiredDistros := slices.Sorted(maps.Keys(retired))
	removedDistros := slices.Sorted(maps.Keys(removed))

	var title []string
	for _, sv := range res.AddedVersions {
		title = append(title, "add MongoDB "+sv)
	}
	for _, d := range addedDistros {
		title = append(title, fmt.Sprintf("add %s to %s", d, strings.Join(added[d], ", ")))
	}
	for _, d := range retiredDistros {
		title = append(title, fmt.Sprintf("retire %s from %s", d, strings.Join(retired[d], ", ")))
	}
	for _, d := range removedDistros {
		title = append(title, fmt.Sprintf("remove %s from %s", d, strings.Join(removed[d], ", ")))
	}

	var b strings.Builder
	writeSection(&b, "Added versions", res.AddedVersions, res.Matrix)
	writeSection(&b, "Added distros", addedDistros, added)
	writeSection(&b, "Retired by the feed", retiredDistros, retired)
	writeSection(&b, "Removed by exception", removedDistros, removed)
	writePlatformSections(&b, res)
	fmt.Fprintf(&b, "Feed SHA-256: `%s`\n", feedSHA256)

	return prText{Title: strings.Join(title, "; "), Body: b.String()}
}

// writePlatformSections lists adopted platform versions and the ones left out.
func writePlatformSections(b *strings.Builder, res *result) {
	adopted := map[string][]string{}
	for _, d := range res.Adopted {
		adopted[d.ID] = []string{"copied from " + d.Template}
		if d.Codename != "" {
			adopted[d.ID] = append(adopted[d.ID], "codename "+d.Codename)
		}
	}
	notAdopted := map[string][]string{}
	for _, n := range res.NotAdopted {
		notAdopted[n.Target] = append(notAdopted[n.Target], n.Reason)
	}
	writeSection(b, "New platforms", slices.Sorted(maps.Keys(adopted)), adopted)
	writeSection(b, "Not adopted, retried next run", slices.Sorted(maps.Keys(notAdopted)), notAdopted)
}

// versionsByDistro groups pairs by distro, keeping the pairs' version order.
func versionsByDistro(pairs []pair) map[string][]string {
	m := map[string][]string{}
	for _, p := range pairs {
		m[p.Distro] = append(m[p.Distro], p.Version)
	}
	return m
}

// writeSection writes one "- key: values" line per key, or nothing when keys is empty.
func writeSection(b *strings.Builder, heading string, keys []string, values map[string][]string) {
	if len(keys) == 0 {
		return
	}
	fmt.Fprintf(b, "### %s\n\n", heading)
	for _, k := range keys {
		fmt.Fprintf(b, "- %s: %s\n", k, strings.Join(values[k], ", "))
	}
	b.WriteString("\n")
}
