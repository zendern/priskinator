# Architecture Decision Records

Decisions for priskinator, recorded per [ADR 0001](0001-record-architecture-decisions.md). New records start from [template.md](template.md).

## Index

| ADR | Title | Status |
|---|---|---|
| [0001](0001-record-architecture-decisions.md) | Record architecture decisions as MADR files | accepted; amended by 0018 |
| [0002](0002-scope-and-threat-model.md) | Scope and threat model | accepted |
| [0003](0003-verdict-model.md) | Verdict model: deterministic floor, AI may only escalate, fail closed | accepted; amended by 0026, 0040 |
| [0004](0004-what-a-low-risk-verdict-permits.md) | What a low-risk verdict permits: human approval now, standard-change bot approval per class as the goal | accepted; option B preconditions amended by 0021 (proposed) |
| [0005](0005-trust-boundary-and-enforcement.md) | Trust boundary and enforcement | accepted; amended by 0017 (decision 4) |
| [0006](0006-mandatory-human-review-triggers.md) | Mandatory human-review triggers: path plus content rules | accepted; amended by 0027, 0034, 0035, 0036, 0039 |
| [0007](0007-risk-and-complexity-scoring.md) | Risk and complexity scoring: transparent additive points | accepted; amended by 0023, 0027, 0028 |
| [0008](0008-ai-assessment-layer.md) | AI assessment layer: optional, provider-agnostic, escalate-only, fully configurable | accepted; amended by 0025 |
| [0009](0009-compliance-evidence-and-segregation-of-duties.md) | Compliance evidence, segregation of duties, waivers, break-glass | accepted; amended by 0030 |
| [0010](0010-policy-configuration-and-inheritance.md) | Policy configuration: layered, tighten-only, tested | accepted; amended by 0019, 0020, 0025, 0028, 0031 |
| [0011](0011-platform-and-distribution.md) | Platform and distribution: forge-agnostic core, GitHub first | accepted; amended by 0023, 0031 |
| [0012](0012-implementation-language.md) | Implementation language: Go, content rules through ast-grep | accepted; amended by 0026, 0039, 0040 |
| [0013](0013-rollout-and-calibration.md) | Rollout and calibration | accepted; amended by 0023 |
| [0014](0014-github-app-hosting-and-tenancy.md) | GitHub App hosting and tenancy: self-hosted per org, long-running container | superseded by 0017 |
| [0015](0015-responsible-user-for-automated-prs.md) | Responsible user for automated PRs: forge rules in v1, close the gap in v2 | accepted (v1), v2 deferred |
| [0016](0016-license.md) | License: Apache-2.0 | accepted |
| [0017](0017-actions-gate-with-oidc-token-broker.md) | Run the gate in GitHub Actions with a pinned reusable workflow and an OIDC token broker | accepted; amended by 0029, 0033 |
| [0018](0018-amend-accepted-adrs.md) | Amend part of an accepted ADR with an `amended by NNNN` status | accepted |
| [0019](0019-reject-policy-weakenings-per-field.md) | Reject policy weakenings per field, not per rule | accepted |
| [0020](0020-repos-may-loosen-the-defaults.md) | Repos may loosen the built-in defaults; the org baseline stays a floor | accepted; amended by 0025 |
| [0021](0021-first-standard-change-classes.md) | First standard-change classes (docs-only, dependency-patch, tests-only), and policy-owner sign-off on shadow data to enable them | proposed |
| [0022](0022-package-layers.md) | Package layers: a thin CLI over a shared engine and report | accepted; amended by 0030, 0031, 0033 |
| [0023](0023-name-calibration-on-past-prs.md) | Call rollout phase 0 "calibration on past PRs", not "backtest" | accepted |
| [0024](0024-version-the-verdict-json.md) | Version the verdict JSON and tie it to its inputs | accepted |
| [0025](0025-org-allowlist-for-ai-providers.md) | Only the org baseline approves where AI assessment sends source code and which models run | accepted |
| [0026](0026-run-content-rules-outside-the-verdict.md) | Run content rules with a pinned ast-grep, outside the verdict | accepted; amended by 0039, 0040 |
| [0027](0027-rate-comment-only-changes-lower.md) | Rate changes that only edit inert comments lower | accepted |
| [0028](0028-floors-may-skip-tests.md) | Floors may skip test files, identified by fixed conventions | accepted |
| [0029](0029-start-the-gate-from-workflow-run.md) | Start the gate from `workflow_run`, not `pull_request_target`, and match GitHub's new OIDC subjects | accepted; amended by 0038 |
| [0030](0030-evidence-records-embed-the-verdict.md) | Evidence records embed the verdict JSON and are named by time and content hash | accepted |
| [0031](0031-policy-test-command.md) | `priskinator test-policy` runs a repo's fixtures against its own policy | accepted |
| [0033](0033-the-gate-fetches-its-own-commits.md) | The gate downloads the commits itself, and its job can read pull requests | accepted |
| [0034](0034-detect-g9-gaming-signals.md) | Detect G9 gaming signals with ast-grep rules and two change-shape checks | accepted |
| [0035](0035-detect-g7-security-content.md) | Detect G7 security-sensitive logic with ast-grep rules | accepted |
| [0036](0036-detect-g8-supply-chain-changes.md) | Detect G8 supply-chain changes by comparing parsed manifests | accepted |
| [0037](0037-guard-repo-scoring-exclusions.md) | Guard what a repository leaves out of scoring | accepted |
| [0038](0038-gate-every-pull-request-in-a-stack.md) | Gate every pull request in a stack, and rate each on its own changes | accepted |
| [0039](0039-find-secrets-with-gitleaks.md) | Find secrets with a pinned gitleaks, configured only by the base branch | accepted |
| [0040](0040-pin-ast-grep-only-in-mise.md) | Pin ast-grep only in `mise.toml` | accepted |
| [0042](0042-release-from-a-tag.md) | Release from a pushed tag, and publish only files whose provenance verifies | proposed |
| [0044](0044-count-approvals-in-the-gate.md) | Count approvals against the verdict in the gate | proposed |
| [0045](0045-time-limited-waivers.md) | Waive a rule for some paths until a date | proposed |

