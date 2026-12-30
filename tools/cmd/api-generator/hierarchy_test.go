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
	"testing"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/tools/shared/api"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestOperationConfigUnmarshal(t *testing.T) {
	var config OperationConfig
	require.NoError(t, yaml.Unmarshal([]byte("getGroupCluster"), &config))
	require.Equal(t, "getGroupCluster", config.OperationID)

	require.NoError(t, yaml.Unmarshal([]byte("operationId: createGroupCluster\ntemplates:\n  - ./a.ncl\n  - ./b.ncl"), &config))
	require.Equal(t, "createGroupCluster", config.OperationID)
	require.Equal(t, []string{"./a.ncl", "./b.ncl"}, config.Templates)
}

func testGroups() api.GroupedAndSortedCommands {
	return api.GroupedAndSortedCommands{
		{
			Name: "Clusters",
			Commands: []api.Command{
				{OperationID: "createGroupCluster"},
				{OperationID: "getGroupCluster"},
				{OperationID: "getGroupClusterProcessArgs"},
				{OperationID: "updateGroupClusterProcessArgs"},
				{OperationID: "listGroupClusters"},
				{OperationID: "getGroupMongosTopology"},
				{OperationID: "unrelatedOperation"},
			},
		},
		{
			Name: "Projects",
			Commands: []api.Command{
				{OperationID: "createGroup"},
			},
		},
	}
}

func testHierarchy() *Hierarchy {
	return &Hierarchy{
		Groups: map[string]HierarchyGroup{
			"Clusters": {
				Description: "Manage your Atlas clusters.",
				Entities: map[string]HierarchyEntity{
					"Cluster": {
						Crud: HierarchyCrud{
							Create: &OperationConfig{OperationID: "createGroupCluster"},
							Read:   &OperationConfig{OperationID: "getGroupCluster"},
							List:   &OperationConfig{OperationID: "listGroupClusters"},
						},
						Actions: map[string]OperationConfig{
							"unrelated": {OperationID: "unrelatedOperation"},
						},
						Components: map[string]HierarchyEntity{
							"AdvancedConfigurationOptions": {
								Actions: map[string]OperationConfig{
									"read":   {OperationID: "getGroupClusterProcessArgs"},
									"update": {OperationID: "updateGroupClusterProcessArgs"},
								},
							},
						},
					},
					"MongosTopology": {
						Crud: HierarchyCrud{
							Read: &OperationConfig{OperationID: "getGroupMongosTopology"},
						},
					},
				},
			},
			"Projects": {
				Entities: map[string]HierarchyEntity{
					"Project": {
						Crud: HierarchyCrud{
							Create: &OperationConfig{OperationID: "createGroup"},
						},
					},
				},
			},
		},
	}
}

func TestBuildCommandTreeCurated(t *testing.T) {
	tree, err := buildCommandTree(testGroups(), testHierarchy())
	require.NoError(t, err)

	// Clusters block: root + advanced-configuration-options + mongos-topology;
	// Projects block: root only.
	require.Len(t, tree, 4)

	root := tree[0]
	require.Equal(t, "clusters", root.Name)
	require.Equal(t, "apiCmd", root.ParentVar)
	require.Equal(t, "clustersCmd", root.VarName)

	// Elided entity: CRUD slots land directly on the group, actions follow.
	commandNames := make([]string, 0, len(root.Commands))
	for _, command := range root.Commands {
		commandNames = append(commandNames, command.Name)
	}
	require.Equal(t, []string{"create", "read", "list", "unrelated"}, commandNames)
	require.Equal(t, "crud", root.Commands[0].GroupID)
	require.Equal(t, "actions", root.Commands[3].GroupID)

	advanced := tree[1]
	require.Equal(t, "advanced-configuration-options", advanced.Name)
	require.Equal(t, "clustersCmd", advanced.ParentVar)
	require.Equal(t, "clustersAdvancedConfigurationOptionsCmd", advanced.VarName)
	require.Equal(t, "read", advanced.Commands[0].Name)
	require.Equal(t, "getGroupClusterProcessArgs", advanced.Commands[0].OperationID)
	require.Equal(t, "update", advanced.Commands[1].Name)

	mongos := tree[2]
	require.Equal(t, "mongos-topology", mongos.Name)
	require.Equal(t, "clustersCmd", mongos.ParentVar)
	require.Equal(t, "read", mongos.Commands[0].Name)

	projects := tree[3]
	require.Equal(t, "projects", projects.Name)
	require.Equal(t, "create", projects.Commands[0].Name)
}

