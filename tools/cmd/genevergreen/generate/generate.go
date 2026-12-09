// Copyright 2022 MongoDB Inc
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

package generate

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/evergreen-ci/shrub"
)

const (
	runOn = "ubuntu2204-small"

	mongoRepoOrg        = "https://repo.mongodb.org"
	mongoRepoEnterprise = "https://repo.mongodb.com"
	metaBuildFunc       = "docker build meta"
)

var (
	oses = []string{
		"suse15",
		"suse16",
		"centos8",
		"rhel9",
		"rhel10",
		"debian12",
		"debian13",
		"ubuntu22.04",
		"ubuntu24.04",
		"ubuntu26.04",
	}
	repos      = []string{"org", "enterprise"}
	postPkgImg = map[string]string{
		"suse15":      "suse15-rpm",
		"suse16":      "suse16-rpm",
		"centos8":     "centos8-rpm",
		"rhel9":       "rhel9-rpm",
		"rhel10":      "rhel10-rpm",
		"ubuntu22.04": "ubuntu22.04-deb",
		"ubuntu24.04": "ubuntu24.04-deb",
		"ubuntu26.04": "ubuntu26.04-deb",
		"debian12":    "debian12-deb",
		"debian13":    "debian13-deb",
	}
	newOs = map[string]string{
		"suse15":          "suse15",
		"suse16":          "suse16",
		"centos8":         "rhel80",
		"rhel9":           "rhel90",
		"rhel10":          "rhel10",
		"ubuntu22.04":     "ubuntu2204",
		"ubuntu24.04":     "ubuntu2404",
		"ubuntu26.04":     "ubuntu2604",
		"debian12":        "debian12",
		"debian13":        "debian13",
		"amazonlinux2023": "amazon2023",
	}
)

func newDependency(os, serverVersion, repo string) shrub.TaskDependency {
	return shrub.TaskDependency{
		Name:    fmt.Sprintf("push_atlascli_%s_%s_%s_%s_stable", newOs[os], repo, x86_64, strings.ReplaceAll(serverVersion, ".", "")),
		Variant: buildNamePrefix + strings.ReplaceAll(serverVersion, ".", ""),
	}
}

// newSnapshotDependency depends on the snapshot publish, so the test runs after publication.
func newSnapshotDependency(os, repo string) shrub.TaskDependency {
	return shrub.TaskDependency{
		Name:    fmt.Sprintf("push_atlascli_%s_%s_%s", newOs[os], repo, x86_64),
		Variant: "publish_atlascli_snapshot",
	}
}

// mongoRepoURL maps the edition (org, enterprise) to its repository base URL.
func mongoRepoURL(repo string) string {
	if repo == "enterprise" {
		return mongoRepoEnterprise
	}
	return mongoRepoOrg
}

// metaDockerVars builds the "docker build meta" arguments. atlasRepoVersion is "testing"
// (snapshot mode) or a released server version (release mode). mongodb-mongosh is not
// published to the testing repo, so mongoshRepoVersion always names a production path.
func metaDockerVars(os, repo, atlasRepoVersion, mongoshRepoVersion string) map[string]string {
	return map[string]string{
		"image":                postPkgImg[os],
		"mongo_repo":           mongoRepoURL(repo),
		"mongo_package":        "mongodb-" + repo,
		"atlas_repo_version":   atlasRepoVersion,
		"mongosh_repo_version": mongoshRepoVersion,
		"pgp_server_version":   getGpgServerVersion(mongoshRepoVersion),
	}
}

func RepoTasks(c *shrub.Configuration, m ServerMatrix) {
	for _, serverVersion := range m.Versions() {
		v := &shrub.Variant{
			BuildName:        fmt.Sprintf("test_repo_atlascli_%v", serverVersion),
			BuildDisplayName: fmt.Sprintf("Test atlascli on repo %v", serverVersion),
			DistroRunOn:      []string{runOn},
		}

		pkg := "mongodb-atlas-cli"
		entrypoint := "atlas"

		for _, os := range oses {
			for _, repo := range repos {
				if !m.Supports(serverVersion, newOs[os]) {
					continue
				}
				t := &shrub.Task{
					Name: fmt.Sprintf("test_repo_atlascli_%s_%s_%s", os, repo, serverVersion),
				}

				t = t.Stepback(false).
					GitTagOnly(true).
					Dependency(newDependency(os, serverVersion, repo)).
					Function("clone").
					Function("authenticate to ecr").
					FunctionWithVars("docker build repo", map[string]string{
						"server_version":     serverVersion,
						"pgp_server_version": getGpgServerVersion(serverVersion),
						"package":            pkg,
						"entrypoint":         entrypoint,
						"image":              os,
						"mongo_package":      "mongodb-" + repo,
						"mongo_repo":         mongoRepoURL(repo),
					})
				c.Tasks = append(c.Tasks, t)

				// Release-mode meta test: same publish dependency, production repo paths.
				meta := &shrub.Task{
					Name: fmt.Sprintf("test_repo_meta_atlascli_%s_%s_%s", os, repo, serverVersion),
				}
				meta = meta.Stepback(false).
					GitTagOnly(true).
					Dependency(newDependency(os, serverVersion, repo)).
					Function("clone").
					Function("authenticate to ecr").
					FunctionWithVars(metaBuildFunc, metaDockerVars(os, repo, serverVersion, serverVersion))
				c.Tasks = append(c.Tasks, meta)
				v.AddTasks(t.Name, meta.Name)
			}
		}

		c.Variants = append(c.Variants, v)
	}
}

