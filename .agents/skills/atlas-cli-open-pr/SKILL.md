---
name: atlas-cli-open-pr
description: Pre-PR validation and pull request creation workflow for the mongodb-atlas-cli repository. Use when the user asks to open a PR, create a pull request, submit changes for review, or push code to the repository.
---

# Atlas CLI - Open Pull Request

## Step 1: Format and commit

Run `make fmt`, then commit. The git pre-commit hook runs the Go tests, lint and doc generation on commit, and CI runs the full checks on the PR, so do not run `make lint`, `make unit-test` or `make setup` separately.

The hook's `make fix-lint` can modify files you did not change (for example `internal/api/httprequest.go`). Check `git status` after committing and discard changes you did not make.

## Step 2: Verify unit test coverage

For each changed `.go` file (excluding `_test.go` and `mock`), check for a corresponding `_test.go`. Warn about missing test files but let the user decide whether to proceed.

## Step 3: Push and create PR (optional)

**Ask the user before proceeding with this step.** Only push and create a PR if the user explicitly confirms.

```bash
git push -u origin HEAD
```

Then create the PR using the repo's [PR template](.github/pull_request_template.md):

```bash
gh pr create --title "CLOUDP-XXXXX: <description>" --body "$(cat <<'EOF'
## Proposed changes

_Jira ticket:_ CLOUDP-XXXXX

<Description>

## Checklist

- [x] I have added tests that prove my fix is effective or that my feature works
- [x] I have added any necessary documentation (if appropriate)
- [x] I have run `make fmt` and formatted my code

## Further comments

<context>
EOF
)"
```

Fill in the actual ticket ID and adjust the checklist to reflect what was done. Provide a suncict and clear description of the code changes in the `<Description>` placeholder.
