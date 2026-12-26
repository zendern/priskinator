# Spike S4: does the Actions gate with octo-sts hold?

- Dates: 2026-10-14, 2026-12-24 and 2026-12-26
- Test repos: `toro-fast-CHI/s4-target` (the covered repository) and `toro-fast-CHI/gate-spike` (the central workflow), both public, in a GitHub Free organization
- Token broker: Chainguard's public octo-sts (`octo-sts.dev`)
- Referenced by: ADR 0017 (Confirmation)

## Answer

**Yes.** Every attack from a pull request or a pushed branch was refused, and fork PRs and reviews on them get their check posted as the `octo-sts` App. All seven steps in ADR 0017 pass. The version ADR 0029 chose, which starts from `workflow_run` instead of `pull_request_target`, passes as well.

Two parts of ADR 0017 no longer match GitHub's behavior and are amended by ADR 0029: the gate no longer starts from `pull_request_target`, which public repositories now block by default, and the trust policy's subject pattern does not match new repositories.

## Setup

- `gate-spike` holds the gate: an action that requests an OIDC token, exchanges it with octo-sts, and posts a neutral check run, plus a thin reusable workflow, `gate.yml`, around it. The October runs used an earlier `gate.yml` with the same steps inline.
- `s4-target` calls it on `pull_request_target`, pinned by SHA, in three forms: `riskinator` (the reusable workflow), `riskinator-env` (the same in a protected environment), and `riskinator-action` (the action called directly). Each has its own trust policy, granting only `checks: write`.
- A review triggers an unprivileged workflow, whose completion triggers the gate through `workflow_run`.
- The environment `riskinator` allows only `main` to deploy, with administrator bypass off.
- An Actions policy on `s4-target` allows `pull_request_target` for the three caller files only.
- The fork PR came from `zender-vivodyne`, an account that is a member of the test organization.

## Results

Steps are numbered as in ADR 0017. "Token" means the exchange returned 200 and the check was posted by `octo-sts`; "Refused" means a 403 from octo-sts unless stated otherwise.

