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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	atlasSearchPinned "go.mongodb.org/atlas-sdk/v20250312029/admin"
)

// API version 2026-12-09 returns effectiveSpecs per shard instead of per region,
// which would change the output of the search nodes commands.
func TestSearchNodes_DoesNotUseAPIVersion20261209(t *testing.T) {
	const searchDeploymentPath = "/api/atlas/v2/groups/p1/clusters/c1/search/deployment"

	tests := []struct {
		name        string
		method      string
		call        func(*Store) error
		wantAccept  string
		wantContent string
	}{
		{
			name:       "get",
			method:     http.MethodGet,
			call:       func(s *Store) error { _, err := s.SearchNodes("p1", "c1"); return err },
			wantAccept: "application/vnd.atlas.2025-03-12+json",
		},
		{
			name:   "create",
			method: http.MethodPost,
			call: func(s *Store) error {
				_, err := s.CreateSearchNodes("p1", "c1", &atlasSearchPinned.ApiSearchDeploymentRequest{})
				return err
			},
			wantAccept:  "application/vnd.atlas.2024-05-30+json",
			wantContent: "application/vnd.atlas.2024-05-30+json",
		},
		{
			name:   "update",
			method: http.MethodPatch,
			call: func(s *Store) error {
				_, err := s.UpdateSearchNodes("p1", "c1", &atlasSearchPinned.ApiSearchDeploymentRequest{})
				return err
			},
			wantAccept:  "application/vnd.atlas.2024-05-30+json",
			wantContent: "application/vnd.atlas.2024-05-30+json",
		},
		{
			name:       "delete",
			method:     http.MethodDelete,
			call:       func(s *Store) error { return s.DeleteSearchNodes("p1", "c1") },
			wantAccept: "application/vnd.atlas.2024-05-30+json",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotMethod, gotPath, gotAccept, gotContent string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotMethod = r.Method
				gotPath = r.URL.Path
				gotAccept = r.Header.Get("Accept")
				gotContent = r.Header.Get("Content-Type")
				_, _ = io.Copy(io.Discard, r.Body)
				if r.Method == http.MethodDelete {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				w.Header().Set("Content-Type", gotAccept)
				_, _ = io.WriteString(w, `{}`)
			}))
			defer server.Close()

			s, err := New(Service(config.CloudService), WithBaseURL(server.URL))
			require.NoError(t, err)

			require.NoError(t, tt.call(s))
			assert.Equal(t, tt.method, gotMethod)
			assert.Equal(t, searchDeploymentPath, gotPath)
			assert.Equal(t, tt.wantAccept, gotAccept)
			assert.Equal(t, tt.wantContent, gotContent)
		})
	}
}
