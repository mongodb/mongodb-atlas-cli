// Copyright 2025 MongoDB Inc
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package api

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/briandowns/spinner"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/api"
	"github.com/mongodb/mongodb-atlas-cli/atlascli/internal/terminal"
	shared_api "github.com/mongodb/mongodb-atlas-cli/atlascli/tools/shared/api"
)

const (
	spinnerSpeed  = 100 * time.Millisecond
	watchInterval = time.Second
)

// Watcher provides the functionality to wait until a certain operation is in the expected state
//
// The main goal of this watcher is to:
// - Build the watch request from the preceding call (see buildWatcherRequest)
// - Execute one operation over and over and verify that the output matches the expectation
// - Handle sleeps and cancellations
// - Handle an optional spinner to Stdout if the terminal is not piped.
type Watcher struct {
	executor api.CommandExecutor
	request  *api.CommandRequest
	expect   *shared_api.WatcherExpectProperties
	spinner  *spinner.Spinner
}

// Construct a new CLI layer watcher
//
//   - executor: executor used to make the API calls
//   - requestParams: parameters used for the preceding call
//   - responseBody: the body from the preceding call
//   - props: the watcher configuration, this is generated using the api-generator tool
func NewWatcher(executor api.CommandExecutor, requestParams map[string][]string, responseBody []byte, props shared_api.WatcherProperties) (*Watcher, error) {
	// We're making the same request over and over again, so we only have to build it once
	request, err := buildWatcherRequest(requestParams, responseBody, props)
	if err != nil || request == nil {
		return nil, errors.Join(ErrWatcherFailedToBuildRequest, err)
	}

	// We only want to spin when Stderr is not piped
	// We're showing the spinner on Stderr because then the output of Stdout is still usable in scripts
	var s *spinner.Spinner
	if terminal.IsTerminal(os.Stderr) {
		s = spinner.New(spinner.CharSets[9], spinnerSpeed, spinner.WithWriter(os.Stderr))
	}

	return &Watcher{
		executor: executor,
		request:  request,
		expect:   props.Expect,
		spinner:  s,
	}, nil
}

func (w *Watcher) Wait(ctx context.Context, timeout time.Duration) error {
	// Take care of the spinner if we're in terminal mode
	w.startSpinner()
	defer w.stopSpinner()

	// If timeout is 0, use the original context without timeout
	// Otherwise, create a new context with timeout
	if timeout > 0 {
		watchCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		ctx = watchCtx
	}

	// Keep calling watchOnce until one of the following events happens
	// - watcher completes successfully
	// - watcher returns an error
	// - the context is cancelled (example user presses crtl+c)
	for {
		select {
		case <-ctx.Done():
			// Handle both timeout and cancellation
			if ctx.Err() == context.DeadlineExceeded {
				return fmt.Errorf("watching operation timed out after %s", timeout)
			}
			return ctx.Err()
		default:
			done, err := watchOnce(ctx, w.executor, w.expect, *w.request)
			if err != nil {
				return err
			}

			if done {
				return nil
			}

			time.Sleep(watchInterval)
		}
	}
}

func (w *Watcher) startSpinner() {
	if w.spinner != nil {
		w.spinner.Start()
	}
}

func (w *Watcher) stopSpinner() {
	if w.spinner != nil {
		w.spinner.Stop()
	}
}
