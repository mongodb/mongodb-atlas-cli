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
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/cmd/genevergreen/generate"
	"gopkg.in/yaml.v3"
)

// workspace holds file edits in memory so a run writes nothing unless every edit succeeds.
type workspace struct {
	root  string
	files map[string][]byte
}

func newWorkspace(root string) *workspace {
	return &workspace{root: root, files: map[string][]byte{}}
}

// read returns the pending edit of rel, or the file on disk.
func (w *workspace) read(rel string) ([]byte, error) {
	if b, ok := w.files[rel]; ok {
		return b, nil
	}
	return os.ReadFile(filepath.Join(w.root, rel))
}

// exists reports whether rel is pending or on disk.
func (w *workspace) exists(rel string) bool {
	if _, ok := w.files[rel]; ok {
		return true
	}
	_, err := os.Stat(filepath.Join(w.root, rel))
	return err == nil
}

// list returns the names of the files in dir on disk.
func (w *workspace) list(dir string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(w.root, dir))
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

func (w *workspace) write(rel string, b []byte) {
	w.files[rel] = b
}

// commit writes every pending edit.
func (w *workspace) commit() error {
	const permissions = 0o600
	for _, rel := range slices.Sorted(maps.Keys(w.files)) {
		if err := os.WriteFile(filepath.Join(w.root, rel), w.files[rel], permissions); err != nil {
			return err
		}
	}
	return nil
}

// copier rewrites text written for one platform version, the template, for another of the same family.
type copier []replacement

type replacement struct {
	re *regexp.Regexp
	to string
}

// newCopier replaces each version form of from with to's, where not next to another digit, and the codename as a word.
func newCopier(from, to platform, fromCodename, toCodename string) copier {
	var c copier
	toForms := to.versionForms()
	for i, f := range from.versionForms() {
		c = append(c, replacement{
			re: regexp.MustCompile(`(^|\D)` + regexp.QuoteMeta(f) + `(\D|$)`),
			to: "${1}" + toForms[i] + "${2}",
		})
	}
	if fromCodename != "" {
		c = append(c, replacement{
			re: regexp.MustCompile(`\b` + regexp.QuoteMeta(fromCodename) + `\b`),
			to: toCodename,
		})
	}
	return c
}

func (c copier) copy(s string) string {
	for _, r := range c {
		s = r.re.ReplaceAllString(s, r.to)
	}
	return s
}

// versionForms lists how the version is written: Ubuntu IDs use 2604, its images and paths 26.04.
func (p platform) versionForms() []string {
	v := strconv.Itoa(p.version)
	if p.family == "ubuntu" {
		return []string{v, ubuntuDotted(v)}
	}
	return []string{v}
}

// ubuntuDotted writes an Ubuntu version as YY.MM.
func ubuntuDotted(v string) string {
	return v[:2] + "." + v[2:]
}

const repoConfigYAML = "build/ci/repo_config.yaml"

// repoConfig is the part of repo_config.yaml servermatrix reads.
type repoConfig struct {
	Repos []struct {
		Name     string `yaml:"name"`
		CodeName string `yaml:"code_name"`
	} `yaml:"repos"`
}

func parseRepoConfig(b []byte) (repoConfig, error) {
	var c repoConfig
	err := yaml.Unmarshal(b, &c)
	return c, err
}

// templateCodename returns distro's code_name in repo_config.yaml.
func templateCodename(ws *workspace, distro string) (string, error) {
	b, err := ws.read(repoConfigYAML)
	if err != nil {
		return "", err
	}
	c, err := parseRepoConfig(b)
	if err != nil {
		return "", fmt.Errorf("%s: %w", repoConfigYAML, err)
	}
	found := false
	for _, r := range c.Repos {
		if r.Name != distro {
			continue
		}
		found = true
		if r.CodeName != "" {
			return checkCodename(r.CodeName)
		}
	}
	if !found {
		return "", fmt.Errorf("%s: no repo %s", repoConfigYAML, distro)
	}
	return "", fmt.Errorf("%s: repo %s has no code_name", repoConfigYAML, distro)
}

