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
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/cmd/genevergreen/generate"
)

// retireAfter is how many of a minor version's newest GA patches must all omit a target to retire it.
const retireAfter = 3

var (
	// skippedTargets are feed targets Atlas CLI never publishes to.
	skippedTargets = []string{
		"macos",
		"windows",
		"rhel70",
		"amazon2",
		"debian10",
		"debian11",
		"suse12",
		"ubuntu1804",
		"ubuntu2004",
	}
)

// pair is one version and distro, e.g. 8.0/rhel10.
type pair struct {
	Version string
	Distro  string
}

func (p pair) String() string {
	return p.Version + "/" + p.Distro
}

type result struct {
	Matrix        generate.ServerMatrix
	AddedVersions []string
	AddedPairs    []pair
	// RetiredPairs lists matrix pairs dropped because the feed stopped listing them.
	RetiredPairs []pair
	// RemovedPairs lists matrix pairs dropped by a remove exception.
	RemovedPairs []pair
	Adopted      []newDistro
	NotAdopted   []notAdopted
}

func (r *result) changed() bool {
	return len(r.AddedPairs) > 0 || len(r.RetiredPairs) > 0 || len(r.RemovedPairs) > 0
}

// update adopts new platform versions, merges feed distros into current, retires pairs the feed dropped and applies exceptions.
func update(ctx context.Context, current generate.ServerMatrix, f *feed, exceptions []exception) (*result, error) {
	all, err := feedTargets(f)
	if err != nil {
		return nil, err
	}
	targets := consideredTargets(current, all)
	publish := generate.PublishDistros()
	adopted, notAdopted := adopt(ctx, targets, publish)
	distros := slices.Clone(publish)
	for _, d := range adopted {
		distros = append(distros, d.ID)
	}
	skipped := slices.Clone(skippedTargets)
	for _, n := range notAdopted {
		skipped = append(skipped, n.Target)
	}

	merged, err := mergeTargets(current, targets, distros, skipped)
	if err != nil {
		return nil, err
	}
	retired := retire(merged, targets, exceptions, distros)
	if err := applyExceptions(merged, exceptions); err != nil {
		return nil, err
	}
	for sv := range merged {
		slices.Sort(merged[sv])
	}
	if err := checkFamiliesKept(merged, retired); err != nil {
		return nil, err
	}
	if err := merged.ValidateDistros(distros); err != nil {
		return nil, err
	}
	res := diff(current, merged, retired)
	res.Adopted, res.NotAdopted = adopted, notAdopted
	return res, nil
}

// consideredTargets keeps the minor versions in current or newer than its newest. Older ones are never added.
func consideredTargets(current generate.ServerMatrix, targets map[string][]map[string]bool) map[string][]map[string]bool {
	versions := current.Versions()
	newest := versions[len(versions)-1]
	out := map[string][]map[string]bool{}
	for minor, patches := range targets {
		if _, ok := current[minor]; ok || generate.CompareMinorVersions(minor, newest) > 0 {
			out[minor] = patches
		}
	}
	return out
}

// mergeTargets adds the targets' distros to current. It fails on a target that's neither in distros nor skipped.
func mergeTargets(current generate.ServerMatrix, targets map[string][]map[string]bool, distros, skipped []string) (generate.ServerMatrix, error) {
	merged := generate.ServerMatrix{}
	for sv, ds := range current {
		merged[sv] = slices.Clone(ds)
	}
	var unknown []pair
	var empty []string
	for minor, patches := range targets {
		_, existing := current[minor]
		var kept []string
		for t := range union(recent(patches)) {
			if slices.Contains(skipped, t) {
				continue
			}
			d, ok := distroFor(t, distros)
			if !ok {
				unknown = append(unknown, pair{minor, t})
				continue
			}
			kept = append(kept, d)
		}
		if !existing && len(kept) == 0 {
			empty = append(empty, minor)
		}
		for _, d := range kept {
			if !merged.Supports(minor, d) {
				merged[minor] = append(merged[minor], d)
			}
		}
	}
	if len(unknown) > 0 {
		slices.SortFunc(unknown, comparePairs)
		names := make([]string, len(unknown))
		for i, p := range unknown {
			names[i] = p.String()
		}
		return nil, fmt.Errorf("unknown feed targets %s: add to distros or skippedTargets", strings.Join(names, ", "))
	}
	if len(empty) > 0 {
		slices.SortFunc(empty, generate.CompareMinorVersions)
		return nil, fmt.Errorf("new version %s has no distro Atlas CLI publishes to", strings.Join(empty, ", "))
	}
	return merged, nil
}

