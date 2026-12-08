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
	"go/format"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	publishGo  = "tools/cmd/genevergreen/generate/publish.go"
	generateGo = "tools/cmd/genevergreen/generate/generate.go"
)

// addGoTableEntries adds d to genevergreen's distros, newOs and, where its template image has them, oses and postPkgImg.
func addGoTableEntries(ws *workspace, d newDistro, image string, c copier) error {
	if err := editGo(ws, publishGo, func(src string) (string, error) {
		return copyRequiredEntry(src, "var distros = map[string]Platform{", d.Template, c)
	}); err != nil {
		return err
	}
	return editGo(ws, generateGo, func(src string) (string, error) {
		src, err := copyRequiredEntry(src, "newOs = map[string]string{", image, c)
		if err != nil {
			return "", err
		}
		for _, decl := range []string{"oses = []string{", "postPkgImg = map[string]string{"} {
			if src, _, err = copyEntry(src, decl, image, c); err != nil {
				return "", err
			}
		}
		return src, nil
	})
}

// imageOf returns the genevergreen image name of distro, e.g. ubuntu26.04 for ubuntu2604.
func imageOf(src, distro string) (string, error) {
	lines, start, end, err := block(src, "newOs = map[string]string{")
	if err != nil {
		return "", err
	}
	re := regexp.MustCompile(`^\s*"([^"]+)":\s*"` + regexp.QuoteMeta(distro) + `",$`)
	for _, l := range lines[start:end] {
		if m := re.FindStringSubmatch(l); m != nil {
			return m[1], nil
		}
	}
	return "", fmt.Errorf("%s has no newOs entry", distro)
}

func editGo(ws *workspace, path string, edit func(string) (string, error)) error {
	b, err := ws.read(path)
	if err != nil {
		return err
	}
	src, err := edit(string(b))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	formatted, err := format.Source([]byte(src))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	ws.write(path, formatted)
	return nil
}

func copyRequiredEntry(src, decl, key string, c copier) (string, error) {
	out, found, err := copyEntry(src, decl, key, c)
	if err == nil && !found {
		err = fmt.Errorf("%s has no %q entry", strings.TrimSuffix(decl, "{"), key)
	}
	return out, err
}

// copyEntry inserts a copy of the key entry of the literal opened by decl after the entry.
func copyEntry(src, decl, key string, c copier) (string, bool, error) {
	lines, start, end, err := block(src, decl)
	if err != nil {
		return "", false, err
	}
	quoted := strconv.Quote(key)
	for i := start; i < end; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(trimmed, quoted+":") && trimmed != quoted+"," {
			continue
		}
		last := i
		if strings.HasSuffix(trimmed, "{") {
			closing := indentOf(lines[i]) + "},"
			for last < end && lines[last] != closing {
				last++
			}
			if last == end {
				return "", false, fmt.Errorf("entry %q isn't closed", key)
			}
		}
		entry := c.copy(strings.Join(lines[i:last+1], "\n"))
		out := slices.Concat(lines[:last+1], []string{entry}, lines[last+1:])
		return strings.Join(out, "\n"), true, nil
	}
	return src, false, nil
}

// block returns src's lines and the line range inside the literal opened by decl, compared ignoring alignment.
func block(src, decl string) ([]string, int, int, error) {
	lines := strings.Split(src, "\n")
	for i, l := range lines {
		if strings.Join(strings.Fields(l), " ") != decl {
			continue
		}
		closing := indentOf(l) + "}"
		for j := i + 1; j < len(lines); j++ {
			if lines[j] == closing {
				return lines, i + 1, j, nil
			}
		}
		return nil, 0, 0, fmt.Errorf("%q isn't closed", decl)
	}
	return nil, 0, 0, fmt.Errorf("no %q", decl)
}

func indentOf(line string) string {
	return line[:len(line)-len(strings.TrimLeft(line, "\t "))]
}
