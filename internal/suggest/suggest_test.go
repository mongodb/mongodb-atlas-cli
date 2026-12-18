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

package suggest

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLevenshtein(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"abc", "", 3},
		{"", "abc", 3},
		{"kitten", "sitting", 3},
		{"OPCOUNTER_COMMAND", "OPCOUNTER_CMD", 4},
		{"SAME", "SAME", 0},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, Levenshtein(tt.a, tt.b), "%q -> %q", tt.a, tt.b)
	}
}

func TestClosest(t *testing.T) {
	candidates := []string{
		"CACHE_DIRTY_BYTES",
		"CACHE_USED_BYTES",
		"CONNECTIONS",
		"MEMORY_RESIDENT",
		"OPCOUNTER_CMD",
		"OPCOUNTER_REPL_CMD",
		"OPLOG_REPLICATION_LAG_TIME",
		"SWAP_USAGE_USED",
		"SYSTEM_MEMORY_AVAILABLE",
		"SYSTEM_MEMORY_FREE",
		"SYSTEM_MEMORY_USED",
	}
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{"typo", "OPCOUNTER_COMAND", []string{"OPCOUNTER_CMD"}},
		{"abbreviation", "MEM_RESIDENT", []string{"MEMORY_RESIDENT"}},
		{"extra word", "SYSTEM_MEMORY_PERCENT_USED", []string{"SYSTEM_MEMORY_USED"}},
		{"reordered words", "CACHE_BYTES_USED", []string{"CACHE_USED_BYTES", "CACHE_DIRTY_BYTES"}},
		{"same subject, most words shared", "CACHE_USAGE_USED", []string{"CACHE_USED_BYTES"}},
		{"input inside candidate", "REPLICATION_LAG", []string{"OPLOG_REPLICATION_LAG_TIME"}},
		{"candidate inside input", "MAX_CONNECTIONS", []string{"CONNECTIONS"}},
		{"case-insensitive", "opcounter_cmd", []string{"OPCOUNTER_CMD", "OPCOUNTER_REPL_CMD"}},
		{"capped at three", "SYSTEM_MEMORY_PERCENT", []string{"SYSTEM_MEMORY_FREE", "SYSTEM_MEMORY_USED", "SYSTEM_MEMORY_AVAILABLE"}},
		{"nothing close", "LOGICAL_SIZE", nil},
		{"exact match is not a suggestion", "CONNECTIONS", nil},
		{"short input doesn't match by containment", "MB", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, Closest(tt.input, candidates))
		})
	}
}
