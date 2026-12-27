---
status: accepted
date: 2026-12-24
decision-makers: Nathan Zender
---

# Simulate reads merged PRs from the git history

## Context and Problem Statement

Calibration on past PRs (ADR 0013, ADR 0023) runs `priskinator simulate` over months of merged PRs, on this repository, on others we own, and on public ones with a richer history. Scoring a PR needs its number, when it merged, and the commits before and after it. Where does `simulate` get those, and which package owns the result?

## Decision Drivers

- It has to run on repositories we have no API access to, and over thousands of PRs without waiting on rate limits.
- The verdicts must come from the same engine as the gate (ADR 0022).
- The engine and the renderer stay off the network (ADR 0011).
- The report must say what it left out, or its percentages mislead.

## Considered Options

1. Read merged PRs from the clone's mainline history
2. List merged PRs through the GitHub API, then read their commits from the clone
3. Read everything, diffs included, from the GitHub API

## Decision Outcome

Chosen option: "Read merged PRs from the clone's mainline history", because a clone already holds everything scoring needs, and any public repository can be cloned. Option 2 is available as well, with `--github`, for repositories that merge by rebasing.

- A merged PR is a commit on the branch's first-parent history whose subject names it the way GitHub writes it: `(#123)` at the end, or `Merge pull request #123 from` on a merge commit.
- Its change is that commit against its first parent. That is what the merge did to the branch, so a PR that was behind when it merged is still scored on its own change alone.
- Each PR is scored with the policy its base commit had, or with one policy given for the whole run.
- Commits that name no PR are counted and reported as skipped.
- With `--github`, the list of merged PRs comes from the GitHub API and their commits still come from the clone. `internal/gate` fetches the list and hands it to the engine as data, so the engine stays off the network.
    - GitHub gives the last commit a merge put on the branch, but not how it merged. A merge commit, or one whose subject names the PR, is the whole change. For any other, the PR's own commits are read too, one more request each. A rebase keeps their author dates and messages, so the matching commits on the branch are the PR's, and its base is the commit before them.
    - A listed PR whose commits aren't on the branch, or that has 250 or more commits (the most GitHub lists), is counted and reported as left out.
- A PR is marked as risky (ADR 0023) when a later commit on the branch reverts it, or when a fix merged within 30 days changes a line of code it wrote (SZZ, traced with `git blame`). A fix is a commit whose subject says so. The second mark is a guess, so the two are reported separately.
- `internal/engine` runs the simulation. The result and its counts live in `internal/calibration`, a core package that only holds data, because `internal/report` renders them and may not import the engine (ADR 0022).

The GitHub API (`internal/forge/github`) still supplies what git doesn't have, such as labels for risky-PR labels (ADR 0023).

### Consequences

- Good, because it needs no token and no network, and runs on any clone.
- Good, because it scales with git, not with API limits.
- Bad, because PRs merged by rebasing are skipped: their commits don't name the PR. A repository that merges that way needs `--github`.
- Bad, because a commit subject is only text. Someone who can push to the branch could write a PR number on a direct push. That can skew a calibration report, but it decides nothing about a live PR.
- Bad, because the clone needs full contents. A shallow or partial clone cuts the period short or fails.

### Confirmation

- Tests in `internal/engine` cover squashed, merged, rebased, direct and root commits.
- On 100 PRs that cilium/ebpf merged by rebasing, `--github` found the same number of commits and the same diff as each PR's own branch. The commits were real; the API replies were rebuilt from the PR branches.
- The `internal/arch` test places `internal/calibration` in the core and keeps it off the network.

## Pros and Cons of the Options

### The clone's mainline history

- Good, because it is offline, fast and needs no access.
- Bad, because it relies on GitHub's commit subjects.

### The API for the list, the clone for the commits

- Good, because it finds rebase merges and knows authors and labels.
- Bad, because it needs access to every repository, and one more thing can fail half way through.

### The API for everything

- Good, because no clone is needed.
- Bad, because GitHub leaves out patches of large and binary files, so scores would differ from the gate's.
- Bad, because thousands of PRs exceed the hourly rate limit.

## More Information

- Issue #34. Labels follow in #35, and the report in #36.
