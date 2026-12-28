---
status: accepted
date: 2026-12-24
decision-makers: Nathan Zender
---

# Version the verdict JSON and tie it to its inputs

## Context and Problem Statement

`priskinator evaluate --format json` printed the internal `verdict.Verdict` struct through its JSON tags. The output named no format version, no tool version, no commits and no policy, so a stored verdict could not be tied to what produced it (ADR 0003 requires the same diff, policy and tool version to give the same result), and any refactor of an internal type silently changed the published format. The gate, `simulate` and the evidence records (ADR 0009) will all read or embed this JSON. What should the published format be, and how does it change over time?

## Decision Drivers

- Reproducibility and audit sampling (ADR 0003, threat T10): a verdict must name its inputs.
- The evidence record in ADR 0009 already names `schema`, `base_sha`, `head_sha`, `policy.sha256` and `tool.version`; the verdict should use the same names so the record can embed or map it directly.
- Internal types must stay free to change (ADR 0022).
- The format will be frozen for 1.0 (#150), so readers need a version to check.

## Considered Options

1. Keep encoding the internal struct, and add the new fields to it
2. Separate, versioned output types in `internal/report`, mapped field by field, with a checked-in JSON Schema

## Decision Outcome

Chosen option: "Separate, versioned output types", because only then can the internal types change without changing the format, and the schema makes the format reviewable and testable.

- Every JSON verdict starts with `"schema": "priskinator.verdict/v1"` and a `tool` object (`name`, `version`).
- `base_sha` and `head_sha` are the full commit IDs compared. `policy.sha256` is the hex SHA-256 of the effective policy (defaults, org baseline and repo policy layered), encoded as YAML by `go.yaml.in/yaml/v3`, which sorts map keys. The encoding can change between priskinator versions, so a hash is compared only with hashes from the same tool version.
- `merge_base_sha` is the commit the change was measured from when that is the merge base of the two, as for a pull request (added for the gate, #154). `base_sha` stays the commit whose policy applied. It is left out when the two commits were compared directly.
- `policy.org_sha256` and `policy.repo_sha256` are the hex SHA-256 of the org baseline and the base commit's repo policy files as read, left out when there is no such file. The effective policy alone doesn't fix the verdict: the same value set by the org or by the repo decides whether a loosening is applied and reported or refused (ADR 0020). Tool version, commits and these hashes together identify every input.
- `trigger_risks` is the risk each fired trigger fired at (added for audits, before v1 was released). A team can change a rule's risk later, and a policy hash can't be turned back into the value, so the verdict states it. A comment-only edit can fire a rule below its policy risk (ADR 0027), and this holds that lower one. Floors already record theirs in `score.floors`.
- A failed evaluation still prints the tool and whichever commits and policy were known before it failed; a computed one always has all of them.
- The rest of the fields keep their v1 names and shapes as printed before this decision.
- The JSON Schema is `internal/report/verdict.v1.schema.json`, embedded and exported as `report.SchemaJSON()`. Unknown keys are errors.
- The schema rejects unknown fields, so a reader validating against it would reject any field it doesn't know. Once v1 ships in a release, any change to its fields, including a new optional one, needs a new version (`priskinator.verdict/v2`). Until then, v1 may still change. #150 turns this into the 1.0 compatibility promise.
- `verdict.Verdict` and `scoring.Result` lose their JSON tags; they are no longer the format.

### Consequences

- Good, because a stored verdict names the commits, policy and tool that produced it, and the same inputs give byte-identical output.
- Good, because the evidence record (#31) can reuse the same field names.
- Bad, because every field is written twice, once as the internal type and once as the output type. The mapping is a type conversion where the fields match, so a mismatch fails to compile.

### Confirmation

`internal/report` tests validate real verdicts against the schema, check that the schema rejects unknown keys and missing inputs, and check that repeated writes are byte-identical. The CLI's JSON goldens hold real commit IDs and policy hashes, are validated against the schema, and each is run twice and compared.

## More Information

- ADR 0003 (reproducibility), ADR 0009 (evidence record fields), ADR 0022 (report renders, engine computes).
- Issue #143; the 1.0 format freeze is #150.