func TestBuildCommandTreeGroupNotInHierarchy(t *testing.T) {
	hierarchy := testHierarchy()
	delete(hierarchy.Groups, "Projects")

	_, err := buildCommandTree(testGroups(), hierarchy)
	require.ErrorContains(t, err, `group "Projects" is not in the hierarchy`)
}

func TestBuildCommandTreeExcludedOperation(t *testing.T) {
	hierarchy := testHierarchy()
	hierarchy.ExcludedOperationIds = []string{"unrelatedOperation"}

	tree, err := buildCommandTree(testGroups(), hierarchy)
	require.NoError(t, err)

	root := tree[0]
	require.Len(t, root.Commands, 3, "excluded operation is not generated")
	for _, command := range root.Commands {
		require.NotEqual(t, "unrelatedOperation", command.OperationID)
	}
}

func TestBuildCommandTreeExcludedUnknownOperation(t *testing.T) {
	hierarchy := testHierarchy()
	hierarchy.ExcludedOperationIds = []string{"doesNotExist"}

	_, err := buildCommandTree(testGroups(), hierarchy)
	require.ErrorContains(t, err, `excludedOperationIds: operationId "doesNotExist" does not exist in the spec`)
}

func TestBuildCommandTreeFullyExcludedGroup(t *testing.T) {
	hierarchy := testHierarchy()
	delete(hierarchy.Groups, "Projects")
	hierarchy.ExcludedOperationIds = []string{"createGroup"}

	tree, err := buildCommandTree(testGroups(), hierarchy)
	require.NoError(t, err)
	require.Len(t, tree, 3, "fully excluded group is skipped")
}

func TestBuildCommandTreeWithoutHierarchy(t *testing.T) {
	tree, err := buildCommandTree(testGroups(), nil)
	require.NoError(t, err)
	require.Len(t, tree, 2)
	require.Equal(t, "clusters", tree[0].Name)
	require.Equal(t, "projects", tree[1].Name)
	require.Empty(t, tree[0].Commands[0].Name)
}

func TestBuildCommandTreeUnknownOperation(t *testing.T) {
	hierarchy := testHierarchy()
	entity := hierarchy.Groups["Clusters"].Entities["Cluster"]
	entity.Crud.Create = &OperationConfig{OperationID: "doesNotExist"}
	group := hierarchy.Groups["Clusters"]
	group.Entities["Cluster"] = entity
	hierarchy.Groups["Clusters"] = group

	_, err := buildCommandTree(testGroups(), hierarchy)
	require.ErrorContains(t, err, `operationId "doesNotExist" does not exist in the spec`)
}

func TestBuildCommandTreeUnknownTag(t *testing.T) {
	hierarchy := testHierarchy()
	hierarchy.Groups["Does Not Exist"] = HierarchyGroup{}

	_, err := buildCommandTree(testGroups(), hierarchy)
	require.ErrorContains(t, err, `hierarchy group "Does Not Exist" does not match any spec tag`)
}

func TestBuildCommandTreeUnreferencedOperation(t *testing.T) {
	hierarchy := testHierarchy()
	entity := hierarchy.Groups["Clusters"].Entities["Cluster"]
	entity.Actions = nil
	group := hierarchy.Groups["Clusters"]
	group.Entities["Cluster"] = entity
	hierarchy.Groups["Clusters"] = group

	_, err := buildCommandTree(testGroups(), hierarchy)
	require.ErrorContains(t, err, `hierarchy group "Clusters" does not reference operations: unrelatedOperation`)
}

func TestEntityMatchesGroup(t *testing.T) {
	require.True(t, entityMatchesGroup("Cluster", "Clusters"))
	require.True(t, entityMatchesGroup("DatabaseUser", "Database Users"))
	require.True(t, entityMatchesGroup("PerformanceAdvisor", "Performance Advisor"))
	require.False(t, entityMatchesGroup("SearchIndex", "Atlas Search"))
	require.False(t, entityMatchesGroup("Process", "Monitoring and Logs"))
}
