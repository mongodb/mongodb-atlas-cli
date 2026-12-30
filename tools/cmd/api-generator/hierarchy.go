// Copyright 2025 MongoDB Inc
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
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/iancoleman/strcase"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/shared/api"
	"gopkg.in/yaml.v3"
)

// Hierarchy mirrors the manual hierarchy file: group -> entity -> operation
// slots. Each slot maps to a spec operationId and may carry templates.
// ExcludedOperationIds lists operations that are deliberately not generated;
// everything else must be placed in the hierarchy.
type Hierarchy struct {
	Groups               map[string]HierarchyGroup `yaml:"groups"`
	ExcludedOperationIds []string                  `yaml:"excludedOperationIds"`
}

type HierarchyGroup struct {
	Description string                     `yaml:"description"`
	Entities    map[string]HierarchyEntity `yaml:"entities"`
}

type HierarchyEntity struct {
	Description string                     `yaml:"description"`
	Crud        HierarchyCrud              `yaml:"crud"`
	Actions     map[string]OperationConfig `yaml:"actions"`
	Components  map[string]HierarchyEntity `yaml:"components"`
}

type HierarchyCrud struct {
	Create *OperationConfig `yaml:"create"`
	Read   *OperationConfig `yaml:"read"`
	Update *OperationConfig `yaml:"update"`
	Delete *OperationConfig `yaml:"delete"`
	List   *OperationConfig `yaml:"list"`
}

type OperationConfig struct {
	OperationID string   `yaml:"operationId"`
	Templates   []string `yaml:"templates"`
}

// UnmarshalYAML accepts either a plain operationId string or a map with
// operationId and templates.
func (c *OperationConfig) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		return value.Decode(&c.OperationID)
	}

	type rawConfig OperationConfig
	return value.Decode((*rawConfig)(c))
}

func loadHierarchy(path string) (*Hierarchy, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var hierarchy Hierarchy
	if err := yaml.Unmarshal(data, &hierarchy); err != nil {
		return nil, fmt.Errorf("failed to parse hierarchy file: %w", err)
	}

	return &hierarchy, nil
}

// TreeGroup is one cobra group in the generated tree. Groups form a flat list
// in creation order: each group is created, receives its commands, and is then
// attached to its parent. ParentVar is empty for the root command itself.
type TreeGroup struct {
	VarName     string
	ParentVar   string
	Name        string
	Description string
	// GroupID groups this group in the help output of its parent
	// ("components" for hierarchy components). Empty means the default section.
	GroupID  string
	Commands []api.Command
}

// buildCommandTree converts the tag-based command groups into the cobra tree.
// With a hierarchy, every group and operation must be placed explicitly:
// groups not in the hierarchy are an error unless all their operations are
// excluded, and operations not referenced by the hierarchy are an error
// unless listed in excludedOperationIds. Without a hierarchy the tag-based
// tree is kept.
func buildCommandTree(groups api.GroupedAndSortedCommands, hierarchy *Hierarchy) ([]*TreeGroup, error) {
	commandsByOperationID := make(map[string]api.Command)
	groupsByTag := make(map[string]api.Group)
	for _, group := range groups {
		groupsByTag[group.Name] = group
		for _, command := range group.Commands {
			commandsByOperationID[command.OperationID] = command
		}
	}

	if hierarchy == nil {
		blocks := make([][]*TreeGroup, 0, len(groups))
		for _, group := range groups {
			blocks = append(blocks, []*TreeGroup{{
				VarName:     goVarName(group.Name),
				ParentVar:   "apiCmd",
				Name:        strcase.ToLowerCamel(group.Name),
				Description: group.Description,
				Commands:    group.Commands,
			}})
		}
		return flattenBlocks(blocks), nil
	}

	excluded := make(map[string]struct{}, len(hierarchy.ExcludedOperationIds))
	for _, operationID := range hierarchy.ExcludedOperationIds {
		if _, ok := commandsByOperationID[operationID]; !ok {
			return nil, fmt.Errorf("excludedOperationIds: operationId %q does not exist in the spec", operationID)
		}
		excluded[operationID] = struct{}{}
	}

	for tag := range hierarchy.Groups {
		if _, ok := groupsByTag[tag]; !ok {
			return nil, fmt.Errorf("hierarchy group %q does not match any spec tag", tag)
		}
	}

	// Each block holds a root group followed by its nested groups in creation
	// order, so parent variables are always defined before they are referenced.
	blocks := make([][]*TreeGroup, 0, len(groups))
	for _, group := range groups {
		// Excluded operations are not generated.
		remaining := make([]api.Command, 0, len(group.Commands))
		for _, command := range group.Commands {
			if _, ok := excluded[command.OperationID]; !ok {
				remaining = append(remaining, command)
			}
		}

		hierarchyGroup, covered := hierarchy.Groups[group.Name]
		if !covered {
			if len(remaining) == 0 {
				continue
			}
			return nil, fmt.Errorf("group %q is not in the hierarchy; place it or exclude its operations", group.Name)
		}

		block, err := buildCuratedBlock(group.Name, hierarchyGroup, api.Group{
			Name:        group.Name,
			Description: group.Description,
			Commands:    remaining,
		}, commandsByOperationID, excluded)
		if err != nil {
			return nil, err
		}

		blocks = append(blocks, block)
	}

	sort.Slice(blocks, func(i, j int) bool {
		return blocks[i][0].Name < blocks[j][0].Name
	})

	return flattenBlocks(blocks), nil
}

