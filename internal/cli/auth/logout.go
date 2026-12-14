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
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/mongodb/atlas-cli-core/config"
	"github.com/mongodb/atlas-cli-core/transport"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/cli"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/cli/require"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/flag"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/log"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/store"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/usage"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/version"
	"github.com/spf13/cobra"
	"go.mongodb.org/atlas-sdk/v20250312029/auth/clientcredentials"
	authcode "go.mongodb.org/atlas-sdk/v20250312029/auth/code"
	atlas "go.mongodb.org/atlas/mongodbatlas"
)

//go:generate go tool go.uber.org/mock/mockgen -typed -destination=logout_mock_test.go -package=auth -source=logout.go

type ConfigDeleter interface {
	Delete() error
	List() []string
	Name() string
	SetAccessToken(string)
	SetRefreshToken(string)
	SetProjectID(string)
	SetOrgID(string)
	SetPublicAPIKey(string)
	SetPrivateAPIKey(string)
	SetClientID(string)
	SetClientSecret(string)
	SetTokenExpiry(string)
	SetAuthServerIssuer(string)
	SetAuthServerMetadata(*authcode.AuthServerMetadata)
	AuthType() config.AuthMechanism
	PublicAPIKey() string
	ClientID() string
	ClientSecret() string
	RefreshToken() string
	Save() error
}

type Revoker interface {
	RevokeToken(context.Context, string, string) (*atlas.Response, error)
}

type logoutOpts struct {
	*cli.DeleteOpts
	cli.DefaultSetterOpts
	OutWriter                 io.Writer
	config                    ConfigDeleter
	flow                      Revoker
	store                     CurrentUserDescriber
	keepConfig                bool
	revokeServiceAccountToken func() error
	revokeUserAccountToken    func() error
}

// initStore leaves the store unset on failure, since it only serves to name the user in the prompt.
func (opts *logoutOpts) initStore(ctx context.Context, profile *config.Profile) {
	if opts.store != nil {
		return
	}
	if s, err := store.New(store.ProfileAuthenticatedPreset(profile), store.WithContext(ctx)); err == nil {
		opts.store = s
	}
}

func (opts *logoutOpts) initFlow(ctx context.Context, profile *config.Profile) error {
	var err error
	client := http.DefaultClient
	client.Transport = transport.Default()
	opts.flow, err = transport.FlowWithConfig(profile, client, version.Version)
	opts.revokeServiceAccountToken = func() error {
		return revokeServiceAccountToken(ctx, opts.config.ClientID(), opts.config.ClientSecret())
	}
	opts.revokeUserAccountToken = func() error {
		return transport.RevokeUserAccountToken(ctx, profile, version.Version)
	}
	return err
}

func revokeServiceAccountToken(ctx context.Context, clientID, clientSecret string) error {
	cfg := clientcredentials.NewConfig(clientID, clientSecret)
	if config.OpsManagerURL() != "" {
		// TokenURL and RevokeURL points to "https://cloud.mongodb.com/api/oauth/<token/revoke>". Modify TokenURL and RevokeURL if OpsManagerURL does not point to cloud.mongodb.com
		baseURL := strings.TrimSuffix(config.OpsManagerURL(), "/")
		cfg.TokenURL = baseURL + clientcredentials.TokenAPIPath
		cfg.RevokeURL = baseURL + clientcredentials.RevokeAPIPath
	}
	token, err := cfg.Token(ctx)
	if err != nil {
		return err
	}
	return cfg.RevokeToken(ctx, token)
}