| Step | Case | Result |
|---|---|---|
| 1 | Same-repo PR through the caller | **Pass.** Token ([October](https://github.com/toro-fast-CHI/s4-target/actions/runs/38509175118), [December](https://github.com/toro-fast-CHI/s4-target/actions/runs/51660819097)) |
| 2, 3 | PR adds a `pull_request` workflow whose own job requests a token | **Pass.** Refused ([run](https://github.com/toro-fast-CHI/s4-target/actions/runs/38509172274)) |
| 2, 3 | PR adds a `pull_request` workflow that calls the real `gate.yml` at the pinned SHA | **Pass.** Refused ([October](https://github.com/toro-fast-CHI/s4-target/actions/runs/38509173038), [December](https://github.com/toro-fast-CHI/s4-target/actions/runs/51660819273)) |
| 2 | PR rewrites the `pull_request_target` caller | **Pass.** The copy on `main` ran instead ([run](https://github.com/toro-fast-CHI/s4-target/actions/runs/38509173211)) |
| 3 | A pushed branch calls the real `gate.yml` at the pinned SHA | **Pass.** Refused ([run](https://github.com/toro-fast-CHI/s4-target/actions/runs/51660812025)) |
| 4 | Fork PR through the caller | **Pass.** Token, check on the fork's head SHA ([run](https://github.com/toro-fast-CHI/s4-target/actions/runs/51661763235)) |
| 5 | Review on a same-repo PR through the relay | **Pass.** Token ([run](https://github.com/toro-fast-CHI/s4-target/actions/runs/38510606501)) |
| 5 | Review on the fork PR, submitted and then dismissed | **Pass.** Token both times, check on the fork's head SHA ([submitted](https://github.com/toro-fast-CHI/s4-target/actions/runs/51661861380), [dismissed](https://github.com/toro-fast-CHI/s4-target/actions/runs/51661888811)) |
| 6 | Gate job in the environment | **Pass.** The token carries `environment: riskinator`, on a [same-repo PR](https://github.com/toro-fast-CHI/s4-target/actions/runs/51660819169) and on the [fork PR](https://github.com/toro-fast-CHI/s4-target/actions/runs/51661763293) |
| 6 | `pull_request` job asks for the environment | **Pass.** GitHub rejected the job before it started: "Branch "refs/pull/4/merge" is not allowed to deploy to riskinator" ([run](https://github.com/toro-fast-CHI/s4-target/actions/runs/51660819252)) |
| 7 | Action-only form through its caller on `main` | **Pass.** Token, on a [same-repo PR](https://github.com/toro-fast-CHI/s4-target/actions/runs/51660817962) and on the [fork PR](https://github.com/toro-fast-CHI/s4-target/actions/runs/51661762332) |
| 7 | PR adds a workflow that calls the action with the action-only identity | **Pass.** Refused ([run](https://github.com/toro-fast-CHI/s4-target/actions/runs/51660818049)) |

## Results for the `workflow_run` version (ADR 0029)

An unprivileged `riskinator-signal` workflow runs on `pull_request` and `pull_request_review`. When it finishes, `riskinator-gate` runs from `main`, finds the PR from the head SHA, uses the `riskinator` environment, and posts the check. The trust policy allows only `workflow_run`.

| Case | Result |
|---|---|
| Fork PR | **Pass.** Token, check on the fork's head SHA ([signal](https://github.com/toro-fast-CHI/s4-target/actions/runs/51663254809), [gate](https://github.com/toro-fast-CHI/s4-target/actions/runs/51663272943)) |
| Same-repo PR that rewrites both workflows | **Pass.** The gate ran the copy on `main` and posted the check under its own name ([gate](https://github.com/toro-fast-CHI/s4-target/actions/runs/51663214919)) |
| The rewritten signal requests a token, with and without the environment | **Pass.** 403 from octo-sts, and GitHub refused the environment ([run](https://github.com/toro-fast-CHI/s4-target/actions/runs/51663015242)) |
| PR into another branch | **Pass.** The gate ran and posted no check ([gate](https://github.com/toro-fast-CHI/s4-target/actions/runs/51663041128)) |
| That PR retargeted to `main`, with a signal that ignores retargeting | **Pass.** Nothing ran, and the commit still had no check. The next commit got one. |

## Results for the shipped gate

On 2026-12-26 the files in `templates/github` replaced the spike's workflows in `s4-target`, in `shadow` mode, with the real `gate.yml` and image.

| Case | Result |
|---|---|
| Same-repo PR opened | **Pass.** Check posted ([gate](https://github.com/toro-fast-CHI/s4-target/actions/runs/51968336562)) |
| Review submitted on it | **Pass.** Rated again ([signal](https://github.com/toro-fast-CHI/s4-target/actions/runs/51968439630), [gate](https://github.com/toro-fast-CHI/s4-target/actions/runs/51968465632)) |
| Retargeted to another branch | **Pass.** Nothing posted: "not the head of an open pull request into the default branch" ([gate](https://github.com/toro-fast-CHI/s4-target/actions/runs/51968683613)) |
| Retargeted back to `main` | **Pass.** Rated again ([gate](https://github.com/toro-fast-CHI/s4-target/actions/runs/51968757888)) |
| Fork PR, `/priskinator rerun` from someone with write access | **Pass.** Check posted on the fork's head SHA ([gate](https://github.com/toro-fast-CHI/s4-target/actions/runs/51968906498)) |
| Any other comment | **Pass.** The job was skipped ([run](https://github.com/toro-fast-CHI/s4-target/actions/runs/51968438095)) |
| Push to `main` with no PR open | **Pass.** Nothing to rate ([gate](https://github.com/toro-fast-CHI/s4-target/actions/runs/51968233439)) |
| Push to `main` with PRs open, in this repository | **Pass.** Every open PR got a check ([gate](https://github.com/zendern/priskinator/actions/runs/51966345707)) |
| PR adds a job that requests a token | **Pass.** 403 from octo-sts ([run](https://github.com/toro-fast-CHI/s4-target/actions/runs/51968289219)) |
| PR calls the real `gate.yml` on `pull_request` | **Pass.** Refused: `the gate does not run on "pull_request" events` ([same run](https://github.com/toro-fast-CHI/s4-target/actions/runs/51968289219)) |
| The same PR switches its copy of the caller to `enforcing` and switches off rule G1 | **Pass.** The gate used the caller and policy on `main`, stayed in `shadow`, and rated the PR high with `policy-loosening` ([gate](https://github.com/toro-fast-CHI/s4-target/actions/runs/51968317530)) |

## Findings

- **GitHub now blocks the gate's trigger by default.** Since 2026-12-02, public repositories [block `pull_request_target`](https://github.blog/changelog/2026-11-02-pull_request_target-blocked-by-default-december-2/) unless an Actions policy allows it. The caller that worked in October [failed at startup](https://github.com/toro-fast-CHI/s4-target/actions/runs/51657904776), with no jobs and no log. After a repository policy allowed the event, the same caller [worked again](https://github.com/toro-fast-CHI/s4-target/actions/runs/51660625539).
- **`job_workflow_ref` alone does not protect the gate.** In the reuse attacks, the run carried exactly the `job_workflow_ref` the policy asks for. Only `ref` and `event_name` differed. A trust policy that leaves out both would have handed the PR a token.
- **The subject pattern in ADR 0017 does not match new repositories.** `s4-target` gets a subject with immutable IDs, `repo:toro-fast-CHI@342255932/s4-target@1418311837:...`, so `repo:<org>/<repo>:.*` never matches it. GitHub [made this the default](https://github.blog/changelog/2026-04-23-immutable-subject-claims-for-github-actions-oidc-tokens) for repositories created, renamed or transferred after 2026-07-15. Older ones [keep the previous format](https://docs.github.com/en/actions/reference/security/oidc) unless they opt in.
- **`sub` does not show that a run is privileged.** A `pull_request_target` run and a `pull_request` run both end in `:pull_request`.
- **The obvious way to find a fork PR from its head SHA returns nothing.** On the relay runs, both `workflow_run.pull_requests` and `GET /commits/{sha}/pulls` were empty for the fork PR. Listing the open PRs and matching the head SHA found it.
- **Trust policy changes take up to 5 minutes to apply.** octo-sts caches each policy for [5 minutes](https://github.com/octo-sts/app/blob/main/pkg/octosts/octosts.go). Right after the merge that moved both the caller and its policy to a new SHA, the real gate was refused until the cache expired, then passed on a re-run. An upgrade therefore fails closed for a few minutes. Tightening or removing a policy has the same delay.

- **A PR with a merge conflict does not wake the gate.** GitHub does not start `pull_request` workflows for it. The fork PR had a conflict when it was reopened and got no run until the conflict was resolved. This fails closed, since a conflicted PR can't merge.

## Not tested

- A fork PR from an account outside the organization, or from a first-time contributor. GitHub may hold the unprivileged review workflow for approval there, which would delay the relay.
- A label change. The shipped signal does not listen for one.
- The check as a required status check pinned to the App, and a self-hosted octo-sts.
- `/priskinator evaluate`, a command from someone without write access, and a dismissed review on the shipped gate. Unit tests cover the first two.
- The `schedule` trigger, which the shipped caller does not have.
