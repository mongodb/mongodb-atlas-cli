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

package store

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mongodb/atlas-cli-core/config"
	"github.com/stretchr/testify/require"
)

func TestCurrentUser(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/atlas/v2/me" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Accept"); got != "application/vnd.atlas.preview+json" {
			t.Errorf("Accept = %q", got)
		}
		w.Header().Set("Content-Type", "application/vnd.atlas.preview+json")
		_, _ = io.WriteString(w, `{"sub":"00u1","userId":"5f0000000000000000000001","username":"user@example.com","email":"user@example.com"}`)
	}))
	defer server.Close()

	s, err := New(Service(config.CloudService), WithBaseURL(server.URL))
	require.NoError(t, err)

	user, err := s.CurrentUser()
	require.NoError(t, err)
	require.Equal(t, "00u1", user.Sub)
	require.Equal(t, "5f0000000000000000000001", user.UserId)
	require.Equal(t, "user@example.com", user.Username)
	require.Equal(t, "user@example.com", user.GetEmail())
	require.False(t, user.HasDisplayName())
}
