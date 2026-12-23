---
name: atlas-cli-review-sdk-upgrade
description: Review or fix an Atlas Go SDK (atlas-sdk-go) major version upgrade in mongodb-atlas-cli, including the apix-bot "Bump Atlas GO SDK" PRs. Use when an SDK bump PR fails to compile, when asked whether an SDK upgrade introduces breaking changes, or before approving or merging one.
---

# Atlas CLI - Review an Atlas Go SDK Upgrade

An SDK major bump can break the CLI in two ways. The first kind fails the build, so CI catches it. The second kind compiles, passes every check, and still changes what a command does, because a store method starts calling a newer Atlas Admin API version. This skill covers both. Treat the second as the real review.

The bar is the one in [Maintaining the Atlas CLI](https://docs.devprod.prod.corp.mongodb.com/apix-common/handbook/teams/devtools/maintainers/maintaining-atlas-cli): customers run the CLI from scripts, so a change is breaking if it can break a script or make one behave differently. Different output counts, including rows, fields and values in `-o json`.

The Update SDK workflow opens these PRs with auto-merge armed. Approving the PR merges it as soon as checks pass, so don't approve until Step 3 is done.

## Step 1: Get the PR building

Build the branch and run `make gen-mocks`. Compile errors usually come from one of two causes.

**Renamed SDK types.** A new API version often renames generated types. For example, `ApiSearchDeploymentResponse` became `ApiSearchDeployment20261209Response` in v20261209001. Don't rename anything yet. A rename tells you the operation moved to a new API version, so finish Step 2 for it first, because the answer may be to pin it instead.

**atlas-cli-core type mismatches.** Errors such as `cannot use *".../v20261209001/auth/code".Token as *".../v20250312029/auth/code".Token` mean `github.com/mongodb/atlas-cli-core` is still built against the old SDK. The login and logout commands pass `auth/code` types into core's `transport` and `config` packages, and Go treats the same type from two SDK majors as unrelated.

* The fix is to bump core first. Open a PR in `mongodb/atlas-cli-core` that only moves its SDK import paths to the new major. It touches about nine files, the same set as atlas-cli-core#118 and #123.
* After it merges, run `go get github.com/mongodb/atlas-cli-core@<merge commit>` and `go mod tidy` in the CLI.
* Don't work around it by pinning the CLI's `auth/code` imports to the old SDK. It compiles, but it only postpones the core bump.

## Step 2: Find store calls that change API version

This is the step `breakvalidator` can't do. The validator compares commands and flags, so it reports "No breaking changes detected" even when a command now sends a different `application/vnd.atlas.YYYY-MM-DD+json` header and gets a different response back.

Run the bundled script with the old and new SDK module versions:

```bash
.agents/skills/atlas-cli-review-sdk-upgrade/check-api-versions.sh v20250312029@v20250312029.0.0 v20261209001@v20261209001.0.0
```

It prints one line per operation that the store calls through `s.clientv2` and whose API version differs between the two SDKs, for example `AtlasSearchAPI.GetClusterSearchDeployment 2025-03-12 2026-12-09`. It exits 1 when it finds any. Calls through pinned clients such as `clientClusters` are left out on purpose.

For each line, find the store method that makes the call and the commands that use that method. Then check what the new version changes:

* Read the API changelog entry for that version (`mongodb/openapi`, `changelog/version-diff/<old>_<new>.json`) and the SDK's `tools/releaser/breaking_changes/<new major>.md`.
* Diff the request and response structs between the two SDKs in `$(go env GOMODCACHE)/go.mongodb.org/atlas-sdk/<version>/admin/model_*.go`. Look for removed fields, and for fields that keep their name but change meaning.
* Check the command's output. Go templates reference fields by name and fail at runtime, not compile time. Also check `-o json`, which prints the whole response.

Semantic changes are the ones that slip through. In 2026-12-09, `effectiveSpecs` went from one entry per region to one per region and shard. Every field kept its name, but `atlas clusters search nodes list` would have printed rows that look like duplicates on sharded clusters.

## Step 3: Decide what to do with each change

**The change doesn't affect output or behavior.** Accept it and make the type renames from Step 1.

**The change would break a command.** Keep that store method on the old API by giving it a client built from the previous SDK, the way `clientClusters` (v20240530005) and `clientSearch` (v20250312029) already work. This is a deliberate exception to the "update all imports and remove old dependencies" guidance in CONTRIBUTING.md.

* Add a `clientXxx` field and a `createXxxClient` function in `internal/store/store.go`, and call it from `setAtlasClient`.
* Point the store methods at it, and switch the command, mock and test imports to an `atlasXxxPinned` alias for the old `admin` package.
* Add the alias to the `importas` list in `.golangci.yml`. Keep the old SDK in `build/ci/library_owners.json`, because it's a direct dependency again.
* Add a store test that serves the call from `httptest` and asserts the `Accept` header (and `Content-Type` for writes) is the old version. `internal/store/search_nodes_test.go` is an example.
* Record the follow-up on the feature's Atlas CLI cross-epic in Jira (for search nodes, CLOUDP-427849).

A pin is temporary. Under the [API release train](https://docs.devprod.prod.corp.mongodb.com/apix-common/using-apix/api-platform/release-train), MongoDB's own tools, the Atlas CLI included, are expected to move off a deprecated version within 12 months of the new one's release, and the old version stops working at its sunset date, 24 months after. When the follow-up moves the command to the new version, follow "Deprecate a command instead of breaking it" in Maintaining the Atlas CLI. Add the new behavior where scripts have to opt in, and deprecate the old command rather than changing it in place.

Ask the user before accepting a change that alters command output. Don't make that call alone. If they accept it, the CLOUDP ticket needs the fix version `next-atlascli-release` and a Release Notes entry that names the command, says what changed, and tells scripts how to adapt.

## Step 4: Run the usual checks

* `make gen-mocks`, `make gen-api-commands` and `make gen-docs` should leave no diff.
* Run `make gen-purls` and commit the updated `build/package/purls.txt`.
* `make check-library-owners` and `make unit-test` should pass.
* Run `go vet -tags e2e ./test/...` so the e2e packages compile. They need Atlas credentials to actually run.
* Run `breakvalidator` against master:

```bash
go run ./tools/cmd/breakvalidator generate > /tmp/changed.json
git worktree add --detach /tmp/atlascli-master origin/master
(cd /tmp/atlascli-master && go run ./tools/cmd/breakvalidator generate > /tmp/main.json)
git worktree remove /tmp/atlascli-master
go run ./tools/cmd/breakvalidator validate -m /tmp/main.json -c /tmp/changed.json
```

Then open or update the PR with the `atlas-cli-open-pr` skill. In the description, list every operation from Step 2 and say whether it was accepted or pinned.
