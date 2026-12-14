// Copyright 2022 MongoDB Inc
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

package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/mongodb/atlas-cli-core/config"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/cli/require"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/prerun"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/store"
	"github.com/spf13/cobra"
	atlasv2 "go.mongodb.org/atlas-sdk/v20250312029/admin"
)

//go:generate go tool go.uber.org/mock/mockgen -typed -destination=whoami_mock_test.go -package=auth -source=whoami.go

type CurrentUserDescriber interface {
	CurrentUser() (*atlasv2.CurrentUserResponse, error)
}

type whoOpts struct {
	OutWriter   io.Writer
	store       CurrentUserDescriber
	authSubject string
	authType    string
	tokenExpiry string
}

func (opts *whoOpts) initStore(ctx context.Context) func() error {
	return func() error {
		var err error
		opts.store, err = store.New(store.AuthenticatedPreset(config.Default()), store.WithContext(ctx))
		return err
	}
}

func (opts *whoOpts) Run() error {
	if opts.tokenExpiry != "" {
		_, _ = fmt.Fprintf(opts.OutWriter, "Logged in as %s %s (token expires %s)\n", opts.authSubject, opts.authType, opts.tokenExpiry)
		return nil
	}
	_, _ = fmt.Fprintf(opts.OutWriter, "Logged in as %s %s\n", opts.authSubject, opts.authType)

	return nil
}

var ErrUnauthenticated = errors.New("not logged in with an Atlas account, Service Account or API key")

func (opts *whoOpts) authTypeAndSubject() (string, string, string, error) {
	switch config.AuthType() {
	case config.APIKeys:
		return "key", config.PublicAPIKey(), "", nil
	case config.ServiceAccount:
		return "service account", config.ClientID(), "", nil
	case config.UserAccount, config.UserAccountLegacy:
		user, err := opts.store.CurrentUser()
		if err != nil {
			if apiErr, ok := atlasv2.AsError(err); ok && apiErr.GetError() == http.StatusUnauthorized {
				return "", "", "", ErrUnauthenticated
			}
			return "", "", "", err
		}
		// token_expiry is only written by the Authorization Code flow; a legacy profile may hold a stale one.
		var tokenExpiry string
		if config.AuthType() == config.UserAccount {
			tokenExpiry = config.TokenExpiry()
		}
		return "account", user.GetUsername(), tokenExpiry, nil
	case config.NoAuth:
		return "", "", "", ErrUnauthenticated
	}

	return "", "", "", ErrUnauthenticated
}

func WhoAmIBuilder() *cobra.Command {
	opts := &whoOpts{}

	cmd := &cobra.Command{
		Use:   "whoami",
		Short: "Verifies and displays information about your authentication state.",
		Example: `  # See the logged account:
  atlas auth whoami
`,
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			opts.OutWriter = cmd.OutOrStdout()
			return prerun.ExecuteE(opts.initStore(cmd.Context()))
		},
		RunE: func(_ *cobra.Command, _ []string) error {
			var err error
			if opts.authType, opts.authSubject, opts.tokenExpiry, err = opts.authTypeAndSubject(); err != nil {
				return err
			}

			return opts.Run()
		},
		Args: require.NoArgs,
	}

	return cmd
}
