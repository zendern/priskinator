# Reading a priskinator verdict

priskinator rates every pull request low, medium or high risk. Two things
decide the rating, and the higher of the two wins.

## Triggers

A trigger is a rule for changes that are risky by nature, whatever their size:
CI workflows, security code, new dependencies and so on (ADR 0006). Each
trigger sets a minimum risk and names the reviewers the change needs. The
verdict comment lists every trigger that fired with what it is for and the risk
it fired at. When a trigger sets a higher risk than the score, the comment names
the triggers that raised it.

| Triggers | Covers | Risk | Reviewers |
|---|---|---|---|
| G1, G2 | CI/CD pipelines, priskinator's own policy and repository settings | high | platform |
| G3 to G6 | Lint config, hook managers, test harness, build scripts | medium | platform |
| G7 | Security-sensitive paths and logic | high | security |
| G8 | New dependencies, registries, install hooks, base images | high | security |
| G9 | Suppressions, skipped or deleted tests, CI escape hatches | medium | platform |
| G10 | Submodules, symlinks, newly executable files | medium | platform |

### What runs today

`G7.secrets` fires when an added line in any text file holds a secret such as
a key or token. It runs a pinned gitleaks (ADR 0039). The verdict names the
file, the line and the gitleaks rule, never the secret.

- Your `.gitleaks.toml` and `.gitleaksignore` count as they are on the base
  branch. Changes to them in the pull request don't, and changing them
  fires `G2.gate-governance`.
- A `gitleaks:allow` comment added in the pull request doesn't count either. A
  secret the base branch already accepts stays accepted when its line moves.
- To clear a false positive, have a reviewer approve it. Once merged with its
  comment or `.gitleaksignore` entry, it won't fire again.

The rules that match paths, the G10 rules, `G9.test-deletion` and
`G9.snapshot-only` run on every change: G1 to G6, `G7.security-paths`,
`G8.registry-config` and all of G10. The rules that read the changed code run
through a pinned ast-grep (ADR 0026), on added lines (removed lines for
removed guards), so the same text inside a string or a plain comment never
fires:

- `G9.suppressions`: `//nolint`, `# noqa`, `# type: ignore`, `eslint-disable`,
  `@ts-ignore`, `istanbul ignore` and the like in Go, Python, JavaScript and
  TypeScript
- `G9.test-skips`: `t.Skip`, `pytest.mark.skip`, `pytest.mark.xfail`,
  `unittest.skip`, `it.skip`, `xit` and the like
- `G9.ci-escape-hatches`: `continue-on-error: true`, `allow_failure: true` and
  `if: false` in CI files, and `|| true`, `exit 0`, `set +e` or `--no-verify`
  in a CI step's commands
- `G7.security-content`: TLS verification turned off, JWT verification
  without an algorithm allow list, CORS that allows any origin with
  credentials, cookie `Secure` or `HttpOnly` turned off and SQL built from
  strings, in Go, Python, JavaScript and TypeScript (ADR 0035). It also fires
  when a change removes an auth guard, such as `@login_required`, auth
  middleware in a route or `@UseGuards`, and names the removed line; a guard
  that only moves or is reworded doesn't count.

`G9.test-deletion` fires when a test file is deleted or loses more assertion
lines than it gains, and `G9.snapshot-only` when snapshot or golden files
change with no source change (ADR 0034).

The supply-chain rules compare each changed manifest's old and new copies
(ADR 0036): `go.mod`, `package.json`, `requirements*.txt`, `pyproject.toml`,
`Cargo.toml` and Dockerfiles.

- `G8.new-dependency`: a direct dependency the change adds. A version bump
  doesn't count, and neither does an indirect dependency.
- `G8.install-hooks`: an npm `preinstall`, `install`, `postinstall` or
  `prepare` script added or changed.
- `G8.base-image`: an image a `FROM` line names that it didn't before.
- `G8.registry-config`, besides the registry files it watches: a new `replace`
  in `go.mod`, a new package index or source, or a Cargo dependency from git or
  another registry.

A manifest priskinator can't parse fails the content checks closed, as below.

A rule your own policy adds without paths is listed under "Not checked yet"
(in JSON, `not_evaluated`), since nothing checks it.

If the content rules can't run, for example because gitleaks or ast-grep
is missing, the verdict fires `content-unavailable`, rates the change high and
says why. The rules it couldn't run, such as `G9.suppressions`,
stay listed as not checked.

