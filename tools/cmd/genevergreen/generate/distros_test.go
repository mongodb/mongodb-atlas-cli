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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMarshalDistrosRoundTrips(t *testing.T) {
	out, err := MarshalDistros(allDistros)
	require.NoError(t, err)
	assert.True(t, bytes.Equal(distrosJSON, out), "distros.json is not in MarshalDistros format")
}

func TestParseDistrosRejects(t *testing.T) {
	const ok = `{"id":"debian13","ext":"deb","archs":["x86_64"],"image":"debian13","tested":true,"family":"Debian","version":"13"}`
	tests := map[string]string{
		"missing image":   `[{"id":"debian13","ext":"deb","archs":["x86_64"],"family":"Debian","version":"13"}]`,
		"invalid ext":     `[{"id":"debian13","ext":"tgz","archs":["x86_64"],"image":"debian13","family":"Debian","version":"13"}]`,
		"no archs":        `[{"id":"debian13","ext":"deb","archs":[],"image":"debian13","family":"Debian","version":"13"}]`,
		"unknown field":   `[{"id":"debian13","ext":"deb","archs":["x86_64"],"image":"debian13","family":"Debian","version":"13","codename":"trixie"}]`,
		"duplicate id":    `[` + ok + `,{"id":"debian13","ext":"deb","archs":["x86_64"],"image":"debian13b","family":"Debian","version":"13"}]`,
		"duplicate image": `[` + ok + `,{"id":"debian14","ext":"deb","archs":["x86_64"],"image":"debian13","family":"Debian","version":"14"}]`,
		"trailing data":   `[` + ok + `] []`,
	}
	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := ParseDistros([]byte(input))
			assert.Error(t, err)
		})
	}
}

func TestDownloadLabel(t *testing.T) {
	ds := []Distro{
		{Extension: deb, Family: "Debian", Version: "12"},
		{Extension: rpm, Family: "Red Hat + CentOS", Version: "8"},
		{Extension: deb, Family: "Ubuntu", Version: "26.04"},
		{Extension: deb, Family: "Debian", Version: "13"},
		{Extension: rpm, Family: "SUSE", Version: "16"},
	}
	assert.Equal(t, "Debian 12, 13 / Ubuntu 26.04", labelFor(ds, deb))
	assert.Equal(t, "Red Hat + CentOS 8 / SUSE 16", labelFor(ds, rpm))
	assert.NotEmpty(t, DownloadLabel(deb))
	assert.NotEmpty(t, DownloadLabel(rpm))
}
