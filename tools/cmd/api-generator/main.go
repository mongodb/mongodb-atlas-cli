// Copyright 2024 MongoDB Inc
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package main

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"go/format"
	"io"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"text/template"
	"time"
	"unicode"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/iancoleman/strcase"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/internal/metadatatypes"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/shared/api"
	"github.com/spf13/cobra"
)

//go:embed commands_gen.go.tmpl
var commandsTemplateContent string

//go:embed metadata.go.tmpl
var metadataTemplateContent string

type OutputType string

const (
	Commands OutputType = "commands"
	Metadata OutputType = "metadata"
)

// Returns all possible values of OutputType.
func AllOutputTypes() []OutputType {
	return []OutputType{Commands, Metadata}
}

func main() {
	var (
		specPath      string
		hierarchyPath string
		outputTypeStr string
	)

	var rootCmd = &cobra.Command{
		Use:   "api-generator",
		Short: "CLI which generates api command definitions from a OpenAPI spec",
		RunE: func(command *cobra.Command, _ []string) error {
			outputType := OutputType(outputTypeStr)
			if !slices.Contains(AllOutputTypes(), outputType) {
				return fmt.Errorf("'%s' is not a valid output type", outputType)
			}

			return run(command.Context(), specPath, hierarchyPath, outputType, command.OutOrStdout())
		},
	}

	rootCmd.Flags().StringVar(&specPath, "spec", "", "Path to spec file")
	_ = rootCmd.MarkFlagFilename("spec")

	rootCmd.Flags().StringVar(&hierarchyPath, "hierarchy", "", "Path to hierarchy file (optional, drives curated commands)")
	_ = rootCmd.MarkFlagFilename("hierarchy")

	rootCmd.Flags().StringVar(&outputTypeStr, "output-type", "", "Set output type [commands/metadata]")

	if err := rootCmd.Execute(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}

func run(ctx context.Context, specPath, hierarchyPath string, outputType OutputType, w io.Writer) error {
	var spec io.Reader = os.Stdin
	if specPath != "" {
		specFile, err := os.OpenFile(specPath, os.O_RDONLY, os.ModePerm)
		if err != nil {
			return err
		}
		spec = specFile
		defer specFile.Close()
	}

	now := time.Now()

	switch outputType {
	case Commands:
		return convertSpecToAPICommandsWithHierarchy(ctx, now, spec, w, hierarchyPath)
	case Metadata:
		return convertSpecToMetadata(ctx, now, spec, w)
	default:
		return fmt.Errorf("'%s' is not a valid outputType", outputType)
	}
}

func convertSpecToAPICommands(ctx context.Context, now time.Time, r io.Reader, w io.Writer) error {
	return convertSpecToAPICommandsWithHierarchy(ctx, now, r, w, "")
}

func convertSpecToAPICommandsWithHierarchy(ctx context.Context, now time.Time, r io.Reader, w io.Writer, hierarchyPath string) error {
	var hierarchy *Hierarchy
	if hierarchyPath != "" {
		var err error
		hierarchy, err = loadHierarchy(hierarchyPath)
		if err != nil {
			return err
		}
	}

	return convertSpec(ctx, now, r, w, func(now time.Time, spec *openapi3.T) ([]*TreeGroup, error) {
		groups, err := specToCommands(now, spec)
		if err != nil {
			return nil, err
		}

		return buildCommandTree(groups, hierarchy)
	}, commandsTemplateContent)
}

func convertSpecToMetadata(ctx context.Context, now time.Time, r io.Reader, w io.Writer) error {
	return convertSpec(ctx, now, r, w, func(_ time.Time, spec *openapi3.T) (metadatatypes.Metadata, error) {
		return specToMetadata(spec)
	}, metadataTemplateContent)
}

func convertSpec[T any](ctx context.Context, now time.Time, r io.Reader, w io.Writer, mapper func(now time.Time, spec *openapi3.T) (T, error), templateContent string) error {
	specBytes, err := io.ReadAll(r)
	if err != nil {
		return fmt.Errorf("failed to read spec, error: %w", err)
	}

	spec, err := loadSpec(bytes.NewReader(specBytes))
	if err != nil {
		return fmt.Errorf("failed to load spec, error: %w", err)
	}

	if templateContent != metadataTemplateContent {
		// Validate a deduplicated copy: some paths are structurally identical but use different
		// parameter names, which kin-openapi treats as conflicting. Dedup the copy only so the
		// original spec retains correct parameter names for command generation.
		specCopy, err := loadSpec(bytes.NewReader(specBytes))
		if err != nil {
			return fmt.Errorf("failed to load spec copy for validation, error: %w", err)
		}
		deduplicateConflictingPaths(specCopy)
		if err := specCopy.Validate(ctx, openapi3.DisableSchemaPatternValidation(), openapi3.DisableExamplesValidation()); err != nil {
			return fmt.Errorf("spec validation failed, error: %w", err)
		}
	}

	commands, err := mapper(now, spec)
	if err != nil {
		return fmt.Errorf("failed convert spec to api commands: %w", err)
	}

	return writeCommands(now, w, templateContent, commands)
}

var pathParamPattern = regexp.MustCompile(`\{[^}]+\}`)

// deduplicateConflictingPaths merges paths that are structurally identical but use different
// parameter names (e.g. /groups/{groupId}/load/{sampleDatasetId} vs /groups/{groupId}/load/{name}).
// OpenAPI treats these as conflicting; we merge all operations into the first occurrence and discard the rest.
func deduplicateConflictingPaths(spec *openapi3.T) {
	seen := make(map[string]string) // normalized path -> first real path
	for _, path := range spec.Paths.Keys() {
		normalized := pathParamPattern.ReplaceAllString(path, "{}")
		if firstPath, exists := seen[normalized]; exists {
			// Merge operations from this duplicate into the first path
			first := spec.Paths.Value(firstPath)
			duplicate := spec.Paths.Value(path)
			for verb, op := range duplicate.Operations() {
				normalizePathParameterNames(op, path, firstPath)
				first.SetOperation(verb, op)
			}
			spec.Paths.Delete(path)
		} else {
			seen[normalized] = path
		}
	}
}

// normalizePathParameterNames rewrites an operation's path parameter names to match the path it
// is merged into. This is only applied to the validation copy, so command generation can retain
// each operation's original parameter names.
func normalizePathParameterNames(operation *openapi3.Operation, sourcePath, targetPath string) {
	sourceParams := pathParamPattern.FindAllString(sourcePath, -1)
	targetParams := pathParamPattern.FindAllString(targetPath, -1)
	if len(sourceParams) != len(targetParams) {
		return
	}

	parameterNames := make(map[string]string, len(sourceParams))
	for i, sourceParam := range sourceParams {
		sourceName := strings.Trim(sourceParam, "{}")
		targetName := strings.Trim(targetParams[i], "{}")
		if sourceName != targetName {
			parameterNames[sourceName] = targetName
		}
	}

	for j, parameterRef := range operation.Parameters {
		if parameterRef == nil || parameterRef.Value == nil || parameterRef.Value.In != pathParameterLocation {
			continue
		}

		targetName, ok := parameterNames[parameterRef.Value.Name]
		if !ok {
			continue
		}

		// Clone the references so shared component parameters aren't changed by validation.
		parameterRefCopy := *parameterRef
		parameterCopy := *parameterRef.Value
		parameterCopy.Name = targetName
		parameterRefCopy.Value = &parameterCopy
		operation.Parameters[j] = &parameterRefCopy
	}
}

func loadSpec(r io.Reader) (*openapi3.T, error) {
	loader := openapi3.NewLoader()
	return loader.LoadFromIoReader(r)
}

// goVarName converts a tag name into a Go identifier for the generated tree,
// e.g. "Atlas Search" -> "atlasSearchCmd".
func goVarName(tag string) string {
	var builder strings.Builder
	for _, r := range tag {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			builder.WriteRune(r)
		}
	}
	return strcase.ToLowerCamel(builder.String()) + "Cmd"
}

