---
status: accepted; amended by 0038
date: 2026-12-24
decision-makers: Nathan Zender
---

# Start the gate from `workflow_run`, not `pull_request_target`, and match GitHub's new OIDC subjects

Amends ADR 0017 (Decision Outcome, trigger choice A8 and D1; Triggers; Trust policy, `subject_pattern` and `event_name`).

## Context and Problem Statement

Spike S4 confirmed the trust boundary in ADR 0017: attacks from pull requests were refused, and fork PRs and their reviews get a check ([report](../spikes/s4-actions-gate.md)). It also found that GitHub changed two things the design depends on:

- Since 2026-12-02, public repositories block `pull_request_target` unless an Actions policy allows it. The gate then fails at startup and posts no check.
- Repositories created, renamed or transferred after 2026-07-15 get an OIDC subject with immutable IDs, `repo:<org>@<org-id>/<repo>@<repo-id>:...`. The subject pattern in ADR 0017 never matches it.

How does the gate start, and what does the trust policy match?

## Decision Drivers

- Only a run of the default branch's workflow gets a token (ADR 0017).
- Fork PRs work.
- Few setup steps for an adopter, and a missing step must fail closed.
- No dependence on an event GitHub considers dangerous enough to block.

## Considered Options

1. Keep `pull_request_target`, and require an Actions policy that allows it for the gate's caller
2. Start from an unprivileged `pull_request` workflow, and run the gate on `workflow_run` (ADR 0017, option A10)

## Decision Outcome

Chosen option: "Start from an unprivileged `pull_request` workflow, and run the gate on `workflow_run`", because it avoids `pull_request_target` altogether, needs no Actions policy, and uses one path for pushes and reviews.

### Triggers

This replaces the first two rows of ADR 0017's table. The other rows stand.

| Need | Trigger | Ref the privileged run uses |
|---|---|---|
| PR opened, pushed, retargeted, labeled, or marked ready; review submitted or dismissed | A signal workflow on `pull_request` and `pull_request_review`, with no permissions, then `workflow_run` | Default branch |

Amended by ADR 0038: a stacked pull request counts as a PR into its stack's base. The original text is kept below for history.

Rules for the two workflows:

- **The signal is untrusted.** The PR runs its own copy, so it can change or remove it. Its only effect is to finish. The gate never reads its outputs, logs, artifacts or conclusion.
- **The gate finds the PR itself.** It takes only the head SHA from the event, lists the open PRs, and matches the SHA. `workflow_run.pull_requests` and `GET /commits/{sha}/pulls` are both empty for fork PRs.
- **The gate posts its check only for PRs into the default branch.** The check sits on the commit, not the PR. Otherwise a PR could earn it against another base branch whose copy of the signal ignores retargeting, then retarget to the default branch and keep it.
- **Changing the signal workflow is a change to the gate**, so it fires G2 (ADR 0006) like the caller and the trust policy.

### Trust policy

- `event_name` drops `pull_request_target`: `(workflow_run|issue_comment|push|schedule)`.
- `subject_pattern` matches the one format the repository's tokens use, `repo:<org>@<org-id>/<repo>@<repo-id>:.*` with immutable IDs, or `repo:<org>/<repo>:.*` for the previous format.

The other claims in ADR 0017 are unchanged, and `ref` and `event_name` stay required.

### Consequences

- Good, because adopters need no Actions policy, and a later GitHub restriction on `pull_request_target` doesn't affect the gate.
- Good, because pushes and reviews share one path.
- Good, because the immutable IDs stop a deleted and re-created organization or repository name from matching an old trust policy.
- Good, because a PR that removes the signal gets no check on its new commits, so a required check blocks the merge.
- Good, because GitHub can hold a new contributor's `pull_request` run until someone approves it, so a human can look at the code before CI runs it. The gate's check waits for that approval too.
- Good, because a PR with a merge conflict is evaluated only once the conflict is resolved. It can't merge before that, so an earlier verdict would be wasted.
- Bad, because every evaluation takes two runs, with two runner start-ups.
- Bad, because a PR that changes its signal can stop the gate from re-running when a review is dismissed or a label changes. The change itself fires G2. A forge rule that requires approvals still sees the dismissal.
- Bad, because a PR into a non-default branch gets no check. How to protect release branches is left for after 1.0 ([#196](https://github.com/zendern/priskinator/issues/196)).

### Confirmation

Spike S4 ran this version on a fork PR, on a same-repo PR that rewrites both workflows, and on a PR retargeted from another branch. All passed ([report](../spikes/s4-actions-gate.md)).

## Pros and Cons of the Options

### Keep `pull_request_target` with an Actions policy

- Good, because the default branch's copy of the trigger always runs, so a PR can't suppress it.
- Good, because it takes one run per PR.
- Bad, because every public repository needs an administrator setting that a pull request can't add.
- Bad, because GitHub has restricted the event once and may do so again.

### `pull_request` followed by `workflow_run`

- Good, because it needs no Actions policy.
- Good, because S4's review relay already proved the privileged half.
- Bad, because the PR controls the signal, which the rules above have to contain.

## More Information

- [pull_request_target blocked by default](https://github.blog/changelog/2026-11-02-pull_request_target-blocked-by-default-december-2/)
- [Immutable subject claims](https://github.blog/changelog/2026-04-23-immutable-subject-claims-for-github-actions-oidc-tokens)
- ADR 0018: how part of an accepted ADR is amended.
