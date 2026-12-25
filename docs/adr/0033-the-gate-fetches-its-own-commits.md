---
status: accepted
date: 2026-12-24
decision-makers: Nathan Zender
---

# The gate downloads the commits itself, and its job can read pull requests

Amends ADR 0017 (Rules for the gate job, first bullet) and ADR 0022 (Layers, gate and adapter rows).

## Context and Problem Statement

ADR 0017 wants the reusable workflow to be one job with one step, our action, and no third-party actions. The gate compares two commits: the pull request's head and the default branch's tip. A `workflow_run` job starts with neither on disk. Who downloads them?

The same job also lists the open pull requests to find the one with that head (ADR 0029). In a private repository GitHub refuses that list to a token with only `contents: read`.

## Decision Drivers

- One step, so the trust anchor is easy to read and an action allow list needs one entry.
- PR content is never checked out or run (ADR 0005).
- The commits evaluated are the ones the gate looked up, even when a branch moves meanwhile.
- Private repositories work.

## Considered Options

1. An `actions/checkout` step before the action
2. A shell entrypoint in the container that clones, then calls `priskinator gate`
3. `priskinator gate --fetch` downloads the two commits

## Decision Outcome

Chosen option: "`priskinator gate --fetch` downloads the two commits", because the gate already knows both commit IDs, so it can ask for exactly those, and the code is tested like the rest.

- `internal/fetch` runs `git init --bare` and one `git fetch` of both full commit IDs into a temporary directory, which is removed after the evaluation. It is an adapter, imported only by `internal/gate`.
- It may run a subprocess, as `changeset` and `content` do: `git`, with a scrubbed environment, fixed flags, https only, no redirects, no hooks and no credential helper.
- The job token reaches git through the environment as a header for that one address. It is never on a command line or in the repository's configuration.
- The history is complete. A shallow clone can hide the right merge base (`changeset.MergeBase` refuses one).
- A failed download is a failed verdict, posted like any other.

The gate job's permissions become `id-token: write`, `contents: read` and `pull-requests: read`. The caller has to grant all three.

### Consequences

- Good, because the reusable workflow stays one step, with no other action to trust.
- Good, because there is no working tree, so nothing from the pull request is ever a file on disk under its own name, apart from the copies content rules make (ADR 0026).
- Bad, because every run downloads the full history, which is slow for a very large repository.
- Bad, because a third package may run a subprocess.
- Neutral, because `pull-requests: read` adds no way to write anything.

### Confirmation

- `internal/fetch`'s tests download from git's own https server, and check that no token is stored, printed or sent after a redirect.
- depguard's `subprocess` rule names the three packages, and `internal/arch` keeps `internal/fetch` out of the core.

## Pros and Cons of the Options

### An `actions/checkout` step

- Good, because it is widely used and handles credentials.
- Bad, because it adds a second action to the trust anchor.
- Bad, because the workflow would have to choose what to fetch before the gate has looked up the pull request.
- Bad, because it writes a working tree, and refs it fetches can move before the evaluation.

### A shell entrypoint

- Good, because the Go code stays as it is.
- Bad, because the step that handles the token and the untrusted commit would be a script outside the tests and the mutation gate.

## More Information

- ADR 0029: how the gate finds the pull request.
- [Permissions for listing pull requests](https://docs.github.com/en/rest/pulls/pulls#list-pull-requests)
