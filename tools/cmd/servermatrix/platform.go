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
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/cmd/genevergreen/generate"
)

// family is a platform family Atlas CLI supports. Adding one is a manual change.
type family struct {
	name string
	// re matches feed targets and distro IDs of the family and captures the version.
	re *regexp.Regexp
	// codename resolves a version's release codename; nil for RPM families.
	codename func(ctx context.Context, version int) (string, error)
}

var families = []family{
	{"amazon", regexp.MustCompile(`^amazon(\d{4})$`), nil},
	{"debian", regexp.MustCompile(`^debian(\d+)$`), debianCodename},
	// Majors below 10 are one digit; an optional trailing digit is the RHEL minor, e.g. rhel93 or rhel80.
	{"rhel", regexp.MustCompile(`^rhel(1\d|[2-9])\d?$`), nil},
	{"suse", regexp.MustCompile(`^suse(\d+)$`), nil},
	{"ubuntu", regexp.MustCompile(`^ubuntu(\d{4})$`), ubuntuCodename},
}

// platform is one version of a family, e.g. debian 13 or ubuntu 2604.
type platform struct {
	family  string
	version int
}

// parsePlatform classifies a feed target or distro ID. It returns false for an unsupported family.
func parsePlatform(s string) (platform, bool) {
	for _, f := range families {
		m := f.re.FindStringSubmatch(s)
		if m == nil {
			continue
		}
		v, err := strconv.Atoi(m[1])
		if err != nil {
			return platform{}, false
		}
		return platform{f.name, v}, true
	}
	return platform{}, false
}

// distroFor returns the distro in distros for feed target t, e.g. rhel80 for rhel93.
func distroFor(t string, distros []string) (string, bool) {
	p, ok := parsePlatform(t)
	if !ok {
		return "", false
	}
	for _, d := range distros {
		if q, ok := parsePlatform(d); ok && q == p {
			return d, true
		}
	}
	return "", false
}

func comparePlatforms(a, b platform) int {
	if c := cmp.Compare(a.family, b.family); c != 0 {
		return c
	}
	return cmp.Compare(a.version, b.version)
}

// newDistro is a platform version adopted from the feed.
type newDistro struct {
	ID string
	// Template is the family's newest distro; the new distro's files are copied from it.
	Template string
	// Codename is set for apt families only.
	Codename string
}

// notAdopted is a new platform version that couldn't be confirmed, so this run leaves it out.
type notAdopted struct {
	Target string
	Reason string
}

// adopt resolves feed targets newer than their family's newest distro in publish.
func adopt(ctx context.Context, targets map[string][]map[string]bool, publish []string) ([]newDistro, []notAdopted) {
	newest := map[string]platform{}
	templates := map[string]string{}
	for _, d := range publish {
		if p, ok := parsePlatform(d); ok && p.version > newest[p.family].version {
			newest[p.family] = p
			templates[p.family] = d
		}
	}

	// Newest minor version listing each candidate, the one the repo probe checks.
	probeMinor := map[platform]string{}
	candidateTargets := map[platform][]string{}
	for _, minor := range slices.SortedFunc(maps.Keys(targets), generate.CompareMinorVersions) {
		for t := range union(recent(targets[minor])) {
			p, ok := parsePlatform(t)
			if !ok || slices.Contains(skippedTargets, t) || templates[p.family] == "" || p.version <= newest[p.family].version {
				continue
			}
			probeMinor[p] = minor
			if !slices.Contains(candidateTargets[p], t) {
				candidateTargets[p] = append(candidateTargets[p], t)
			}
		}
	}

	var adopted []newDistro
	var skipped []notAdopted
	for _, p := range slices.SortedFunc(maps.Keys(candidateTargets), comparePlatforms) {
		codename, err := resolveCodename(ctx, p, probeMinor[p])
		if err != nil {
			for _, t := range slices.Sorted(slices.Values(candidateTargets[p])) {
				skipped = append(skipped, notAdopted{t, err.Error()})
			}
			continue
		}
		adopted = append(adopted, newDistro{ID: p.family + strconv.Itoa(p.version), Template: templates[p.family], Codename: codename})
	}
	return adopted, skipped
}