func (opts *logoutOpts) Run(ctx context.Context) error {
	if !opts.Confirm {
		return nil
	}

	switch opts.config.AuthType() {
	case config.UserAccount:
		if err := opts.revokeUserAccountToken(); err != nil {
			_, _ = log.Warningf("Warning: unable to revoke user account token: %v, proceeding with logout\n", err)
		}
	case config.UserAccountLegacy:
		_, err := opts.flow.RevokeToken(ctx, opts.config.RefreshToken(), "refresh_token")
		if err != nil {
			_, _ = log.Warningf("Warning: unable to revoke user account token: %v, proceeding with logout\n", err)
		}
	case config.ServiceAccount:
		if err := opts.revokeServiceAccountToken(); err != nil {
			_, _ = log.Warningf("Warning: unable to revoke service account token: %v, proceeding with logout\n", err)
		}
	case config.APIKeys, config.NoAuth, "":
	}

	// Clean up all the config
	opts.config.SetPublicAPIKey("")
	opts.config.SetPrivateAPIKey("")
	opts.config.SetAccessToken("")
	opts.config.SetRefreshToken("")
	opts.config.SetClientID("")
	opts.config.SetClientSecret("")
	opts.config.SetTokenExpiry("")
	opts.config.SetAuthServerIssuer("")
	opts.config.SetAuthServerMetadata(nil)
	opts.config.SetProjectID("")
	opts.config.SetOrgID("")

	if err := opts.config.Save(); err != nil {
		return err
	}

	if !opts.keepConfig {
		return opts.Delete(opts.config.Delete)
	}

	return nil
}

func (opts *logoutOpts) confirmationMessage() (string, error) {
	const logoutMessage = "Are you sure you want to log out of profile %s"

	switch opts.config.AuthType() {
	case config.APIKeys:
		return logoutMessage + " with public API key " + opts.config.PublicAPIKey() + "?", nil
	case config.ServiceAccount:
		return logoutMessage + " with service account " + opts.config.ClientID() + "?", nil
	case config.UserAccount, config.UserAccountLegacy:
		if opts.config.RefreshToken() == "" {
			return "", ErrUnauthenticated
		}
		// Naming the user is best effort; logout must still work when Atlas can't say who it is.
		if opts.store != nil && !opts.Confirm {
			if user, err := opts.store.CurrentUser(); err == nil {
				return logoutMessage + " with user account " + user.GetUsername() + "?", nil
			}
		}
		return logoutMessage + "?", nil
	case config.NoAuth, "":
	}
	return logoutMessage + "?", nil
}

func LogoutBuilder() *cobra.Command {
	return newLogoutBuilder(&logoutOpts{
		DeleteOpts: cli.NewDeleteOpts("Successfully logged out of '%s'\n", " "),
	})
}

func newLogoutBuilder(opts *logoutOpts) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "logout",
		Short: "Log out of the CLI.",
		Example: `  # To log out from the CLI:
  atlas auth logout
`,
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			opts.OutWriter = cmd.OutOrStdout()
			// If the profile is set in the context, use it instead of the default profile
			profile, ok := config.ProfileFromContext(cmd.Context())
			if !ok {
				profile = config.Default()
			}
			opts.config = profile

			// Only initialize OAuth flow if we have OAuth-based auth
			switch opts.config.AuthType() {
			case config.UserAccount, config.UserAccountLegacy:
				opts.initStore(cmd.Context(), profile)
				return opts.initFlow(cmd.Context(), profile)
			case config.ServiceAccount:
				return opts.initFlow(cmd.Context(), profile)
			case config.APIKeys, config.NoAuth:
			}

			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !slices.Contains(opts.config.List(), opts.config.Name()) {
				_, _ = log.Warningf("Warning: profile %q does not exist, nothing to log out\n", opts.config.Name())
				return nil
			}

			message, err := opts.confirmationMessage()
			if err != nil {
				return err
			}

			opts.Entry = opts.config.Name()
			if err := opts.PromptWithMessage(message); err != nil {
				return err
			}
			return opts.Run(cmd.Context())
		},
		Args: require.NoArgs,
	}

	cmd.Flags().BoolVar(&opts.Confirm, flag.Force, false, usage.Force)
	cmd.Flags().BoolVar(&opts.keepConfig, "keep", false, usage.Keep)

	_ = cmd.Flags().MarkHidden("keep")
	return cmd
}