// retire removes pairs none of their minor version's last retireAfter GA patches list, except pairs with an exception.
func retire(m generate.ServerMatrix, targets map[string][]map[string]bool, exceptions []exception, distros []string) []pair {
	var retired []pair
	for _, sv := range m.Versions() {
		patches := targets[sv]
		if len(patches) < retireAfter {
			continue
		}
		listed := map[string]bool{}
		for t := range union(recent(patches)) {
			if d, ok := distroFor(t, distros); ok {
				listed[d] = true
			}
		}
		var kept []string
		for _, d := range m[sv] {
			p := pair{sv, d}
			if listed[d] || hasException(exceptions, p) {
				kept = append(kept, d)
				continue
			}
			retired = append(retired, p)
		}
		m[sv] = kept
	}
	return retired
}

// recent returns the newest retireAfter patches, a minor version's current targets. Merge, adopt and retire all read it so they agree.
func recent(patches []map[string]bool) []map[string]bool {
	return patches[:min(len(patches), retireAfter)]
}

// checkFamiliesKept fails when retirement left a minor version with no distro of a family; dropping a family is manual.
func checkFamiliesKept(m generate.ServerMatrix, retired []pair) error {
	var lost []string
	for _, r := range retired {
		retiredPlatform, _ := parsePlatform(r.Distro)
		kept := slices.ContainsFunc(m[r.Version], func(d string) bool {
			p, _ := parsePlatform(d)
			return p.family == retiredPlatform.family
		})
		if !kept {
			lost = append(lost, r.String())
		}
	}
	if len(lost) > 0 {
		return fmt.Errorf("retiring %s leaves no distro of its family: add an exception to keep or remove it", strings.Join(lost, ", "))
	}
	return nil
}

func diff(current, merged generate.ServerMatrix, retired []pair) *result {
	res := &result{Matrix: merged}
	for _, sv := range merged.Versions() {
		if _, ok := current[sv]; !ok {
			res.AddedVersions = append(res.AddedVersions, sv)
		}
		for _, d := range merged[sv] {
			if !current.Supports(sv, d) {
				res.AddedPairs = append(res.AddedPairs, pair{sv, d})
			}
		}
	}
	for _, sv := range current.Versions() {
		for _, d := range current[sv] {
			p := pair{sv, d}
			switch {
			case merged.Supports(sv, d):
			case slices.Contains(retired, p):
				res.RetiredPairs = append(res.RetiredPairs, p)
			default:
				res.RemovedPairs = append(res.RemovedPairs, p)
			}
		}
	}
	return res
}

func comparePairs(a, b pair) int {
	if c := generate.CompareMinorVersions(a.Version, b.Version); c != 0 {
		return c
	}
	return cmp.Compare(a.Distro, b.Distro)
}

// marshalMatrix writes versions oldest first, so 10.0 sorts after 9.0.
func marshalMatrix(m generate.ServerMatrix) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("{\n")
	for i, sv := range m.Versions() {
		key, err := json.Marshal(sv)
		if err != nil {
			return nil, err
		}
		ds, err := json.MarshalIndent(m[sv], "  ", "  ")
		if err != nil {
			return nil, err
		}
		b.WriteString("  ")
		b.Write(key)
		b.WriteString(": ")
		b.Write(ds)
		if i < len(m)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	b.WriteString("}\n")
	return b.Bytes(), nil
}