func flattenBlocks(blocks [][]*TreeGroup) []*TreeGroup {
	tree := make([]*TreeGroup, 0, len(blocks))
	for _, block := range blocks {
		tree = append(tree, block...)
	}
	return tree
}

// buildCuratedBlock builds the root group of a curated tag and its nested
// groups. The hierarchy must reference every operation of the group:
// unreferenced operations are an error, not a default.
func buildCuratedBlock(tag string, hierarchyGroup HierarchyGroup, group api.Group, commandsByOperationID map[string]api.Command, excluded map[string]struct{}) ([]*TreeGroup, error) {
	description, err := Clean(hierarchyGroup.Description)
	if err != nil {
		return nil, fmt.Errorf("failed to clean description of group %q: %w", tag, err)
	}

	root := &TreeGroup{
		VarName:     goVarName(tag),
		ParentVar:   "apiCmd",
		Name:        strcase.ToKebab(tag),
		Description: description,
	}
	if root.Description == "" {
		root.Description = group.Description
	}

	block := []*TreeGroup{root}
	used := make(map[string]struct{})
	for _, entityName := range sortedKeysOf(hierarchyGroup.Entities) {
		entity := hierarchyGroup.Entities[entityName]
		target := root
		if !entityMatchesGroup(entityName, tag) {
			entityDescription, err := Clean(entity.Description)
			if err != nil {
				return nil, fmt.Errorf("failed to clean description of entity %q: %w", entityName, err)
			}
			target = &TreeGroup{
				VarName:     childVarName(root.VarName, entityName),
				ParentVar:   root.VarName,
				Name:        strcase.ToKebab(entityName),
				Description: entityDescription,
				GroupID:     "components",
			}
			block = append(block, target)
		}

		if err := addEntityCommands(&block, target, entity, commandsByOperationID, used, excluded); err != nil {
			return nil, fmt.Errorf("hierarchy group %q entity %q: %w", tag, entityName, err)
		}
	}

	// The hierarchy is the complete source of truth for curated groups:
	// every operation must be placed explicitly, so new spec endpoints
	// force a curation decision instead of a silent default.
	var unreferenced []string
	for _, command := range group.Commands {
		if _, ok := used[command.OperationID]; !ok {
			unreferenced = append(unreferenced, command.OperationID)
		}
	}
	if len(unreferenced) > 0 {
		return nil, fmt.Errorf("hierarchy group %q does not reference operations: %s", tag, strings.Join(unreferenced, ", "))
	}

	return block, nil
}

// addEntityCommands appends the crud slots, actions and components of an entity
// to its target group. Nested components become child groups appended to tree.
func addEntityCommands(tree *[]*TreeGroup, target *TreeGroup, entity HierarchyEntity, commandsByOperationID map[string]api.Command, used, excluded map[string]struct{}) error {
	slots := []struct {
		name   string
		config *OperationConfig
	}{
		{"create", entity.Crud.Create},
		{"read", entity.Crud.Read},
		{"update", entity.Crud.Update},
		{"delete", entity.Crud.Delete},
		{"list", entity.Crud.List},
	}

	for _, slot := range slots {
		if slot.config == nil {
			continue
		}
		if err := addSlotCommand(target, slot.name, "crud", *slot.config, commandsByOperationID, used, excluded); err != nil {
			return err
		}
	}

	for _, actionName := range sortedKeysOf(entity.Actions) {
		if err := addSlotCommand(target, strcase.ToKebab(actionName), "actions", entity.Actions[actionName], commandsByOperationID, used, excluded); err != nil {
			return err
		}
	}

	for _, componentName := range sortedKeysOf(entity.Components) {
		component := entity.Components[componentName]
		componentDescription, err := Clean(component.Description)
		if err != nil {
			return fmt.Errorf("failed to clean description of component %q: %w", componentName, err)
		}
		child := &TreeGroup{
			VarName:     childVarName(target.VarName, componentName),
			ParentVar:   target.VarName,
			Name:        strcase.ToKebab(componentName),
			Description: componentDescription,
			GroupID:     "components",
		}
		*tree = append(*tree, child)

		if err := addEntityCommands(tree, child, component, commandsByOperationID, used, excluded); err != nil {
			return fmt.Errorf("component %q: %w", componentName, err)
		}
	}

	return nil
}

func addSlotCommand(target *TreeGroup, name, groupID string, config OperationConfig, commandsByOperationID map[string]api.Command, used, excluded map[string]struct{}) error {
	// Exclusion wins over hierarchy references: excluded operations are not generated.
	if _, ok := excluded[config.OperationID]; ok {
		return nil
	}

	command, ok := commandsByOperationID[config.OperationID]
	if !ok {
		return fmt.Errorf("operationId %q does not exist in the spec", config.OperationID)
	}

	command.Name = name
	command.GroupID = groupID
	target.Commands = append(target.Commands, command)
	used[config.OperationID] = struct{}{}

	return nil
}

// entityMatchesGroup reports whether the entity is the group's singular form
// (e.g. Cluster in Clusters, DatabaseUser in Database Users). Such entities
// are elided: their commands live directly on the group.
func entityMatchesGroup(entityName, tag string) bool {
	singular := strings.TrimSuffix(tag, "s")
	return strings.EqualFold(strings.ReplaceAll(singular, " ", ""), strings.ReplaceAll(entityName, " ", ""))
}

// childVarName derives the Go variable name of a nested group from its parent.
func childVarName(parentVar, childName string) string {
	return strings.TrimSuffix(parentVar, "Cmd") + strcase.ToCamel(childName) + "Cmd"
}

func sortedKeysOf[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
