---
status: accepted
date: 2026-12-24
decision-makers: Nathan Zender
---

# Floors may skip test files, identified by fixed conventions

Amends ADR 0007 (Decision Outcome: criticality floors) and ADR 0010 (Format and validation: what counts as tighter for floors).

## Context and Problem Statement

A floor has only `paths` and `risk`, so it covers test files under those paths too. This repo's medium floor on the core and CLI raised five `*_test.go` files in #158, a test-helper refactor; #101 noted the gap earlier. Floors exist for code that decides verdicts, so raising test-only work is noise (ADR 0013). But a free-form exclude list on floors would be a hole: a repo could exclude `**` and switch every floor off (#160). How can a floor leave out tests without leaving out anything else?

## Decision Drivers

- The opt-out must name a fixed class, not paths a policy supplies.
- Fail closed (ADR 0003): anything that isn't plainly a test stays covered.
- Tighten-only layering against the org baseline (ADR 0010, ADR 0020), and visible on the PR that loosens.

## Considered Options

1. `exclude_paths` on each floor
2. A `skip_tests` switch, with tests identified by the engine's own conventions
3. No opt-out

## Decision Outcome

Chosen option: "A `skip_tests` switch, with tests identified by the engine's own conventions", because it removes the noise and gives a repo nothing to widen.

- **The test class** is fixed in code (`scoring.TestFile`): `*_test.go`; `test_*.py` and `*_test.py`; JavaScript and TypeScript `*.test.*` and `*.spec.*`, and such files under `__tests__/`. Every path of a rename must qualify. These stay covered even with the switch on:
  - fixtures, `testdata/` and anything else not named like a test, including files code reads or embeds
  - a Go test file with a `//go:build` or `// +build` line
  - a change that touches `TestMain` or an `init` function
  - shared helpers that aren't test files (such as `internal/testgit/testgit.go`), `conftest.py`, and every other language
- **The switch.** A floor gets `skip_tests: true` and no path list. The engine marks test files (`changeset.File.Test`) from the head's copy; a file it can't read stays covered.
- **Layering.** Turning the switch on loosens a floor:
  - A repo may set it on its own floors, or on a built-in default floor by repeating that floor's paths and risk.
  - It is refused on a floor the org baseline set, and whenever the org baseline sets `scoring.repo_skip_tests: false`; a refusal fires `policy-weakening-attempt` and leaves the floor as it was.
  - Each switch turned on is reported as an applied weakening, so the PR that adds it fires `policy-loosening`, and later PRs don't.

Addition to ADR 0007's Decision Outcome: a floor with `skip_tests: true` leaves out the files the engine identifies as tests by its fixed conventions (ADR 0028).

Addition to ADR 0010's list of what counts as tighter: for floors, `skip_tests` off. A repo may turn it on for its own or a default floor, which is reported; never for an org-baseline floor or when the org sets `scoring.repo_skip_tests: false` (ADR 0028).

### Consequences

- Good, because test-only work under a floored path isn't raised, and nothing but tests can be left out.
- Good, because the org baseline decides whether repos may use it at all.
- Bad, because test conventions outside the fixed list (Java, Ruby, Rust and others) aren't recognised yet, so those tests stay covered.

### Confirmation

- `internal/scoring` tests for the class (each convention, renames, build constraints, `TestMain` and `init`, helpers and testdata) and for floors skipping only when asked.
- `internal/policy` tests: allowed on repo and default floors, refused on an org floor and when the org forbids it, reported as an applied weakening, no loosening when a policy that used it is deleted, and `scoring.repo_skip_tests` layering.
- A verdict fixture replaying #158 with the core floor skipping tests, and a test that a shared helper stays floored.
- `internal/engine` tests for marking test files from the head, including a build-tagged test and an unreadable file.

## Pros and Cons of the Options

### `exclude_paths` on each floor

- Good, because it is flexible.
- Bad, because `**` switches the floor off, and every check against that is a guess.

### A fixed `skip_tests` switch

- Good, because the class can't be widened by policy.
- Bad, because the class has to be extended in code for each language.

### No opt-out

- Good, because it can't be misused.
- Bad, because test-only work keeps being over-rated.

## More Information

- Issue: #160. Its second part, guards on `scoring.exclude_paths` (no catch-alls, a breadth limit, org caps), follows separately, after #165 changes how `exclude_paths` layers.
- Related: #158, #101, #36 (calibration report), #162.
