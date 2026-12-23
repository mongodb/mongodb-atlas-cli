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

package internal

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/container"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const (
	stableTimeout       = 2 * time.Minute
	stableSuccesses     = 10
	pingTimeout         = 5 * time.Second
	healthyTimeout      = 5 * time.Minute
	healthyPollInterval = 2 * time.Second
)

var (
	errNotHealthy    = errors.New("container not healthy")
	errUnhealthy     = errors.New("container reported unhealthy")
	errNoHealthcheck = errors.New("container has no healthcheck")
	errNotStable     = errors.New("not stable yet")
	errStopWaiting   = errors.New("stop waiting")
)

// WaitFor polls check every interval until it succeeds or timeout elapses.
// An error wrapping errStopWaiting ends the wait immediately.
func WaitFor(ctx context.Context, timeout, interval time.Duration, check func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		lastErr := check(ctx)
		if lastErr == nil {
			return nil
		}
		if errors.Is(lastErr, errStopWaiting) {
			return lastErr
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("not ready after %s: %w", timeout, lastErr)
		case <-ticker.C:
		}
	}
}

// WaitForStable polls check every interval until it succeeds `successes` times in a row,
// or until timeout elapses. A failed check resets the streak.
func WaitForStable(ctx context.Context, timeout, interval time.Duration, successes int, check func(context.Context) error) error {
	streak := 0
	return WaitFor(ctx, timeout, interval, func(ctx context.Context) error {
		if err := check(ctx); err != nil {
			streak = 0
			return err
		}
		streak++
		if streak < successes {
			return fmt.Errorf("%w: %d of %d successes", errNotStable, streak, successes)
		}
		return nil
	})
}

// WaitForMongoStable blocks until the server at uri answers 10 consecutive pings.
// The container healthcheck only runs periodically, so it can still read healthy for
// a while after the init-phase mongod has shut down; this catches that restart.
func WaitForMongoStable(ctx context.Context, uri string) error {
	return WaitForStable(ctx, stableTimeout, time.Second, stableSuccesses, func(ctx context.Context) error {
		pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
		defer cancel()

		client, err := mongo.Connect(pingCtx, options.Client().ApplyURI(uri))
		if err != nil {
			return err
		}
		defer client.Disconnect(ctx) //nolint:errcheck // best effort

		return client.Ping(pingCtx, nil)
	})
}

// WaitForContainerHealthy blocks until the container's healthcheck reports healthy,
// using the same engine logic as `atlas deployments setup`.
// `docker run -d` returns while the atlas-local image is still initializing: mongod
// restarts several times during init, and a client that connects in that window can
// fail with InterruptedAtShutdown. Pinging mongod is not enough, because an init-phase
// mongod answers pings and then shuts down.
func WaitForContainerHealthy(ctx context.Context, engine container.Engine, name string) error {
	return pollContainerHealthy(ctx, healthyTimeout, healthyPollInterval, engine, name)
}

func pollContainerHealthy(ctx context.Context, timeout, interval time.Duration, engine container.Engine, name string) error {
	return WaitFor(ctx, timeout, interval, func(ctx context.Context) error {
		status, err := engine.ContainerHealthStatus(ctx, name)
		if err != nil {
			// Podman (including behind a `docker` shim) fails `inspect` with a nil pointer
			// on .State.Health until the first healthcheck has run, so keep polling.
			return fmt.Errorf("health status unavailable: %w", err)
		}

		switch status {
		case container.DockerHealthcheckStatusHealthy:
			return nil
		case container.DockerHealthcheckStatusUnhealthy:
			return fmt.Errorf("%w: %w", errStopWaiting, errUnhealthy)
		case container.DockerHealthcheckStatusNone:
			return fmt.Errorf("%w: %w", errStopWaiting, errNoHealthcheck)
		case container.DockerHealthcheckStatusStarting:
			return fmt.Errorf("%w: status %q", errNotHealthy, status)
		}
		return fmt.Errorf("%w: status %q", errNotHealthy, status)
	})
}
