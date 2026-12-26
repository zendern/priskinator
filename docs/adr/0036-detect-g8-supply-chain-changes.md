---
status: accepted
date: 2026-12-24
decision-makers: Nathan Zender
---

# Detect G8 supply-chain changes by comparing parsed manifests

Amends ADR 0006 (Decision Outcome: G8).

## Context and Problem Statement

ADR 0006 makes four supply-chain changes mandatory triggers: a new direct dependency in any manifest, registry or index configuration, package install hooks, and container base image changes. Registry files such as `.npmrc` were already a path rule (`G8.registry-config`); the rest were listed under "Not checked yet". A new dependency or a new install hook is a change to one entry of a structured file, and a version bump must not count as one, so whether an entry is new depends on the whole file on both sides, not on the changed lines alone. How are these changes found?

## Decision Drivers

- A version bump of an existing dependency is scored, not a mandatory trigger (ADR 0006), so Renovate and Dependabot PRs don't flood the security reviewers.
- Only direct dependencies count: an indirect one moving in a lockfile or a `// indirect` line is not a decision someone made in the PR.
- A manifest that can't be read must fail closed (ADR 0003).
- Cover the manifests the first adopters use: Go, npm, Python and Cargo, and Dockerfiles.

## Considered Options

1. ast-grep rules on added lines
2. Parse each changed manifest on both sides and compare
3. Lockfile diffs

## Decision Outcome

Chosen option: "Parse each changed manifest on both sides and compare", because the question is set membership (which dependencies, hooks and images the head has that the base hadn't), which a line rule can't answer: a moved or reformatted entry would look new, and a bump looks the same as an addition. ast-grep also has no grammar for go.mod, TOML or Dockerfiles. Lockfiles list every indirect dependency, so they answer a different question.

`content.SupplyChain` reads the base and head copies of each changed manifest. The engine passes it every changed file it recognises, reading the base copy at the old path of a rename. It fires, at the head line that names the entry:

- **`G8.new-dependency`**, for each direct dependency the head has and the base hadn't, by name:
  - `go.mod`: `require` and `tool` lines not marked `// indirect`. An indirect dependency that becomes direct counts.
  - `package.json`: `dependencies`, `devDependencies`, `optionalDependencies` and `peerDependencies`.
  - `requirements*.txt` and `requirements*.in`: one requirement per line, by PEP 503 normalised name.
  - `pyproject.toml`: `project.dependencies`, `project.optional-dependencies`, `dependency-groups`, `build-system.requires`, and Poetry's `dependencies`, `dev-dependencies` and group dependencies, by normalised name.
  - `Cargo.toml`: `dependencies`, `dev-dependencies` and `build-dependencies`, also under `workspace` and `target.*`.
- **`G8.install-hooks`**, for an npm `preinstall`, `install`, `postinstall`, `prepare`, `preprepare` or `postprepare` script that is new or whose command changed.
- **`G8.base-image`**, for each image a `FROM` line in a `Dockerfile*`, `*.dockerfile` or `Containerfile*` names that the base didn't, leaving out `scratch` and earlier build stages.
- **`G8.registry-config`**, beside its path rule, for a new `replace` in `go.mod`, a new npm `publishConfig.registry`, new pip index options (`--index-url`, `--extra-index-url`, `--find-links`, `--trusted-host`), new uv, Poetry or PDM index or source settings in `pyproject.toml`, and a Cargo dependency from a git repository or another registry, or a new `[patch]` table.

A new manifest counts every entry as new; a deleted one has nothing new. A manifest that doesn't parse, on either side, fails the content checks closed. The checks need no ast-grep, and they count as checked whenever their policy rules are enabled.

### Consequences

- Good, because the four G8 rules run on every change, and a dependency bump doesn't fire.
- Good, because each manifest type has before-and-after fixtures (`internal/content/testdata/g8`, named `*.fixture` so tools don't read them as real manifests).
- Bad, because a new TOML parser (`github.com/BurntSushi/toml`, MIT) joins the dependencies.
- Bad, because a renamed dependency (same package under a new key) counts as new, and other ecosystems (Maven, Gradle, Bundler, Composer, NuGet) are not covered yet.
- Neutral, because version bumps are still not scored: ADR 0006 says they feed the score, and no factor does that yet.

### Confirmation

`internal/content/supplychain_test.go` compares the fixtures and lists every expected finding; `internal/engine/g8_test.go` runs the checks on a real repository, including a rename, a deletion, a disabled rule and an unreadable manifest.
