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
	"testing"
	"time"

	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/container"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestWaitFor(t *testing.T) {
	errNotReady := errors.New("not ready")

	t.Run("returns on first success", func(t *testing.T) {
		calls := 0
		err := WaitFor(t.Context(), time.Second, time.Millisecond, func(context.Context) error {
			calls++
			return nil
		})
		require.NoError(t, err)
		assert.Equal(t, 1, calls)
	})

	t.Run("retries until check succeeds", func(t *testing.T) {
		calls := 0
		err := WaitFor(t.Context(), time.Second, time.Millisecond, func(context.Context) error {
			calls++
			if calls < 3 {
				return errNotReady
			}
			return nil
		})
		require.NoError(t, err)
		assert.Equal(t, 3, calls)
	})

	t.Run("times out and reports last error", func(t *testing.T) {
		err := WaitFor(t.Context(), 20*time.Millisecond, time.Millisecond, func(context.Context) error {
			return errNotReady
		})
		require.ErrorIs(t, err, errNotReady)
	})
}

func TestWaitForStable(t *testing.T) {
	errNotReady := errors.New("not ready")

	t.Run("returns after consecutive successes", func(t *testing.T) {
		calls := 0
		err := WaitForStable(t.Context(), time.Second, time.Millisecond, 3, func(context.Context) error {
			calls++
			return nil
		})
		require.NoError(t, err)
		assert.Equal(t, 3, calls)
	})

	t.Run("a failure resets the streak", func(t *testing.T) {
		results := []error{nil, nil, errNotReady, nil, nil, nil}
		calls := 0
		err := WaitForStable(t.Context(), time.Second, time.Millisecond, 3, func(context.Context) error {
			r := results[calls]
			calls++
			return r
		})
		require.NoError(t, err)
		assert.Equal(t, len(results), calls)
	})

	t.Run("times out", func(t *testing.T) {
		err := WaitForStable(t.Context(), 20*time.Millisecond, time.Millisecond, 2, func(context.Context) error {
			return errNotReady
		})
		require.Error(t, err)
	})
}

func TestWaitForContainerHealthy(t *testing.T) {
	const name = "test-nocli"

	t.Run("returns when healthy", func(t *testing.T) {
		engine := mocks.NewMockEngine(gomock.NewController(t))
		engine.EXPECT().ContainerHealthStatus(gomock.Any(), name).Return(container.DockerHealthcheckStatusHealthy, nil)

		require.NoError(t, WaitForContainerHealthy(t.Context(), engine, name))
	})

	t.Run("polls while starting", func(t *testing.T) {
		engine := mocks.NewMockEngine(gomock.NewController(t))
		gomock.InOrder(
			engine.EXPECT().ContainerHealthStatus(gomock.Any(), name).Return(container.DockerHealthcheckStatusStarting, nil),
			engine.EXPECT().ContainerHealthStatus(gomock.Any(), name).Return(container.DockerHealthcheckStatusHealthy, nil),
		)

		require.NoError(t, WaitForContainerHealthy(t.Context(), engine, name))
	})

	t.Run("fails fast when unhealthy", func(t *testing.T) {
		engine := mocks.NewMockEngine(gomock.NewController(t))
		engine.EXPECT().ContainerHealthStatus(gomock.Any(), name).Return(container.DockerHealthcheckStatusUnhealthy, nil).Times(1)

		require.ErrorIs(t, WaitForContainerHealthy(t.Context(), engine, name), errUnhealthy)
	})

	t.Run("fails fast without healthcheck", func(t *testing.T) {
		engine := mocks.NewMockEngine(gomock.NewController(t))
		engine.EXPECT().ContainerHealthStatus(gomock.Any(), name).Return(container.DockerHealthcheckStatusNone, nil).Times(1)

		require.ErrorIs(t, WaitForContainerHealthy(t.Context(), engine, name), errNoHealthcheck)
	})

	t.Run("retries on engine error", func(t *testing.T) {
		engine := mocks.NewMockEngine(gomock.NewController(t))
		gomock.InOrder(
			engine.EXPECT().ContainerHealthStatus(gomock.Any(), name).Return(container.DockerHealthcheckStatus(""), errors.New("nil pointer evaluating .State.Health.Status")),
			engine.EXPECT().ContainerHealthStatus(gomock.Any(), name).Return(container.DockerHealthcheckStatusHealthy, nil),
		)

		require.NoError(t, WaitForContainerHealthy(t.Context(), engine, name))
	})

	t.Run("reports persistent engine error on timeout", func(t *testing.T) {
		errEngine := errors.New("engine down")
		engine := mocks.NewMockEngine(gomock.NewController(t))
		engine.EXPECT().ContainerHealthStatus(gomock.Any(), name).Return(container.DockerHealthcheckStatus(""), errEngine).MinTimes(1)

		err := pollContainerHealthy(t.Context(), 50*time.Millisecond, 10*time.Millisecond, engine, name)
		require.ErrorIs(t, err, errEngine)
	})
}

func TestPodmanHealthcheckArgs(t *testing.T) {
	t.Run("defines a healthcheck on podman", func(t *testing.T) {
		engine := mocks.NewMockEngine(gomock.NewController(t))
		engine.EXPECT().Name().Return("podman")

		args := PodmanHealthcheckArgs(engine)
		require.Contains(t, args, `--health-cmd=["/usr/local/bin/runner","healthcheck"]`)
		require.Contains(t, args, "--health-interval")
	})

	t.Run("leaves docker to the image healthcheck", func(t *testing.T) {
		engine := mocks.NewMockEngine(gomock.NewController(t))
		engine.EXPECT().Name().Return("docker")

		require.Empty(t, PodmanHealthcheckArgs(engine))
	})
}