A file too large to read (over 1 MiB, or 16 MiB for the secret scan) is
skipped, and the other files are still checked. The verdict is still high and
fires `content-unavailable`, which names the skipped file so a person knows to
look at it. The rules that skipped it stay listed as not checked, even when
they found something in another file.

### Comment-only changes

When a change only edits comments in a file, such as a typo fix or a reworded
doc comment, the triggers that watch that file still fire and still name their
reviewers, but at low risk, and the reason says "comment-only change". Floors
skip the file, and its lines don't count toward size or the test signal
(ADR 0027).

priskinator only treats a file this way when it can show that nothing but
comments changed: Go token by token, YAML as data, and Python, shell,
JavaScript and TypeScript through ast-grep. Anything else stays at full risk:
another language, a file it can't parse, a prompt file, a rename or mode
change, and any change to a comment that tools act on, such as `//go:build`,
`//nolint`, `# noqa`, `eslint-disable`, `@ts-ignore`, a shebang or an encoding
line. A policy can raise the comment-only risk with `comment_only: {risk:
medium}`, or keep a rule's full risk for every edit with `comment_only: full`
on that rule.

### Waived rules

A policy can waive a rule for some paths until a date (ADR 0045). The verdict
then lists each file it covered as `waiver`, with who owns the waiver and its
last day, and counts down the last 14 days. An expired waiver is named too, so
you can see why the rule fires again.

## Score

Five factors each add points. The comment shows only the factors that added
some.

| Factor | Measures | Points |
|---|---|---|
| size | Changed lines (added plus removed) | up to 50: 0, up to 200: 5, up to 500: 15, up to 1000: 25, more: 40 |
| files | Files changed | up to 10: 0, up to 30: 5, up to 100: 15, more: 25 |
| diffusion | Directories touched | up to 2: 0, up to 5: 5, up to 10: 15, more: 25 |
| complexity_delta | Complexity added (not measured yet) | up to 5: 0, up to 15: 10, more: 25 |
| test_signal | Source lines changed when no test changed | up to 20: 0, up to 100: 5, more: 15 |

The total sets the score's risk: under 20 points is low, 20 to 49 is medium,
and 50 or more is high. Lockfiles, vendored code and files marked
`linguist-generated` are left out of every factor. A floor in the policy can
raise the risk for particular paths, and the comment names any that applied.
A floor with `skip_tests: true` leaves out test files, which priskinator
identifies itself (`*_test.go`, `test_*.py`, `*.test.ts` and the like) and a
policy can't widen; shared helpers and testdata stay covered (ADR 0028).

Leaving files out of the score never hides them from the rules or the
floors. A repository can leave out more with `scoring.exclude_paths` in its
policy or `linguist-generated` marks in `.gitattributes`, within limits
(ADR 0037). A pattern such as `**` that names no directory, file name or
extension is ignored. So is one that would take the repository's own
exclusions past half of the files it tracks at the base commit; an org
baseline can lower that share, cap the number of patterns, or forbid repo
exclusions. Each ignored pattern is listed under `policy-weakening-attempt`
and the rest still apply. A pull request that adds or widens an exclusion
fires `policy-loosening`.

## Your repository's numbers

These are the built-in defaults from `internal/policy/defaults.yaml`. A
repository's `.priskinator/policy.yaml` can change them. Any change that
weakens a default fires the `policy-loosening` trigger, so it needs human
review before it takes effect (ADR 0010). So does an edit that loosens one of
the repository's own rules, even if it stays stricter than the defaults, such as
raising its own limit from 4000 to 4500. So does a change that deletes the
policy file, listing each of its rules that would stop applying, or one that
makes it invalid, since every later change would ignore it. The JSON output
(`priskinator evaluate --format json`) shows the exact values used for a
verdict.

## The JSON output

Every JSON verdict starts with `"schema": "priskinator.verdict/v1"` and the
priskinator version that computed it. A computed verdict also has the base and
head commit IDs and `policy`: `sha256`, a hash of the effective policy, plus
`org_sha256` and `repo_sha256`, hashes of the org baseline and the base's repo
policy files when they exist. `trigger_risks` gives the risk each trigger fired
at, and `score.floors` the risk of each floor that applied, so a stored verdict
still says so after the policy changes. When the change was measured from the merge base,
as for a pull request, `merge_base_sha` names it. A failed verdict has only the inputs known
before it failed. Together they tie a stored verdict to its inputs: the same
inputs give byte-identical output. The format is described by the JSON Schema
in `internal/report/verdict.v1.schema.json`, which rejects unknown fields, so
once v1 is released any change to its fields is a new version (ADR 0024).
