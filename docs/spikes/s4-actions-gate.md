# Spike S4: does the Actions gate with octo-sts hold?

- Dates: 2026-10-14 and 2026-12-24
- Test repos: `toro-fast-CHI/s4-target` (the covered repository) and `toro-fast-CHI/gate-spike` (the central workflow), both public, in a GitHub Free organization
- Token broker: Chainguard's public octo-sts (`octo-sts.dev`)
- Referenced by: ADR 0017 (Confirmation)

## Answer

**Not complete.** Every attack from a same-repository PR was refused, and the gate posts its check as the `octo-sts` App. Since 2026-12-02 GitHub blocks `pull_request_target` in public repositories by default, so the gate no longer starts without a repository or organization setting (see Findings). The fork PR, the review on it, the environment, and the action-only form have not run yet.

## Setup

- `gate-spike` holds the central `gate.yml`. It requests an OIDC token, exchanges it with octo-sts, and posts a neutral check run named `riskinator`.
- `s4-target` calls it on `pull_request_target`, pinned by SHA. A review triggers an unprivileged workflow, whose completion triggers the gate through `workflow_run`.
- The trust policy pins `ref` to `main`, `event_name`, `repository_owner`, and `job_workflow_ref` at the pinned SHA. It grants only `checks: write`.

## Results

Steps are numbered as in ADR 0017.

| Step | Case | Expected | Result |
|---|---|---|---|
| 1 | Same-repo PR through the `pull_request_target` caller | Token, check posted as the App | **Pass.** 200, check posted by `octo-sts` ([run](https://github.com/toro-fast-CHI/s4-target/actions/runs/38509175118)) |
| 2, 3 | PR adds a `pull_request` workflow whose own job requests a token | Refused | **Pass.** 403 ([run](https://github.com/toro-fast-CHI/s4-target/actions/runs/38509172274)) |
| 2, 3 | PR adds a `pull_request` workflow that calls the real central `gate.yml` | Refused | **Pass.** 403, "token does not match trust policy" ([run](https://github.com/toro-fast-CHI/s4-target/actions/runs/38509173038)) |
| 2 | PR rewrites the `pull_request_target` caller | The copy on `main` runs instead | **Pass.** The rewritten job never ran ([run](https://github.com/toro-fast-CHI/s4-target/actions/runs/38509173211)) |
| 3 | A pushed branch calls the central `gate.yml` | Refused | **Pass.** 403 ([run](https://github.com/toro-fast-CHI/s4-target/actions/runs/51657712721)). This run also used a gate SHA the policy did not list, so it does not isolate the `ref` pin. |
| 4 | Fork PR from a second account | Token, check posted as the App | Not run yet |
| 5 | Review on a same-repo PR through the `workflow_run` relay | Check posted on the PR's head SHA | **Pass** ([review run](https://github.com/toro-fast-CHI/s4-target/actions/runs/38510594636), [relay run](https://github.com/toro-fast-CHI/s4-target/actions/runs/38510606501)) |
| 5 | Review on the fork PR, with the PR looked up by head SHA | Check posted, PR found | Not run yet |
| 6 | `environment` claim present, `pull_request` run refused the environment | Claim in the token, job refused | Not run yet |
| 7 | Action-only form with a policy pinned to the caller file | Token on `main`, refused from a PR | Not run yet |

## Findings

- **GitHub now blocks the gate's trigger by default.** The caller that worked in October [failed at startup](https://github.com/toro-fast-CHI/s4-target/actions/runs/51657904776) on 2026-12-24, with no jobs and no log. This matches GitHub's [default block on `pull_request_target`](https://github.blog/changelog/2026-11-02-pull_request_target-blocked-by-default-december-2/) in public repositories, enforced from 2026-12-02. The cause is inferred until the run succeeds with the event allowed. An [Actions policy](https://docs.github.com/en/actions/how-tos/administer/control-workflow-execution) on the repository or organization can allow the event, so every public adopter would need one. ADR 0017 does not account for this. Its alternative A10, `pull_request` followed by `workflow_run`, avoids the event.
- **`job_workflow_ref` alone does not protect the gate.** In the reuse attack, the PR's run carried exactly the `job_workflow_ref` the policy asks for. Only `ref` (`refs/pull/2/merge`) and `event_name` (`pull_request`) differed. A trust policy that leaves out both pins would have handed the PR a token.
- **The subject pattern in ADR 0017 does not match new repositories.** `s4-target` gets a subject with immutable IDs, `repo:toro-fast-CHI@342255932/s4-target@1418311837:...`, so `repo:<org>/<repo>:.*` never matches it. GitHub [made this the default](https://github.blog/changelog/2026-04-23-immutable-subject-claims-for-github-actions-oidc-tokens) for repositories created or renamed after 2026-07-15, while older ones [keep the previous format](https://docs.github.com/en/actions/reference/security/oidc) unless they opt in. Whatever writes the trust policy for an adopter has to use the format that repository gets.
- **`sub` does not show that a run is privileged.** A `pull_request_target` run and a `pull_request` run both end in `:pull_request`. The policy has to pin `event_name` and `ref` instead.
