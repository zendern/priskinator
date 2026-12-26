# Architecture

How priskinator fits together on `main` today. The planned end state is in
[end-state.md](end-state.md). The reasons behind each part are in the
[ADRs](../adr/README.md).

| Page | Shows | Kept up to date by |
|---|---|---|
| This page | The system, one evaluation, one gate run, where trust ends | Hand. Update it in the PR that changes what it shows |
| [packages.md](packages.md) | Every package, what it does and what it imports | `mise run arch-docs`. `mise run all-tests` fails when the page is out of date |
| [end-state.md](end-state.md) | What is built, in review and planned | Hand. Update it when a milestone's scope changes |

## The system today

Solid boxes run today. Dashed boxes exist on `main` but nothing starts them
yet: the action, the reusable workflow and the caller that would run
`priskinator gate` on pull requests are still open
([#37](https://github.com/zendern/priskinator/issues/37),
[#38](https://github.com/zendern/priskinator/issues/38),
[#39](https://github.com/zendern/priskinator/issues/39)).

```mermaid
flowchart LR
  dev["Person at a terminal"] --> evaluate["priskinator evaluate"]
  pr["Pull request to priskinator"] --> dogfood["priskinator.yml workflow<br/>report-only, job token"]
  dogfood --> evaluate
  evaluate --> engine["Engine: one verdict"]
  evaluate --> out["Text, JSON or Markdown"]
  dogfood --> comment["Job summary and one comment"]

  gate["priskinator gate<br/>shadow, advisory, enforcing"] -.-> engine
  gate -.-> broker["octo-sts token broker"]
  gate -.-> github["Check run, label,<br/>team requests, comment"]
  image["Signed container image on GHCR"] -.-> gate

  classDef idle stroke-dasharray: 5 5
  class gate,broker,github,image idle
```

The dogfood workflow and the gate are separate paths. The workflow calls
`evaluate` from a script and posts with the job's own token. It is not the gate
in [ADR 0017](../adr/0017-actions-gate-with-oidc-token-broker.md), and
[#61](https://github.com/zendern/priskinator/issues/61) replaces it.

## One evaluation

`engine.Evaluate` does this for every command, so they all reach the same
verdict ([ADR 0022](../adr/0022-package-layers.md)). An error at any step gives
a high-risk verdict that needs a human
([ADR 0003](../adr/0003-verdict-model.md)).

```mermaid
flowchart TD
  request["Base commit, head commit,<br/>optional org baseline file"] --> commits["Resolve both commits"]
  commits --> changes["changeset: what changed,<br/>read from git objects"]
  commits --> policy["policy: defaults, then org baseline,<br/>then the base commit's repo policy"]
  changes --> triggers["triggers: path rules G1 to G8,<br/>shape rules G9 and G10"]
  policy --> triggers
  changes --> content["content: G7 to G9 by ast-grep,<br/>manifests and gitleaks"]
  policy --> content
  content -->|"comment-only files"| scoring
  changes --> scoring["scoring: points, then floors"]
  policy --> scoring
  policy --> loosening["Compare the head's policy<br/>and name each loosening"]
  triggers --> verdict["verdict: the highest risk wins,<br/>any failure raises it"]
  content --> verdict
  scoring --> verdict
  loosening --> verdict
  verdict --> report["report: text, JSON, Markdown"]
```

The verdict can also take an AI result, which may only raise the risk. Nothing
produces one yet, and turning the AI on in a policy has no effect.

## One gate run

`priskinator gate --github-event --fetch --mode advisory`, as the action in
[#217](https://github.com/zendern/priskinator/pull/217) calls it. The signal
workflow belongs to the pull request, so the gate trusts nothing from it except
that a commit exists ([ADR 0029](../adr/0029-start-the-gate-from-workflow-run.md)).

```mermaid
sequenceDiagram
  participant S as Signal workflow (untrusted)
  participant G as priskinator gate (default branch)
  participant H as GitHub API
  participant B as Token broker
  participant E as Engine
  S->>G: workflow_run with a head commit ID
  G->>H: Default branch tip, open pull requests with that head
  Note over G: None found: stop, nothing to gate
  G->>B: OIDC token for this workflow run
  B-->>G: Short-lived token for this repository
  G->>H: Download the commits into an empty repository
  G->>E: Evaluate from the merge base, with the tip's policy
  E-->>G: Verdict
  G->>H: Look up the pull requests again
  Note over G: Moved or closed: post nothing
  G->>H: Check run
  opt Advisory or enforcing
    G->>H: Risk label, team requests, one comment
  end
  G->>H: End the broker's token
```

In shadow mode the check is always neutral. In enforcing mode it stays pending
on every pull request, because approvals are not counted yet
([#44](https://github.com/zendern/priskinator/issues/44)).

## Where trust ends

```mermaid
flowchart LR
  subgraph untrusted["Untrusted: the pull request controls it"]
    head["Head commit"]
    text["Title, body, comments"]
    signal["Signal workflow"]
  end
  subgraph trusted["Trusted: a reviewed merge controls it"]
    base["Base policy, .gitattributes<br/>and gitleaks settings"]
    caller["Caller workflow and trust policy"]
    org["Org baseline"]
  end
  subgraph process["Gate job"]
    git["git, from changeset and fetch<br/>no hooks, no repository config"]
    grep["ast-grep and gitleaks, from content<br/>copies in a temporary directory"]
    decide["Engine and report<br/>no network"]
    post["Adapters: GitHub and the broker"]
  end
  head -->|"objects, never run"| git
  signal -->|"commit ID only"| post
  text -->|"commands, if the author can write"| post
  base --> git
  caller --> post
  org --> decide
  git --> decide
  git --> grep
  grep --> decide
  decide --> post
```

- Only `changeset`, `content` and `fetch` may start another program.
- The core packages, `engine` and `report` can't reach the network, even through
  a dependency. `internal/arch` checks that.
- The broker holds the App's key, so the process that reads the pull request
  never does ([ADR 0017](../adr/0017-actions-gate-with-oidc-token-broker.md)).
