---
status: proposed
date: 2026-12-26
decision-makers: Nathan Zender
---

# Find secrets with a pinned gitleaks, configured only by the base branch

Amends ADR 0006 (Trigger groups: G2 and G7), ADR 0012 (Decision Outcome: a second pinned binary) and ADR 0026 (Decision Outcome: a second scanner, and more files read).

## Context and Problem Statement

ADR 0006 lists hardcoded credentials among the G7 content rules. ADR 0026 runs content rules through ast-grep, which matches syntax. A secret isn't syntax: what marks it is the shape and randomness of a value, in any kind of file. Gitleaks maintains a large set of rules for that, and this repository already runs it as a pre-commit hook. How does the gate run it over an untrusted pull request, when gitleaks has several ways to be told to stay quiet and a pull request can write to all of them?

## Decision Drivers

- A pull request must not be able to hide its own secret (ADR 0005).
- What a repository has already told gitleaks to accept, and had reviewed, still counts.
- The secret must not be repeated in a comment, the evidence or a log.
- Fail closed (ADR 0003): a scan that skipped a file is not a scan that found nothing.

## Considered Options

1. ast-grep rules for a few token shapes and for names such as `password`
2. The gitleaks binary, run like ast-grep
3. gitleaks as a Go library

## Decision Outcome

Chosen option: "The gitleaks binary, run like ast-grep", because it brings maintained rules for every file type and fits the way ADR 0026 already confines a scanner.

- **The rule.** A secret in an added line fires a new default rule, `G7.secrets`, at high risk with security as reviewers. It is separate from `G7.security-content`, so the verdict says which of the two was checked, and a policy can route or switch off either.
- **What is scanned.** Every changed text file with added lines, up to 16 MiB each, read from the head commit's objects. A finding counts when it covers an added line. Binary files are not scanned; `G10.binary` already asks for a human.
- **Whose settings.** `.gitleaks.toml`, any file it extends, and `.gitleaksignore` are read from the tip of the base branch, like the policy (ADR 0010). The pull request's copies are scanned as files and never read as settings. With no `.gitleaks.toml` on the base, gitleaks' built-in rules apply.
- **`gitleaks:allow` comments** in the head are ignored. A secret stays accepted when the base's copy of the file (its old path, for a rename or a copy) holds the same secret under the same gitleaks rule, and there either its line has the comment or `.gitleaksignore` lists it. So moving or reformatting an accepted line stays quiet, and putting a new secret on that line does not. This is stricter than gitleaks, which accepts whatever is at an ignored line. `.gitleaksignore` entries that name a commit are for scans of history and have no effect here.
- **G2 grows.** `**/*gitleaks*.toml` and `**/.gitleaksignore` join `G2.gate-governance`. Otherwise one low-risk pull request could loosen the settings and the next one use them.
- **The secret stays inside.** Only the rule, its description, the path and the line leave `internal/content`. No error quotes the report.
- **One version pin.** `mise.toml` pins gitleaks, and the gate image installs it from there with mise. Unlike ast-grep, priskinator does not check the version it finds: ast-grep runs rules written for one release, while gitleaks brings its own. A second copy of the version in the code would only have to be kept in step.
- **Running it.** gitleaks runs over copies in a temporary directory with an empty environment, a timeout and an output cap. Anything gitleaks logs as an error fails the scan, as does everything ADR 0026 lists, and the verdict is `degraded` with `content-unavailable`.
- **Files gitleaks would skip.** `gitleaks dir` silently skips a file whose name contains an archive extension anywhere, such as `feature.branch.ts` (`.br`), and one whose first bytes look like a PDF. The copies are therefore named and started so that neither happens.
- **Where it comes from.** `evaluate` and `gate` take `--gitleaks`, or use the one on `PATH`. The gate image ships it. This repository's pre-commit hook runs the same binary.

### Consequences

- Good, because the rules are maintained by others and cover hundreds of kinds of secret.
- Good, because a repository that already uses gitleaks needs no new configuration.
- Bad, because gitleaks misses weak passwords such as `password = "hunter2"`.
- Bad, because gitleaks' own built-in allowlist still applies, for example to lockfiles and to paths ending in `gitleaks.toml`.
- Bad, because a file `.gitleaks.toml` extends is only watched by G2 when `gitleaks` is in its name. A repository that names it otherwise should add it to its policy.
- Bad, because outside the image and this repository, a different gitleaks on `PATH` can find different things.
- Bad, because every evaluation of a text change now needs a second binary and takes about half a second longer.

### Confirmation

- `internal/content/gitleaks_test.go` runs the pinned binary: each way a pull request could silence the scan, the base's settings, secrets the base accepted, and a fake binary for every failure.
- `internal/engine/secrets_test.go` replays a pull request that adds a secret and changes the settings to hide it.
- `scripts/check-image.sh` checks that the gate image has the version `mise.toml` pins.
- A new gitleaks version arrives as a change to `mise.toml`, and the tests above run against it.

## Pros and Cons of the Options

### ast-grep rules

- Good, because it needs no second binary.
- Bad, because a few patterns in four languages miss most secrets, and names such as `password` flag harmless values.

### The gitleaks binary

- Good, because it is confined the way ast-grep is.
- Bad, because its silent skips have to be worked around, and a new release has to be checked for more.

### gitleaks as a Go library

- Good, because there would be no binary to ship and no files to disguise.
- Bad, because it brings about 60 modules, some under licenses outside our allow list, and network packages the core may not depend on (ADR 0011).