func PostPkgTasks(c *shrub.Configuration) {
	v := &shrub.Variant{
		BuildName:        "pkg_smoke_tests_docker_atlascli_generated",
		BuildDisplayName: "Generated post packaging smoke tests (Docker / atlascli)",
		DistroRunOn:      []string{runOn},
	}

	for _, os := range oses {
		t := &shrub.Task{
			Name: "pkg_test_atlascli_docker_" + os,
		}
		t = t.Dependency(shrub.TaskDependency{
			Name:    "package_goreleaser",
			Variant: "goreleaser_atlascli_snapshot",
		}).Function("clone").
			Function("authenticate to ecr").
			FunctionWithVars("docker build", map[string]string{
				"image": postPkgImg[os],
			})
		c.Tasks = append(c.Tasks, t)
		v.AddTasks(t.Name)
	}

	c.Variants = append(c.Variants, v)
}

// PostPkgMetaTasks generates the snapshot-mode meta package tests: on every master push,
// install the published meta package from the testing repo to validate the publish. The
// testing repo has no per-server-version paths, so per-version coverage is RepoTasks'
// release-mode meta tasks. Distros the snapshot publish does not reach stay release-only.
func PostPkgMetaTasks(c *shrub.Configuration, m ServerMatrix) {
	v := &shrub.Variant{
		BuildName:        "pkg_smoke_tests_docker_meta_atlascli_generated",
		BuildDisplayName: "Generated post packaging smoke tests (Meta / atlascli)",
		DistroRunOn:      []string{runOn},
	}

	mongoshRepoVersion := m.Versions()[len(m.Versions())-1]
	for _, os := range oses {
		if !m.Supports(snapshotServerVersion, newOs[os]) {
			continue
		}
		for _, repo := range repos {
			t := &shrub.Task{
				Name: "pkg_test_atlascli_meta_docker_" + os + "_" + repo,
			}
			t = t.Dependency(newSnapshotDependency(os, repo)).
				Function("clone").
				Function("authenticate to ecr").
				FunctionWithVars(metaBuildFunc, metaDockerVars(os, repo, "testing", mongoshRepoVersion))

			c.Tasks = append(c.Tasks, t)
			v.AddTasks(t.Name)
		}
	}

	c.Variants = append(c.Variants, v)
}

func getGpgServerVersion(serverVersion string) string {
	major := strings.Split(serverVersion, ".")[0]
	// 9.x and later share one key per major, e.g. server-9.asc
	if n, err := strconv.Atoi(major); err == nil && n >= 9 {
		return major
	}
	// minor version uses the same major version gpg key e.g. 8.2 uses 8.0 gpg key
	return major + ".0"
}

const (
	buildNamePrefix       = "generated_release_atlascli_publish_"
	snapshotServerVersion = "8.0"
)

func PublishStableTasks(c *shrub.Configuration, m ServerMatrix) {
	dependency := []shrub.TaskDependency{
		{
			Name:    "compile",
			Variant: "code_health",
		},
		{
			Name:    "package_goreleaser",
			Variant: "release_atlascli_github",
		},
	}

	for _, sv := range m.Versions() {
		v := &shrub.Variant{
			BuildName:        buildNamePrefix + strings.ReplaceAll(sv, ".", ""),
			BuildDisplayName: "Publish atlascli yum/apt " + sv,
			DistroRunOn:      []string{"rhel80-small"},
		}
		publishVariant(
			c,
			m,
			v,
			sv,
			"_stable",
			dependency,
			true,
		)
	}
}

func PublishSnapshotTasks(c *shrub.Configuration, m ServerMatrix) error {
	if _, ok := m[snapshotServerVersion]; !ok {
		return fmt.Errorf("server matrix has no snapshot version %s", snapshotServerVersion)
	}
	dependency := []shrub.TaskDependency{
		{
			Name:    "compile",
			Variant: "code_health",
		},
		{
			Name:    "package_goreleaser",
			Variant: "goreleaser_atlascli_snapshot",
		},
	}
	v := &shrub.Variant{BuildName: "publish_atlascli_snapshot"}
	publishVariant(
		c,
		m,
		v,
		snapshotServerVersion,
		"",
		dependency,
		false,
	)
	return nil
}
