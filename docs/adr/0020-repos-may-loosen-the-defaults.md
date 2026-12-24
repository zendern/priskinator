---
status: accepted; amended by 0025
date: 2026-10-15
decision-makers: Nathan Zender
---

# Repos may loosen the built-in defaults; the org baseline stays a floor

Amends ADR 0010 (Merge semantics, second and third bullets; Confirmation, first bullet).

## Context and Problem Statement

ADR 0010 makes every layer tighten-only: a repo can never weaken anything above it, including the built-in defaults. The defaults are a conservative starting point written without knowledge of any codebase. Dogfooding showed they misjudge some repos (they rate engine-logic changes low and count test lines like code), and a repo with no org baseline has no way to correct them except waivers. Should a repo be able to loosen the defaults, and if so, what stops a PR from loosening its own review?

## Decision Drivers

- The org baseline is the organization's control and must stay a floor (ADR 0010).
- A repo should be able to tune the shipped defaults to its codebase.
- A loosening must never take effect without a human seeing it (threat T1, ADR 0002).
- Evidence must show which weakenings are in force (ADR 0009).

## Considered Options

1. Keep tighten-only for every layer (ADR 0010 as written)
2. Let a repo loosen fields only the defaults set; the org baseline stays a floor
3. Let a repo loosen anything, including the org baseline

## Decision Outcome

Chosen option: "Let a repo loosen fields only the defaults set", because it lets a repo correct defaults that don't fit it while keeping the organization's baseline as a hard floor, and the loosening still goes through human review.

Amended by ADR 0025: the AI supplier fields (`ai.enabled` turning the AI on, provider, model, endpoint and `ai.allowed`) are the exception; only the org baseline can open them. The original text is kept below for history.

Replacement for ADR 0010, Merge semantics, second and third bullets:

- **Fields the org baseline sets are a floor.** A repo cannot remove or disable them, remove their paths, lower their floors, raise their thresholds, or disable the AI if the baseline requires it. A repo field that tries is rejected per field as ADR 0019 describes, with a `policy-weakening-attempt` trigger, and the baseline value applies. A rule's paths count as set when the org sets `paths` or `add_paths` for it, and a rule's `enabled` flag is locked whenever the org configures that rule.
- **Fields only the built-in defaults set can be loosened** by the repo: for example narrowing a default glob, raising a threshold, or disabling a default rule. The repo's value takes effect, and each loosened field is reported as an applied weakening with its JSON pointer.
- **A loosening never takes effect without human review.** Policy is read from the base branch only (ADR 0005), so a PR that changes `.priskinator/` is evaluated under the old policy, cannot apply its own change, and fires G2 (ADR 0006), which always requires human review. That PR's verdict fires `policy-loosening` and names each field its policy loosens, so the reviewer sees what is being given up rather than only a YAML diff. After merge, every evaluation's evidence lists the weakenings in force (ADR 0009).

Replacement for ADR 0010, Confirmation, first bullet:

- Merge-semantics tests: for every field, a tightening is applied; a weakening is rejected when the org baseline sets the field, and applied and reported when only the defaults do.

### Consequences

- Good, because a repo can fix defaults that misjudge its codebase without waivers.
- Good, because the org baseline is still a floor, and every loosening is named in the policy PR's verdict and in later evidence.
- Bad, because a repo without an org baseline can loosen any default. The protection is human review of the policy PR and the weakenings recorded in evidence, not the tool refusing.

### Confirmation

Tests in `internal/policy` cover each field with an org-set case (weakening rejected) and a defaults-only case (weakening applied and reported).

## Pros and Cons of the Options

### Tighten-only everywhere

- Good, because it is the simplest rule and the tool always refuses.
- Bad, because a repo is stuck with defaults written without knowledge of it.

### Loosen defaults only

- Good, because local tuning is possible and the org floor holds.
- Bad, because the effective policy depends on which layer set each field, so the evidence has to say.

### Loosen anything

- Good, because it is the most flexible.
- Bad, because the org baseline stops being a control.

## More Information

- ADR 0010: layered policy configuration.
- ADR 0019: weakenings of org-set fields are rejected per field.
- ADR 0018: how an accepted ADR is amended.