// addRepoConfig copies each repo of d's template, one per edition, after the original.
func addRepoConfig(ws *workspace, d newDistro, c copier) error {
	b, err := ws.read(repoConfigYAML)
	if err != nil {
		return err
	}
	lines := strings.Split(string(b), "\n")
	blocks := repoBlocks(lines, d.Template)
	if len(blocks) == 0 {
		return fmt.Errorf("%s: no repo %s", repoConfigYAML, d.Template)
	}
	// Insert from the bottom so earlier block positions stay valid.
	for _, blk := range slices.Backward(blocks) {
		copied := strings.Split(c.copy(strings.Join(lines[blk[0]:blk[1]], "\n")), "\n")
		lines = slices.Concat(lines[:blk[1]], []string{""}, copied, lines[blk[1]:])
	}
	out := strings.Join(lines, "\n")
	if err := checkRepoCount(out, d.ID, len(blocks)); err != nil {
		return fmt.Errorf("%s: %w", repoConfigYAML, err)
	}
	ws.write(repoConfigYAML, []byte(out))
	return nil
}

// repoBlocks returns the line ranges of distro's repos, trailing blank lines excluded.
func repoBlocks(lines []string, distro string) [][2]int {
	var blocks [][2]int
	for i, l := range lines {
		if l != "  - name: "+distro {
			continue
		}
		end := i + 1
		for end < len(lines) && !strings.HasPrefix(lines[end], "  - ") && !strings.HasPrefix(lines[end], "  #") {
			end++
		}
		for end > i && strings.TrimSpace(lines[end-1]) == "" {
			end--
		}
		blocks = append(blocks, [2]int{i, end})
	}
	return blocks
}

// checkRepoCount parses the config and checks it has want repos named distro.
func checkRepoCount(config, distro string, want int) error {
	parsed, err := parseRepoConfig([]byte(config))
	if err != nil {
		return err
	}
	got := 0
	for _, r := range parsed.Repos {
		if r.Name == distro {
			got++
		}
	}
	if got != want {
		return fmt.Errorf("%d repos named %s, want %d", got, distro, want)
	}
	return nil
}

// dockerfileDirs hold the package, meta and repo Dockerfiles, one per image each.
var dockerfileDirs = []string{"build/package/docker", "build/package/docker/meta", "build/package/docker/repo"}

// addDockerfiles copies image's Dockerfile in each of dockerfileDirs for the new platform version.
func addDockerfiles(ws *workspace, image string, c copier) error {
	for _, dir := range dockerfileDirs {
		names, err := ws.list(dir)
		if err != nil {
			return err
		}
		var matches []string
		for _, n := range names {
			if strings.HasSuffix(n, ".Dockerfile") && (strings.HasPrefix(n, image+"-") || strings.HasPrefix(n, image+".")) {
				matches = append(matches, n)
			}
		}
		if len(matches) != 1 {
			return fmt.Errorf("%s: want one Dockerfile for %s, found %d", dir, image, len(matches))
		}
		src := path.Join(dir, matches[0])
		dst := path.Join(dir, c.copy(matches[0]))
		b, err := ws.read(src)
		if err != nil {
			return err
		}
		out := c.copy(string(b))
		if out == string(b) {
			return fmt.Errorf("%s: no version or codename to rewrite", src)
		}
		if ws.exists(dst) {
			return fmt.Errorf("%s already exists", dst)
		}
		ws.write(dst, []byte(out))
	}
	return nil
}

// addDistro copies d's template entry in distros.json after it and returns the template's image.
func addDistro(ws *workspace, d newDistro, c copier) (string, error) {
	b, err := ws.read(generate.DistrosFile)
	if err != nil {
		return "", err
	}
	ds, err := generate.ParseDistros(b)
	if err != nil {
		return "", fmt.Errorf("%s: %w", generate.DistrosFile, err)
	}
	i := slices.IndexFunc(ds, func(e generate.Distro) bool { return e.ID == d.Template })
	if i < 0 {
		return "", fmt.Errorf("%s: no distro %s", generate.DistrosFile, d.Template)
	}
	tmpl := ds[i]
	e := tmpl
	e.ID = d.ID
	e.Image = c.copy(tmpl.Image)
	e.Version = c.copy(tmpl.Version)
	e.Architectures = slices.Clone(tmpl.Architectures)
	out, err := generate.MarshalDistros(slices.Insert(ds, i+1, e))
	if err != nil {
		return "", err
	}
	if _, err := generate.ParseDistros(out); err != nil {
		return "", fmt.Errorf("%s: %w", generate.DistrosFile, err)
	}
	ws.write(generate.DistrosFile, out)
	return tmpl.Image, nil
}
