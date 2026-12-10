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

package generate

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// DistrosFile is distros.json relative to the repo root; tools/cmd/servermatrix edits it.
const DistrosFile = "tools/cmd/genevergreen/generate/distros.json"

//go:embed distros.json
var distrosJSON []byte

// Distro is a platform Atlas CLI publishes packages to. If you add one, also add it to build/ci/repo_config.yaml.
type Distro struct {
	ID            string   `json:"id"`
	Extension     string   `json:"ext"`
	Architectures []string `json:"archs"`
	// Image is the Evergreen OS and Docker image name, e.g. ubuntu26.04.
	Image string `json:"image"`
	// Tested distros get repo and post-package test tasks.
	Tested bool `json:"tested"`
	// Family and Version make up the download label, e.g. Ubuntu 26.04.
	Family  string `json:"family"`
	Version string `json:"version"`
}

var (
	allDistros = mustParseDistros(distrosJSON)

	distros, oses, postPkgImg, newOs = tables(allDistros)
)

// tables builds the generator's lookups: distros by ID, tested images, post-package image by image, and distro by image.
func tables(ds []Distro) (map[string]Platform, []string, map[string]string, map[string]string) {
	byID := map[string]Platform{}
	var tested []string
	pkgImg := map[string]string{}
	byImage := map[string]string{}
	for _, d := range ds {
		byID[d.ID] = Platform{extension: d.Extension, architectures: d.Architectures}
		byImage[d.Image] = d.ID
		if d.Tested {
			tested = append(tested, d.Image)
			pkgImg[d.Image] = d.Image + "-" + d.Extension
		}
	}
	return byID, tested, pkgImg, byImage
}

func mustParseDistros(b []byte) []Distro {
	d, err := ParseDistros(b)
	if err != nil {
		panic(fmt.Sprintf("%s: %v", DistrosFile, err))
	}
	return d
}

// ParseDistros decodes and validates distros.json.
func ParseDistros(b []byte) ([]Distro, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var ds []Distro
	if err := dec.Decode(&ds); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected data after distros")
	}
	ids := map[string]bool{}
	images := map[string]bool{}
	for _, d := range ds {
		switch {
		case d.ID == "" || d.Image == "" || d.Family == "" || d.Version == "":
			return nil, fmt.Errorf("distro %q: id, image, family and version are required", d.ID)
		case d.Extension != deb && d.Extension != rpm:
			return nil, fmt.Errorf("distro %s: invalid ext %q", d.ID, d.Extension)
		case len(d.Architectures) == 0:
			return nil, fmt.Errorf("distro %s: no archs", d.ID)
		case ids[d.ID]:
			return nil, fmt.Errorf("distro %s: duplicate id", d.ID)
		case images[d.Image]:
			return nil, fmt.Errorf("distro %s: duplicate image %s", d.ID, d.Image)
		}
		ids[d.ID] = true
		images[d.Image] = true
	}
	return ds, nil
}

// MarshalDistros writes distros.json, one distro per line.
func MarshalDistros(ds []Distro) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("[\n")
	for i, d := range ds {
		line, err := json.Marshal(d)
		if err != nil {
			return nil, err
		}
		b.Write(line)
		if i < len(ds)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	b.WriteString("]\n")
	return b.Bytes(), nil
}

// DownloadLabel lists the families and versions of ext's distros, e.g. "Debian 12, 13 / Ubuntu 22.04, 24.04".
func DownloadLabel(ext string) string {
	return labelFor(allDistros, ext)
}

func labelFor(ds []Distro, ext string) string {
	var families []string
	versions := map[string][]string{}
	for _, d := range ds {
		if d.Extension != ext {
			continue
		}
		if !slices.Contains(families, d.Family) {
			families = append(families, d.Family)
		}
		versions[d.Family] = append(versions[d.Family], d.Version)
	}
	parts := make([]string, len(families))
	for i, f := range families {
		parts[i] = f + " " + strings.Join(versions[f], ", ")
	}
	return strings.Join(parts, " / ")
}
