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

// servermatrix updates build/ci/server-matrix.json from the Server release feed.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"slices"
	"strings"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/cmd/genevergreen/generate"
)

func run(ctx context.Context, args []string, w io.Writer) error {
	var feedURL, matrixPath, exceptionsPath, prTextPath string
	fs := flag.NewFlagSet("servermatrix", flag.ContinueOnError)
	fs.StringVar(&feedURL, "feed", "https://downloads.mongodb.org/full.json", "Server release feed URL")
	fs.StringVar(&matrixPath, "matrix", "build/ci/server-matrix.json", "server matrix to update")
	fs.StringVar(&exceptionsPath, "exceptions", "build/ci/server-matrix-exceptions.yaml", "pairs where Atlas CLI differs from Server")
	fs.StringVar(&prTextPath, "pr-text", "", "if set, write the bot PR title and body as JSON to this file")
	if err := fs.Parse(args); err != nil {
		return err
	}

	current, err := generate.LoadServerMatrix(matrixPath)
	if err != nil {
		return err
	}
	publish, err := loadDistroIDs()
	if err != nil {
		return err
	}
	b, err := os.ReadFile(exceptionsPath)
	if err != nil {
		return err
	}
	exceptions, err := parseExceptions(b, publish)
	if err != nil {
		return fmt.Errorf("%s: %w", exceptionsPath, err)
	}
	f, err := fetchFeed(ctx, feedURL)
	if err != nil {
		return err
	}
	res, err := update(ctx, current, f, exceptions, publish)
	if err != nil {
		return err
	}
	out, err := marshalMatrix(res.Matrix)
	if err != nil {
		return err
	}
	// Paths are relative to the working directory, the repo root.
	ws := newWorkspace("")
	ws.write(matrixPath, out)
	for _, d := range res.Adopted {
		if err := addPlatformFiles(ws, d); err != nil {
			return fmt.Errorf("adopting %s: %w", d.ID, err)
		}
	}
	if err := ws.commit(); err != nil {
		return err
	}
	const permissions = 0o600
	if prTextPath != "" {
		prJSON, err := json.Marshal(newPRText(res, f.SHA256))
		if err != nil {
			return err
		}
		if err := os.WriteFile(prTextPath, prJSON, permissions); err != nil {
			return err
		}
	}
	printSummary(w, res)
	return nil
}

// loadDistroIDs reads the distros Atlas CLI publishes to from distros.json, the file adoption edits.
func loadDistroIDs() ([]string, error) {
	b, err := os.ReadFile(generate.DistrosFile)
	if err != nil {
		return nil, err
	}
	ds, err := generate.ParseDistros(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", generate.DistrosFile, err)
	}
	ids := make([]string, len(ds))
	for i, d := range ds {
		ids[i] = d.ID
	}
	slices.Sort(ids)
	return ids, nil
}

// addPlatformFiles adds d to distros.json, the repo config and the Dockerfiles, copied from its template.
func addPlatformFiles(ws *workspace, d newDistro) error {
	from, _ := parsePlatform(d.Template)
	to, _ := parsePlatform(d.ID)
	var fromCodename string
	if d.Codename != "" {
		var err error
		if fromCodename, err = templateCodename(ws, d.Template); err != nil {
			return err
		}
	}
	c := newCopier(from, to, fromCodename, d.Codename)

	image, err := addDistro(ws, d, c)
	if err != nil {
		return err
	}
	if err := addRepoConfig(ws, d, c); err != nil {
		return err
	}
	return addDockerfiles(ws, image, c)
}

func printSummary(w io.Writer, res *result) {
	if !res.changed() {
		fmt.Fprintln(w, "server matrix unchanged")
	}
	for _, sv := range res.AddedVersions {
		fmt.Fprintf(w, "added version %s: %s\n", sv, strings.Join(res.Matrix[sv], ", "))
	}
	for _, p := range res.AddedPairs {
		fmt.Fprintf(w, "added %s\n", p)
	}
	for _, p := range res.RetiredPairs {
		fmt.Fprintf(w, "retired %s\n", p)
	}
	for _, p := range res.RemovedPairs {
		fmt.Fprintf(w, "removed %s by exception\n", p)
	}
	for _, d := range res.Adopted {
		fmt.Fprintf(w, "adopted %s from %s\n", d.ID, d.Template)
	}
	for _, n := range res.NotAdopted {
		fmt.Fprintf(w, "not adopted %s: %s\n", n.Target, n.Reason)
	}
}

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		log.Fatal(err)
	}
}
