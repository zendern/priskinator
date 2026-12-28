# End state

What priskinator looks like when the decisions in the [ADRs](../adr/README.md)
are all built. Checked against `main` and the open pull requests on 2026-12-28.
[README.md](README.md) shows today.

## The system

Green is on `main`, yellow is in an open pull request, grey is not started.
Yellow today: approval counting.

```mermaid
flowchart TD
  subgraph repo["Covered repository"]
    pr["Pull request or review"]
    signal["Signal workflow<br/>no permissions"]
    caller["Caller workflow<br/>on the default branch"]
    trust["Trust policy"]
    repopolicy["Repo policy"]
  end
  subgraph central["Organization's policy repository"]
    orgpolicy["Org baseline and waivers"]
    drift["Scheduled settings check"]
    auditor["Auditor report"]
  end
  subgraph product["priskinator"]
    workflow["Reusable workflow gate.yml"]
    action["Action"]
    image["Signed image"]
    gate["gate"]
    engine["Engine: triggers, score, verdict"]
    rules["Content rules G7, G8, G9"]
    ai["AI assessment<br/>can only raise risk"]
    approvals["Approval counting"]
    evidence["Evidence records<br/>and local folder"]
  end
  broker["Token broker<br/>public or self-hosted octo-sts"]
  provider["AI provider the org approved"]
  store["Write-once evidence store"]
  check["Check, label,<br/>team requests, comment"]

  pr --> signal --> caller --> workflow --> action --> image --> gate
  trust --> broker
  gate --> broker
  gate --> engine
  repopolicy --> engine
  orgpolicy --> engine
  rules --> engine
  gate --> ai --> provider
  ai --> engine
  gate --> approvals --> check
  gate --> check
  gate --> evidence --> store
  drift --> store
  store --> auditor

  classDef built fill:#d3f3d8,stroke:#2a7a3b,color:#10301a
  classDef review fill:#fff1c2,stroke:#9a7400,color:#3a2c00
  classDef planned fill:#ececec,stroke:#777,color:#333
  class pr,signal,caller,trust,repopolicy,workflow,action,image,gate,engine,rules,evidence,broker,check built
  class approvals review
  class orgpolicy,drift,auditor,ai,provider,store planned
```

The engine already accepts an org baseline as a file (`--org-policy`). It is
grey here because nothing fetches one from a central repository, and the action
has no input for it. The check exists, but nothing requires it yet. The broker
is green for the public octo-sts only.

## What each release adds

| Part | ADR | State on 2026-12-28 | Release |
|---|---|---|---|
| Change set, path and shape triggers, score, verdict | [0003](../adr/0003-verdict-model.md), [0006](../adr/0006-mandatory-human-review-triggers.md), [0007](../adr/0007-risk-and-complexity-scoring.md) | On `main` | v0.1.0 |
| Content rules G7, G8 and G9 | [0006](../adr/0006-mandatory-human-review-triggers.md), [0026](../adr/0026-run-content-rules-outside-the-verdict.md), [0034](../adr/0034-detect-g9-gaming-signals.md), [0035](../adr/0035-detect-g7-security-content.md), [0036](../adr/0036-detect-g8-supply-chain-changes.md), [0039](../adr/0039-find-secrets-with-gitleaks.md) | On `main` | v0.1.0 |
| `test`, `explain`, `simulate` | [0010](../adr/0010-policy-configuration-and-inheritance.md) | `test` (as `test-policy`) and `explain` on `main`, `simulate` in #187 | v0.1.0 |
| Evaluation and merge record formats | [0009](../adr/0009-compliance-evidence-and-segregation-of-duties.md) | On `main`. `evaluate` writes evaluation records, the gate doesn't yet | v0.1.0 |
| Gate in shadow and advisory modes | [0017](../adr/0017-actions-gate-with-oidc-token-broker.md), [0029](../adr/0029-start-the-gate-from-workflow-run.md) | On `main`, running here in advisory mode | v0.1.0 |
| Signed binaries and changelog | [0011](../adr/0011-platform-and-distribution.md) | In #240 (#141) | v0.1.0 |
| Waivers | [0009](../adr/0009-compliance-evidence-and-segregation-of-duties.md), [0045](../adr/0045-time-limited-waivers.md) | In review (#50) | v0.2.0 |
| Write-once store, merge record collector, auditor report | [0009](../adr/0009-compliance-evidence-and-segregation-of-duties.md) | Not started (#48, #49, #54) | v0.2.0 |
| Approval counting | [0004](../adr/0004-what-a-low-risk-verdict-permits.md), [0044](../adr/0044-count-approvals-in-the-gate.md) | In review (#44) | v0.2.0 |
| Settings check, self-hosted broker | [0005](../adr/0005-trust-boundary-and-enforcement.md), [0017](../adr/0017-actions-gate-with-oidc-token-broker.md) | Not started (#52, #41) | v0.2.0 |
| AI assessment | [0008](../adr/0008-ai-assessment-layer.md), [0025](../adr/0025-org-allowlist-for-ai-providers.md) | Policy fields only (#55 to #59) | v0.3.0 |
| Required check, break-glass | [0009](../adr/0009-compliance-evidence-and-segregation-of-duties.md), [0013](../adr/0013-rollout-and-calibration.md) | Not started (#60, #51) | After 1.0 |
| Bot approval of standard changes | [0004](../adr/0004-what-a-low-risk-verdict-permits.md), [0021](../adr/0021-first-standard-change-classes.md) (proposed) | Not started (#64) | After 1.0 |
| Complexity and history factors | [0007](../adr/0007-risk-and-complexity-scoring.md) | Not started (#29, #72) | After 1.0 |
| Other git hosts | [0011](../adr/0011-platform-and-distribution.md) | Not started (#68) | After 1.0 |

## Packages the end state adds

`gate` stays the only package that connects the engine to the outside world.
New parts are adapters it calls, or data it passes to the engine.

```mermaid
flowchart TD
  cmd["cmd/priskinator"] --> gate
  cmd --> engine
  cmd --> report
  cmd --> evidence
  gate --> engine
  gate --> report
  gate --> forge["forge/github, later others"]
  gate --> broker
  gate --> fetch
  gate --> evidence["evidence: records and sinks"]
  gate --> ai["ai: provider adapters"]
  engine --> core["Core: verdict, triggers, scoring,<br/>content, changeset, policy"]
  engine --> calibration["calibration"]
  report --> calibration
  report --> core
  ai -.->|"result as data, through gate"| engine

  classDef built fill:#d3f3d8,stroke:#2a7a3b,color:#10301a
  classDef review fill:#fff1c2,stroke:#9a7400,color:#3a2c00
  classDef planned fill:#ececec,stroke:#777,color:#333
  class cmd,gate,engine,report,forge,broker,fetch,evidence,core built
  class calibration review
  class ai planned
```

Today `engine.Request` has no field for an AI result, so adding the AI means
adding one, and failing closed when a policy turns the AI on and no result
arrives.