func sortedKeys(v any) []string {
	if reflect.TypeOf(v).Kind() != reflect.Map {
		return nil
	}

	if reflect.TypeOf(v).Key().Kind() != reflect.String {
		return nil
	}

	keys := make([]string, 0, reflect.ValueOf(v).Len())
	for _, key := range reflect.ValueOf(v).MapKeys() {
		keys = append(keys, key.String())
	}

	slices.Sort(keys)

	return keys
}

func writeCommands[T any](now time.Time, w io.Writer, templateContent string, data T) error {
	tmpl, err := template.New("output").Funcs(template.FuncMap{
		"currentYear": func() int {
			return now.UTC().Year()
		},
		"replace": func(o, n, s string) string {
			return strings.ReplaceAll(s, o, n)
		},
		"goVarName":  goVarName,
		"sortedKeys": sortedKeys,
		"createVersion": func(version api.Version) string {
			switch v := version.(type) {
			case api.PreviewVersion:
				return "shared_api.NewPreviewVersion()"
			case api.UpcomingVersion:
				return fmt.Sprintf("shared_api.NewUpcomingVersion(%d, %d, %d)", v.Date.Year, v.Date.Month, v.Date.Day)
			case api.StableVersion:
				return fmt.Sprintf("shared_api.NewStableVersion(%d, %d, %d)", v.Date.Year, v.Date.Month, v.Date.Day)
			}

			panic("unreachable")
		},
		"createSunset": func(t *time.Time) string {
			if t == nil {
				return "nil"
			}
			return fmt.Sprintf("shared_api.NewSunset(%d, %d, %d)", t.Year(), int(t.Month()), t.Day())
		},
	}).Parse(templateContent)
	if err != nil {
		return err
	}

	// Write template output to a buffer first
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return err
	}

	// Format the generated code
	formatted, err := format.Source(buf.Bytes())
	if err != nil {
		return fmt.Errorf("failed to format generated code: %w", err)
	}

	_, err = w.Write(formatted)
	return err
}
