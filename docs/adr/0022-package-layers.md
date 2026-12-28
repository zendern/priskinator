---
status: accepted; amended by 0030, 0031, 0033, 0043
date: 2026-12-24
decision-makers: Nathan Zender
---

# Package layers: a thin CLI over a shared engine and report

## Context and Problem Statement

ADR 0011 splits priskinator into a forge-agnostic core and thin adapters, and CI keeps the core off the network. It says nothing about where the steps between them live. With `evaluate` (PR #100) and the verdict comment (PR #139), `cmd/priskinator` resolved the commits, read the base policy and `.gitattributes` from git, layered the policy, computed proposed weakenings and rendered the verdict as text, JSON and Markdown. The gate (ADR 0017), `simulate` and check runs need exactly those steps. Copied, the CLI and the gate could decide or say different things about the same PR. Where do orchestration and rendering live, and how does CI keep them there?

## Decision Drivers

- The CLI and the gate must reach the same verdict and render it the same way (ADR 0011: local commands use the same engine as enforcement).
- One place decides which commits and files are read from the untrusted head, and with which limits (ADR 0005).
- Rendering must not be able to change a decision.
- Boundaries must be checked in CI, including for packages that don't exist yet.

## Considered Options

1. Keep orchestration and rendering in `cmd/priskinator`, and copy them into the gate
2. Shared `internal/engine` and `internal/report` packages, with `cmd` limited to flags, wiring and exit codes
3. A public `pkg/` API for evaluation and rendering

## Decision Outcome

Chosen option: "Shared `internal/engine` and `internal/report` packages", because every entry point then calls one evaluation and one renderer, and the layers can be enforced mechanically. A public API (option 3) commits to compatibility before 1.0 for no current consumer.

### Layers

Amended by ADR 0043: `internal/gate` may also import `internal/evidence` and its S3 sink. Amended by ADR 0033: `internal/fetch`, which downloads the commits, is an adapter the gate may import. Amended by ADR 0030: `cmd/priskinator` may also import `internal/evidence`, to store the record of an evaluation. Amended by ADR 0031: `internal/engine` and `internal/report` may import `internal/fixture`, to run policy fixtures. The original text is kept below for history.

Imports go in one direction only.

| Layer | Packages | May import |
|---|---|---|
| Entry points | `cmd/priskinator` | `internal/engine`, `internal/report`, `internal/gate` |
| Gate | `internal/gate` | `internal/engine`, `internal/report`, `internal/forge/github`, `internal/broker`, and `internal/verdict` as data |
| Orchestration | `internal/engine` | the core |
| Rendering | `internal/report` | `internal/verdict` and the types it holds (`policy`, `scoring`) |
| Core | `changeset`, `content`, `policy`, `scoring`, `triggers`, `verdict` | other core packages only |
| Adapters | `forge/*`, `broker` (tokens, ADR 0017), `ai`, `evidence` | the core's types, as data |

- `internal/engine` takes a request (repository, base, head, org baseline) and always returns a verdict, failed closed on any error (ADR 0003). It is core under ADR 0011: no network, no adapters. It is the only package outside `changeset` that calls `changeset.FromGit`, `ResolveCommit` or `ReadFile`.
- `internal/report` only formats the verdict it is given. It reads no files, git or network, and imports no adapters.
- `cmd/priskinator` parses flags, builds the request, calls the engine, writes the report and picks the exit code.
- The gate's orchestration (engine, AI, evidence, forge, report) lives in its own package, `internal/gate`, run by a `priskinator gate` subcommand in the same binary (added in #154). It evaluates only through `internal/engine`. The adapters it imports so far are `internal/forge/github` and `internal/broker`; `ai` and `evidence` join its row when it uses them.

### Consequences

- Good, because the CLI, the gate, `simulate` and check runs share one evaluation and one renderer.
- Good, because a new entry point gets the same verdict by calling `engine.Evaluate`, and can't skip failing closed.
- Good, because a new package fails CI until it is placed in a layer.
- Bad, because widening a layer, for example letting the gate import an adapter, needs a rule change and the ADR that allows it.

### Confirmation

- depguard rules in `.golangci.yml` (`core`, `core-layers`, `engine`, `report`, `cli`, `gate`) check each file's direct imports.
- A ruleguard rule in `tools/lint/rules.go` keeps the git-reading calls in `internal/engine`.
- `internal/arch`'s test reads `go list` and fails when any package imports outside its layer, when a package has no layer, or when an offline package (the core, the engine or report) reaches the network or an adapter through a dependency. It runs in `mise run all-tests`.

## Pros and Cons of the Options

### Keep it in cmd and copy it into the gate

- Good, because nothing moves now.
- Bad, because two copies of the evaluation and the comment drift apart, and the gate is the copy that enforces.

### Shared engine and report packages

- Good, because one evaluation and one renderer serve every entry point.
- Good, because the boundaries are mechanical and checked in CI.
- Bad, because the tests split by package, and the CLI keeps only end-to-end goldens.

### A public pkg/ API

- Good, because other tools could embed the engine.
- Bad, because it is a compatibility promise before 1.0, with no consumer asking for it.

## More Information

- Issues #142 (the move) and #152 (the enforcement).
- ADR 0005 (untrusted head), ADR 0011 (core and adapters), ADR 0017 (the gate).
