# Server matrix

`server-matrix.json` lists the MongoDB minor versions Atlas CLI publishes packages for, and the distros for each. `tools/cmd/genevergreen` reads it to generate the publish, repo and post-package tasks.

## Updating it

Run from the repo root:

```sh
go run ./tools/cmd/servermatrix
```

Flags:

- `-feed`: Server release feed URL. Default `https://downloads.mongodb.org/full.json`.
- `-matrix`: matrix to update. Default `build/ci/server-matrix.json`.
- `-exceptions`: exceptions file. Default `build/ci/server-matrix-exceptions.yaml`.
- `-pr-text`: if set, writes the bot PR title and body as JSON to this file.

The tool reads GA releases from the feed and:

- adds a minor version newer than the newest one in the matrix
- adds distros the feed lists for a version already in the matrix
- only adds distros Atlas CLI already publishes to (`distros` in `tools/cmd/genevergreen/generate/publish.go`)
- never removes a version or distro
- applies `server-matrix-exceptions.yaml` last

It fails if the feed lists an unknown target, if a new version has no distro Atlas CLI publishes to, or if an exception is invalid.

## When to edit what

- **Atlas CLI deliberately differs from Server for a version and distro:** add an entry to `server-matrix-exceptions.yaml` with a Jira ticket. Use `add` to publish where Server doesn't ship but the repo exists, and `remove` to skip a pair Server ships.
- **Dropping a version older than the newest one:** delete it from `server-matrix.json` and delete its exceptions. The tool never adds versions older than the newest one, so it stays removed. Dropping the newest version isn't supported: the next run adds it back while the feed lists it.
- **Dropping a distro from a version:** add a `remove` exception. Deleting it from `server-matrix.json` doesn't stick, because the next run adds it back while the feed still lists it.

After a hand edit, rerun the tool to check the result and keep the file format.

## Automation

`.github/workflows/update-server-matrix.yaml` runs the tool on weekdays. When `server-matrix.json` changes, it opens a PR that changes only that file, titled with what changed (e.g. `add MongoDB 9.1` or `add rhel10 to 8.0`), with the feed's SHA-256 and the workflow run URL in the description. The PR merges once approved.

If the tool fails, for example on an unknown target, the workflow opens no PR and files a `[AtlasCLI] Update Server Matrix - Workflow Failed` Jira ticket with the error.

To try it without opening a PR or Jira ticket, run the workflow manually with `feed_url` set, e.g. the raw URL of `tools/cmd/servermatrix/testdata/full-99.json`. The title and description go to the job summary.

## Unknown targets

`unknown feed targets <version>/<target>, ...` means the feed lists a platform Atlas CLI doesn't publish to and doesn't skip. The tool writes nothing until each one is handled. Either:

- support it: add the distro to genevergreen (`distros`, `oses`, `newOs`, `postPkgImg`), `repo_config.yaml` and the Dockerfiles in `build/package/docker/`, or
- ignore it: add it to `skippedTargets` in `tools/cmd/servermatrix/matrix.go`.
