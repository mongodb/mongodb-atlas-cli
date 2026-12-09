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
	// repo is the mongodb-org repo index on repo.mongodb.org, with {version}, {codename} and {minor} placeholders.
	repo string
}

const (
	aptRepo = "apt/{family}/dists/{codename}/mongodb-org/{minor}/Release"
	rpmRepo = "mongodb-org/{minor}/x86_64/repodata/repomd.xml"
)

var families = []family{
	{"amazon", regexp.MustCompile(`^amazon(\d{4})$`), nil, "yum/amazon/{version}/" + rpmRepo},
	{"debian", regexp.MustCompile(`^debian(\d+)$`), debianCodename, aptRepo},
	// Majors below 10 are one digit; an optional trailing digit is the RHEL minor, e.g. rhel93 or rhel80.
	{"rhel", regexp.MustCompile(`^rhel(1\d|[2-9])\d?$`), nil, "yum/redhat/{version}/" + rpmRepo},
	{"suse", regexp.MustCompile(`^suse(\d+)$`), nil, "zypper/suse/{version}/" + rpmRepo},
	{"ubuntu", regexp.MustCompile(`^ubuntu(\d{4})$`), ubuntuCodename, aptRepo},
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
		codename, err := confirm(ctx, p, probeMinor[p])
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

// confirm returns p's codename, empty for RPM families, once repo.mongodb.org is confirmed to publish minor for p.
func confirm(ctx context.Context, p platform, minor string) (string, error) {
	f := families[slices.IndexFunc(families, func(f family) bool { return f.name == p.family })]
	var codename string
	if f.codename != nil {
		var err error
		if codename, err = f.codename(ctx, p.version); err != nil {
			return "", err
		}
	}
	return codename, probeRepo(ctx, f, p.version, codename, minor)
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
	return findCodename(ctx, []string{ubuntuReleasesURL}, ubuntuDotted(strconv.Itoa(version)), "Dist")
}

// debianCodename returns the codename of a Debian version, e.g. trixie for 13.
func debianCodename(ctx context.Context, version int) (string, error) {
	urls := make([]string, len(debianSuites))
	for i, suite := range debianSuites {
		urls[i] = debianDistsURL + "/" + suite + "/Release"
	}
	return findCodename(ctx, urls, strconv.Itoa(version), "Codename")
}

// findCodename returns field from the first stanza in urls whose Version is want or a point release of it, e.g. 26.04.1 for 26.04.
func findCodename(ctx context.Context, urls []string, want, field string) (string, error) {
	for _, u := range urls {
		b, err := get(ctx, u)
		if err != nil {
			return "", err
		}
		for _, s := range stanzas(b) {
			got, _, _ := strings.Cut(s["Version"], " ")
			if got == want || strings.HasPrefix(got, want+".") {
				return checkCodename(s[field])
			}
		}
	}
	return "", fmt.Errorf("version %s is not in %s", want, strings.Join(urls, ", "))
}

// checkCodename rejects codenames unsafe to write into URLs and files.
func checkCodename(c string) (string, error) {
	if !codenameRe.MatchString(c) {
		return "", fmt.Errorf("invalid codename %q", c)
	}
	return c, nil
}

// probeRepo checks repo.mongodb.org has f's mongodb-org repo for minor.
func probeRepo(ctx context.Context, f family, version int, codename, minor string) error {
	path := strings.NewReplacer("{family}", f.name, "{version}", strconv.Itoa(version), "{codename}", codename, "{minor}", minor).Replace(f.repo)
	_, err := get(ctx, mongoRepoURL+"/"+path)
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
