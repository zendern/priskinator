---
status: proposed
date: 2026-12-24
decision-makers: Nathan Zender
---

# Allow the gate's trigger with an Actions policy, and match GitHub's new OIDC subjects

Amends ADR 0017 (Triggers; Trust policy, `subject_pattern`).

## Context and Problem Statement

Spike S4 confirmed ADR 0017: attacks from pull requests were refused, and fork PRs and their reviews get a check ([report](../spikes/s4-actions-gate.md)). It also found that GitHub changed two things the design depends on:

- Since 2026-12-02, public repositories block `pull_request_target` unless an Actions policy allows it. The gate then fails at startup and posts no check.
- Repositories created, renamed or transferred after 2026-07-15 get an OIDC subject with immutable IDs, `repo:<org>@<org-id>/<repo>@<repo-id>:...`. The subject pattern in ADR 0017 never matches it.

How does the gate start in public repositories, and what does the trust policy match?

## Decision Drivers

- The trust boundary S4 tested should not change: only a run on the default branch gets a token.
- Fork PRs work, including from new contributors.
- Few setup steps for an adopter, and a missing step must fail closed.

## Considered Options

1. Keep `pull_request_target`, and require an Actions policy that allows it for the gate's caller
2. Start from an unprivileged `pull_request` workflow, and run the gate on `workflow_run` (ADR 0017, option A10)

## Decision Outcome

Chosen option: "Keep `pull_request_target`, and require an Actions policy", because S4 proved this path end to end, it takes one run per PR, and it does not wait for a maintainer to approve a new contributor's workflow run.

### Triggers

ADR 0017's table stands, with these additions:

- A public repository, or its organization, has an active Actions policy that allows `pull_request_target`. It targets only the gate's caller workflow file. It lists every event that file uses, because the policy is an allowlist.
- The privileged relay run finds a fork PR by listing the open PRs and matching the head SHA. `workflow_run.pull_requests` and `GET /commits/{sha}/pulls` are both empty for fork PRs.

### Trust policy

`subject_pattern` matches the format the repository's tokens use:

- Immutable IDs: `repo:<org>@<org-id>/<repo>@<repo-id>:.*`
- Previous format: `repo:<org>/<repo>:.*`

The pattern names one format, never both. The other claims in ADR 0017 are unchanged, and `ref` and `event_name` stay required.

### Consequences

- Good, because the tested trust boundary stays as it is.
- Good, because the immutable IDs stop a deleted and re-created organization or repository name from matching an old trust policy.
- Good, because a missing Actions policy or a wrong subject pattern leaves the check absent, so a required check blocks the merge.
- Bad, because every public repository needs a repository or organization setting that a pull request can't add. The installer has to set it through the API, or tell an administrator to.
- Bad, because GitHub has restricted `pull_request_target` once and may do so again. Option 2 is the fallback.

### Confirmation

Spike S4 ran the gate with an Actions policy targeting the caller files and with an immutable subject pattern, on same-repo and fork PRs.

## Pros and Cons of the Options

### Keep `pull_request_target` with an Actions policy

- Good, because one path covers same-repo and fork PRs.
- Bad, because it needs an administrator setting outside the repository's files.

### `pull_request` followed by `workflow_run`

- Good, because it needs no Actions policy.
- Good, because S4's review relay already proves the privileged half.
- Bad, because every evaluation takes two runs.
- Bad, because a new contributor's `pull_request` run can wait for approval, and the gate waits with it.
- Bad, because the PR controls the first workflow and can remove it. The check then never posts, which fails closed but looks like an outage.

## More Information

- [pull_request_target blocked by default](https://github.blog/changelog/2026-11-02-pull_request_target-blocked-by-default-december-2/)
- [Immutable subject claims](https://github.blog/changelog/2026-04-23-immutable-subject-claims-for-github-actions-oidc-tokens)
- [Actions policies](https://docs.github.com/en/actions/how-tos/administer/control-workflow-execution)
- ADR 0018: how part of an accepted ADR is amended.
