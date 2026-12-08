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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const tables = `package x

var distros = map[string]Platform{
	"debian13": {
		extension: deb,
	},
}

var (
	oses = []string{
		"debian13",
	}
	newOs = map[string]string{
		"debian13": "debian13",
	}
)
`

func TestCopyEntry(t *testing.T) {
	c := newCopier(platform{"debian", 13}, platform{"debian", 14}, "", "")
	out, found, err := copyEntry(tables, "var distros = map[string]Platform{", "debian13", c)
	require.NoError(t, err)
	assert.True(t, found)
	assert.Contains(t, out, "\t},\n\t\"debian14\": {\n\t\textension: deb,\n\t},\n}")

	out, found, err = copyEntry(out, "oses = []string{", "debian13", c)
	require.NoError(t, err)
	assert.True(t, found)
	assert.Contains(t, out, "\t\t\"debian13\",\n\t\t\"debian14\",\n\t}")

	_, found, err = copyEntry(tables, "oses = []string{", "debian12", c)
	require.NoError(t, err)
	assert.False(t, found)

	_, err = copyRequiredEntry(tables, "newOs = map[string]string{", "debian12", c)
	require.EqualError(t, err, `newOs = map[string]string has no "debian12" entry`)

	_, _, err = copyEntry(tables, "postPkgImg = map[string]string{", "debian13", c)
	require.Error(t, err)
}

func TestImageOf(t *testing.T) {
	img, err := imageOf(tables, "debian13")
	require.NoError(t, err)
	assert.Equal(t, "debian13", img)

	_, err = imageOf(tables, "amazon2023")
	require.EqualError(t, err, "amazon2023 has no newOs entry")
}