## Open decisions

None.

## Deferred to v2

- **0015**: a verified responsible user for PRs opened by bot accounts. v1 relies on forge rules and flags bot-authored PRs in the evidence.

## Spikes

| Spike | Question | Status |
|---|---|---|
| S1 | Does a GitHub App's approval count toward required approvals? | Done: yes ([report](../spikes/s1-app-approval-counts.md)) |
| S2 | How to measure complexity change: ast-grep decision points, or lizard? | Open |
| S3 | How to sign evidence attestations | Deferred to v2. v1 relies on write-once storage, a gate-only write identity, and the store's audit log ([0009](0009-compliance-evidence-and-segregation-of-duties.md)) |
| S4 | Actions gate with octo-sts: attacker jobs and `pull_request` runs denied, fork PRs and the review relay work | Done: yes, started from `workflow_run` ([report](../spikes/s4-actions-gate.md), [0029](0029-start-the-gate-from-workflow-run.md)) |

## GitHub behavior checks (2026-10-13)

- **Resolved:**
  - Required checks pinned to a dedicated App cannot be satisfied by any other source. Checks pinned to the GitHub Actions app cannot tell workflows apart. The required check is therefore pinned to the organization's own App, whose tokens come from the broker ([0017](0017-actions-gate-with-oidc-token-broker.md)). The App needs `statuses: write` to be an expected source.
  - The ruleset required-reviewer rule needs an organization, because user-owned repositories have no teams. Rulesets on private repositories need Pro, Team, or Enterprise Cloud ([0011](0011-platform-and-distribution.md)).
- **Resolved by spike S1:** a GitHub App's approving review does count toward required approvals, in rulesets and in classic protection, and a new push dismisses it ([report](../spikes/s1-app-approval-counts.md)). The behavior is undocumented, so option B in [0004](0004-what-a-low-risk-verdict-permits.md) also requires a scheduled canary with automatic fallback.
- **Still open:** whether an App installation with only `contents: read` still counts.

## Compliance scope

SOC 2 and ISO 27001. No GRC function or auditor is engaged yet. The control mapping in [0009](0009-compliance-evidence-and-segregation-of-duties.md) is a best-effort assumption and must be validated before the tool is relied on in an audit period. GRC sign-off is a hard gate for enabling option B of [0004](0004-what-a-low-risk-verdict-permits.md) until [0021](0021-first-standard-change-classes.md) is accepted. 0021 replaces it with policy-owner sign-off on shadow data only where no GRC function exists; an organization with one still requires GRC approval of the enabling policy change.

## Known data gaps

No incident data linked to PRs and no numeric targets yet. [0013](0013-rollout-and-calibration.md) uses risky-PR labels for calibration on past PRs ([0023](0023-name-calibration-on-past-prs.md)) and sets targets from shadow-phase data.
