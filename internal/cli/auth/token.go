// Copyright 2025 MongoDB Inc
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
	"net/http"

	"github.com/mongodb/atlas-cli-core/config"
	"github.com/mongodb/atlas-cli-core/transport"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/cli"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/cli/require"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/flag"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/usage"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/version"
	"github.com/spf13/cobra"
	authcode "go.mongodb.org/atlas-sdk/v20261209001/auth/code"
)

//go:generate go tool go.uber.org/mock/mockgen -typed -destination=token_mock_test.go -package=auth -source=token.go

const privateAPIResource = "https://api.mongodb.com/api/private"

// errTokenRequiresUserAccount is returned for profiles whose tokens the Authorization Server cannot exchange.
var errTokenRequiresUserAccount = errors.New("token exchange requires a user account profile, run `atlas auth login` with the UserAccount auth type")

type TokenConfig interface {
	AccessToken() string
	Name() string
}

type TokenExchanger interface {
	ExchangeToken(ctx context.Context, subjectToken, resource string) (*authcode.Token, error)
}

// authServerTokenExchanger exchanges at the token endpoint of the Authorization Server that issued the profile's tokens.
type authServerTokenExchanger struct {
	profile *config.Profile
	client  *http.Client
}

func (e authServerTokenExchanger) ExchangeToken(ctx context.Context, subjectToken, resource string) (*authcode.Token, error) {
	flow, err := transport.FlowForAuthServer(e.profile, e.client, version.Version)
	if err != nil {
		return nil, err
	}
	metadata, err := transport.ResolveAuthServerMetadata(ctx, flow, e.profile.AuthServerMetadata(), false)
	if err != nil {
		return nil, err
	}
	token, _, err := flow.ExchangeToken(ctx, metadata, authcode.TokenExchangeRequest{
		SubjectToken: subjectToken,
		Resource:     resource,
	})
	return token, err
}

func newAuthServerTokenExchanger(profile *config.Profile) TokenExchanger {
	return authServerTokenExchanger{profile: profile, client: &http.Client{Transport: transport.Default()}}
}

type tokenOpts struct {
	cli.OutputOpts
	config    TokenConfig
	refresher *cli.RefresherOpts
	exchanger TokenExchanger
	private   bool
	resource  string
}

func (opts *tokenOpts) requestedResource() string {
	if opts.private {
		return privateAPIResource
	}
	return opts.resource
}

func (opts *tokenOpts) Run(ctx context.Context) error {
	accessToken := opts.config.AccessToken()
	if accessToken == "" {
		return fmt.Errorf("no access token found for profile %s", opts.config.Name())
	}
	token, err := opts.exchanger.ExchangeToken(ctx, accessToken, opts.requestedResource())
	if err != nil {
		return err
	}
	// Use fmt.Fprintln directly to output the raw token regardless of output settings.
	_, err = fmt.Fprintln(opts.ConfigWriter(), token.AccessToken)
	return err
}

func TokenBuilder() *cobra.Command {
	return newTokenBuilder(&cli.RefresherOpts{}, newAuthServerTokenExchanger)
}

func newTokenBuilder(refresher *cli.RefresherOpts, newExchanger func(*config.Profile) TokenExchanger) *cobra.Command {
	opts := &tokenOpts{refresher: refresher}
	cmd := &cobra.Command{
		Use:    "token",
		Hidden: true,
		Short:  "Return an exchanged access token for the current profile.",
		Example: `  # Return a token for the current profile:
  atlas auth token

  # Return a token for the private API:
  atlas auth token --private

  # Return a token for the current profile and save it to a file:
  atlas auth token > token.txt

  # Return a token for a specific profile:
  atlas auth token --profile <profile_name>
  `,
		Args: require.NoArgs,
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			opts.OutWriter = cmd.OutOrStdout()
			// If the profile is set in the context, use it instead of the default profile
			profile, ok := config.ProfileFromContext(cmd.Context())
			if !ok {
				profile = config.Default()
			}
			if profile.AuthType() != config.UserAccount {
				return fmt.Errorf("%w: profile %s has auth type %q", errTokenRequiresUserAccount, profile.Name(), profile.AuthType())
			}
			opts.config = profile
			opts.exchanger = newExchanger(profile)
			return opts.refresher.RefreshAccessTokenForProfile(cmd.Context(), profile)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return opts.Run(cmd.Context())
		},
	}

	cmd.Flags().BoolVar(&opts.private, flag.Private, false, usage.TokenPrivate)
	cmd.Flags().StringVar(&opts.resource, flag.Resource, "", usage.TokenResource)
	_ = cmd.Flags().MarkHidden(flag.Resource)
	cmd.MarkFlagsMutuallyExclusive(flag.Private, flag.Resource)

	opts.AddOutputOptFlags(cmd)

	return cmd
}