// resolveCodename returns p's codename once MongoDB is confirmed to publish minor there. RPM families have none.
func resolveCodename(ctx context.Context, p platform, minor string) (string, error) {
	i := slices.IndexFunc(families, func(f family) bool { return f.name == p.family })
	if families[i].codename == nil {
		return "", nil
	}
	codename, err := families[i].codename(ctx, p.version)
	if err != nil {
		return "", err
	}
	if err := probeAptRepo(ctx, p.family, codename, minor); err != nil {
		return "", err
	}
	return codename, nil
}

// Upstreams for codename resolution and the repo probe; tests point them at fixtures.
var (
	ubuntuReleasesURL = "https://changelogs.ubuntu.com/meta-release-lts"
	debianDistsURL    = "https://deb.debian.org/debian/dists"
	mongoRepoURL      = "https://repo.mongodb.org"
)

var (
	// debianSuites are searched for a Debian version's codename; Server only builds for released versions.
	debianSuites = []string{"stable", "oldstable"}
	codenameRe   = regexp.MustCompile(`^[a-z]+$`)
)

// ubuntuCodename returns the codename of an Ubuntu LTS version, e.g. resolute for 2604.
func ubuntuCodename(ctx context.Context, version int) (string, error) {
	b, err := get(ctx, ubuntuReleasesURL)
	if err != nil {
		return "", err
	}
	want := ubuntuDotted(strconv.Itoa(version))
	for _, s := range stanzas(b) {
		got, _, _ := strings.Cut(s["Version"], " ")
		if got == want || strings.HasPrefix(got, want+".") {
			return checkCodename(s["Dist"])
		}
	}
	return "", fmt.Errorf("ubuntu %s is not in %s", want, ubuntuReleasesURL)
}

// debianCodename returns the codename of a Debian version, e.g. trixie for 13.
func debianCodename(ctx context.Context, version int) (string, error) {
	for _, suite := range debianSuites {
		b, err := get(ctx, debianDistsURL+"/"+suite+"/Release")
		if err != nil {
			return "", err
		}
		s := stanzas(b)
		if len(s) == 0 {
			continue
		}
		if major, _, _ := strings.Cut(s[0]["Version"], "."); major == strconv.Itoa(version) {
			return checkCodename(s[0]["Codename"])
		}
	}
	return "", fmt.Errorf("debian %d is not %s", version, strings.Join(debianSuites, " or "))
}

// checkCodename rejects codenames unsafe to write into URLs and files.
func checkCodename(c string) (string, error) {
	if !codenameRe.MatchString(c) {
		return "", fmt.Errorf("invalid codename %q", c)
	}
	return c, nil
}

// probeAptRepo checks repo.mongodb.org has a mongodb-org repo for minor on codename.
func probeAptRepo(ctx context.Context, family, codename, minor string) error {
	_, err := get(ctx, fmt.Sprintf("%s/apt/%s/dists/%s/mongodb-org/%s/Release", mongoRepoURL, family, codename, minor))
	return err
}

// stanzas parses blank-line separated "Key: value" stanzas, skipping continuation lines.
func stanzas(b []byte) []map[string]string {
	var out []map[string]string
	cur := map[string]string{}
	for line := range strings.Lines(string(b)) {
		line = strings.TrimRight(line, "\r\n")
		if strings.TrimSpace(line) == "" {
			if len(cur) > 0 {
				out = append(out, cur)
				cur = map[string]string{}
			}
			continue
		}
		if k, v, ok := strings.Cut(line, ":"); ok && !strings.HasPrefix(line, " ") {
			cur[k] = strings.TrimSpace(v)
		}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}
