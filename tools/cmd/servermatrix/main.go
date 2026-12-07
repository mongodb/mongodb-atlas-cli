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
	b, err := os.ReadFile(exceptionsPath)
	if err != nil {
		return err
	}
	exceptions, err := parseExceptions(b)
	if err != nil {
		return fmt.Errorf("%s: %w", exceptionsPath, err)
	}
	f, err := fetchFeed(ctx, feedURL)
	if err != nil {
		return err
	}
	res, err := update(current, f, exceptions)
	if err != nil {
		return err
	}
	out, err := marshalMatrix(res.Matrix)
	if err != nil {
		return err
	}
	const permissions = 0o600
	if err := os.WriteFile(matrixPath, out, permissions); err != nil {
		return err
	}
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
	for _, p := range res.RemovedPairs {
		fmt.Fprintf(w, "removed %s by exception\n", p)
	}
}

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
		log.Fatal(err)
	}
}
