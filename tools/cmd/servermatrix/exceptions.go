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
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/cmd/genevergreen/generate"
	"gopkg.in/yaml.v3"
)

var jiraRe = regexp.MustCompile(`^[A-Z]+-\d+$`)

type exception struct {
	Version string `yaml:"version"`
	Distro  string `yaml:"distro"`
	Action  string `yaml:"action"`
	Jira    string `yaml:"jira"`
}

const (
	actionAdd    = "add"
	actionRemove = "remove"
)

func applyExceptions(m generate.ServerMatrix, exceptions []exception) error {
	for _, e := range exceptions {
		ds, ok := m[e.Version]
		if !ok {
			return fmt.Errorf("exception %s: version not in the matrix", pair{e.Version, e.Distro})
		}
		switch e.Action {
		case actionAdd:
			if !slices.Contains(ds, e.Distro) {
				m[e.Version] = append(ds, e.Distro)
			}
		case actionRemove:
			m[e.Version] = slices.DeleteFunc(ds, func(d string) bool { return d == e.Distro })
		}
	}
	return nil
}

func parseExceptions(b []byte) ([]exception, error) {
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	var exceptions []exception
	if err := dec.Decode(&exceptions); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, errors.New("exceptions must be a single YAML document")
	}
	publish := generate.PublishDistros()
	seen := map[pair]bool{}
	for _, e := range exceptions {
		p := pair{e.Version, e.Distro}
		if !generate.IsMinorVersion(e.Version) {
			return nil, fmt.Errorf("exception %s: invalid version, want major.minor", p)
		}
		if !slices.Contains(publish, e.Distro) {
			return nil, fmt.Errorf("exception %s: unknown distro", p)
		}
		if e.Action != actionAdd && e.Action != actionRemove {
			return nil, fmt.Errorf("exception %s: invalid action %q", p, e.Action)
		}
		if !jiraRe.MatchString(e.Jira) {
			return nil, fmt.Errorf("exception %s: invalid jira %q", p, e.Jira)
		}
		if seen[p] {
			return nil, fmt.Errorf("exception %s: duplicate", p)
		}
		seen[p] = true
	}
	return exceptions, nil
}

// hasException reports whether an exception covers p.
func hasException(exceptions []exception, p pair) bool {
	return slices.ContainsFunc(exceptions, func(e exception) bool {
		return e.Version == p.Version && e.Distro == p.Distro
	})
}
