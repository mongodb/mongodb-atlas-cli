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
- adopts new versions of the platform families Atlas CLI supports, see [Platform versions](#platform-versions)
- retires a distro from a minor version the feed stopped listing it for, see [Platform versions](#platform-versions)
- never removes a minor version
- applies `server-matrix-exceptions.yaml` last, and never retires a pair that has an exception

It fails if the feed lists an unknown target, if a new version has no distro Atlas CLI publishes to, if an exception is invalid, or if retiring would leave a minor version with no distro of a family.

## When to edit what

- **Atlas CLI deliberately differs from Server for a version and distro:** add an entry to `server-matrix-exceptions.yaml` with a Jira ticket. Use `add` to publish where Server doesn't ship but the repo exists, and `remove` to skip a pair Server ships.
- **Dropping a version older than the newest one:** delete it from `server-matrix.json` and delete its exceptions. The tool never adds versions older than the newest one, so it stays removed. Dropping the newest version isn't supported: the next run adds it back while the feed lists it.
- **Dropping a distro from a version:** add a `remove` exception. Deleting it from `server-matrix.json` doesn't stick, because the next run adds it back while the feed still lists it.

After a hand edit, rerun the tool to check the result and keep the file format.

## Platform versions

The supported families are Amazon, Debian, RHEL, SUSE and Ubuntu. Adding or dropping a family is manual.

### Adopting

A feed target is a new platform version when its family is supported and it's newer than the family's newest distro, e.g. `debian14` after `debian13`. The tool copies the newest version's entries and files, replacing the version and, for Debian and Ubuntu, the codename:

- `distros` in `tools/cmd/genevergreen/generate/publish.go`
- `newOs` in `tools/cmd/genevergreen/generate/generate.go`, plus `oses` and `postPkgImg` where the newest version has them
- its org and enterprise repos in `repo_config.yaml`
- its package, meta and repo Dockerfiles in `build/package/docker/`
- the deb or rpm download labels in `tools/cmd/release/main.go`

Codenames come from Ubuntu's `meta-release-lts` and Debian's `stable` and `oldstable` Release files. The tool then checks repo.mongodb.org has a mongodb-org repo for that codename and the newest minor version listing the target. If either step fails, the platform isn't adopted this run: its pairs are left out, it's listed under "Not adopted" in the PR description and the tool output, and the next run tries again.

Review the copied Dockerfiles. A new version can need a different base image or setup, as SLES 16 did.

### Retiring

A distro is retired from a minor version once that version's 3 newest GA patches don't list it, so one patch skipping it (9.0.7 had no rhel9) doesn't. Minor versions with fewer than 3 GA patches never retire anything. Adding and adopting read the same 3 patches, so a target listed only in older patches is ignored. Retiring only edits `server-matrix.json`; the distro's entries and files stay.

If retiring would leave a minor version with no distro of a family, the tool fails, because dropping a family is manual. Add an `add` exception to keep the distro, or a `remove` exception to drop it.

## Automation

`.github/workflows/update-server-matrix.yaml` runs the tool on weekdays. When any file the tool writes changes, it opens a PR that changes only those files, titled with what changed (e.g. `add MongoDB 9.1`, `add rhel10 to 8.0` or `retire debian12 from 9.0`), with the feed's SHA-256 and the workflow run URL in the description. The PR merges once approved.

If the tool fails, for example on an unknown target, the workflow opens no PR and files a `[AtlasCLI] Update Server Matrix - Workflow Failed` Jira ticket with the error.

To try it without opening a PR or Jira ticket, run the workflow manually with `feed_url` set, e.g. the raw URL of `tools/cmd/servermatrix/testdata/full-99.json`. The title and description go to the job summary.

## Unknown targets

`unknown feed targets <version>/<target>, ...` means the feed lists a target that isn't skipped and is either from an unsupported family or older than its family's newest distro. The tool writes nothing until each one is handled. Either:

- support it: add the distro to genevergreen (`distros`, `oses`, `newOs`, `postPkgImg`), `repo_config.yaml`, the Dockerfiles in `build/package/docker/` and the release labels by hand, and for a new family add it to `families` in `tools/cmd/servermatrix/platform.go`, or
- ignore it: add it to `skippedTargets` in `tools/cmd/servermatrix/matrix.go`.
