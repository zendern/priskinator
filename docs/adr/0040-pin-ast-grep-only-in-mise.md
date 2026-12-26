---
status: accepted
date: 2026-12-26
decision-makers: Nathan Zender
---

# Pin ast-grep only in `mise.toml`

Amends ADR 0003 (Failure handling: another ast-grep version is no longer a failure), ADR 0012 (Decision Outcome: how the ast-grep binary is checked) and ADR 0026 (Decision Outcome: The binary).

## Context and Problem Statement

ADR 0026 put the ast-grep version in two places: `mise.toml`, which installs it, and `content.Version`, which priskinator compared with what `ast-grep --version` printed. Any other version failed closed, because a rule can match differently between releases. Every upgrade had to change both, and a test only existed to keep them equal. Since ADR 0039 the gate image installs its scanners from `mise.toml` too, and gitleaks has no such check. Is the second copy still worth keeping?

## Considered Options

1. Pin only in `mise.toml` and run the ast-grep that is found
2. Keep the version in the code as well and check it at run time
3. Build the version from `mise.toml` into the binary and check it at run time

## Decision Outcome

Chosen option: "Pin only in `mise.toml` and run the ast-grep that is found", because the places that matter, the gate image and this repository's CI, already install exactly that version.

priskinator runs `ast-grep` from `PATH`, or the path given with `--ast-grep`, without asking for its version. Everything else that fails a scan closed in ADR 0026 still does: a missing binary, a non-zero exit, a timeout, too much output, or output it can't read.

### Consequences

- Good, because an upgrade changes only `mise.toml` and `mise.lock`.
- Good, because each scan runs one process fewer.
- Bad, because outside the image and this repository, another ast-grep on `PATH` can match differently, or miss something, without an error.

### Confirmation

- The content tests run every shipped rule with the `mise.toml` version, so an upgrade that changes what a rule matches fails there.
- `scripts/check-image.sh` checks that the gate image has the version `mise.toml` pins.

## Pros and Cons of the Options

### Keep the version in the code as well

- Good, because a developer with another ast-grep gets an error rather than a different verdict.
- Bad, because two copies have to be kept in step on every upgrade.

### Build the version in

- Good, because there is one source and still a check.
- Bad, because a plain `go build` or `go install` would have no version to check.
