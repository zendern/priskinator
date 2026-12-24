# AGENTS.md

Guidance for coding agents working in this repository. It points into [README](README.md), [CONTRIBUTING](CONTRIBUTING.md), and [`docs/adr/`](docs/adr/README.md) rather than repeating them; read those for the full rules.

## What this is

priskinator is a Go CLI that runs in CI against pull requests and decides, deterministically, when a human must review a change. Mandatory triggers (changes to CI, linters, hooks, tests, auth, or the gate itself) always require review. Everything else is tiered by a transparent additive risk score. An optional AI pass can raise the risk, never lower it. Every decision is recorded as evidence for SOC 2 and ISO 27001.

The project is early. `changeset`, `policy`, `triggers`, `content`, `scoring`, `verdict`, `engine`, `report`, and `fixture` are implemented (`content` ships no rule packs yet). `forge/github` reads pull requests but posts nothing yet. `evidence` and `ai` hold only a package doc comment, and the CLI has `evaluate` and `version`. The design is ahead of the code: each `internal/` package's doc comment names its ADR, so read that ADR before changing or filling in the package.

## Commands

Everything runs through [mise](https://mise.jdx.dev). `mise run setup` installs the tools at the versions pinned in `mise.toml` and checked against `mise.lock`, Go included, then the git hooks. Run it once per clone.

```sh
mise run check                                      # every pre-commit hook on every file: run this and all-tests before calling work done
mise run test                                       # tests with the race detector, listing each one
mise x -- go test -race -count=1 -run TestMergeMixed ./internal/policy/   # a single test
mise run lint                                       # golangci-lint, including the import boundaries and the ruleguard rule
mise run fmt                                        # gofumpt and goimports
mise run cover                                      # tests with the 95% coverage gate
mise run all-tests                                  # every test suite (today, tests with the coverage gate)
BASE=origin/main mise run mutate-diff               # mutation-test the packages changed since BASE (slow)
mise run fuzz                                       # fuzz the git diff parsers, FUZZTIME each (default 30s); seeds in internal/changeset/testdata/fuzz-seeds/
mise run vuln                                       # govulncheck
mise run licenses                                   # go-licenses against the allow list
mise run build                                      # ./bin/priskinator
```

Hooks run through [prek](https://prek.j178.dev). Before a commit: file hygiene, secret scanning, golangci-lint, `go mod tidy`, govulncheck, go-licenses, shell checks, and arbitre plus the shared workflow hooks on `.github/`. On the message: Conventional Commits. Before a push: signed commits only, no pushes to `main`, and `mise run all-tests`. CI runs the pre-commit-stage hooks with `--all-files`, `mise run all-tests`, 30 seconds of fuzzing per parser target, and mutation testing on non-draft PRs that target `main` (skipped when every changed file is under `docs/` or is Markdown).

## Architecture

The verdict pipeline (ADR 0003): change set, then mandatory triggers, content rules, and the risk score (plus the optional AI result), combined into a fail-closed verdict that is written as evidence.

- **`internal/changeset`**: `FromGit` builds the change set between two full commit IDs. The PR head is untrusted (ADR 0005), so git runs only as plumbing with a scrubbed environment, no hooks or fsmonitor, no textconv or external diff, attributes read from an empty tree, and binary judged from content. Keep every new git call inside those settings. Tests build scratch repositories with real `git` through `internal/testgit`.
- **`internal/policy`**: policy schema version 1. The JSON Schema (`policy.v1.schema.json`) and the built-in `defaults.yaml` are embedded. `Parse` validates one layer: a single YAML document with no duplicate keys, a supported version, the schema (unknown keys are errors), then the checks the schema cannot express. `Resolve` layers the defaults, the org baseline (`Overlay`: trusted, may replace anything), then the repo policy (`Merge`: tighten-only). A repo loosening is dropped field by field and fires `policy-weakening-attempt`. An invalid repo policy is ignored and fires `config-invalid`. An invalid org baseline is an error. What "tighter" means per field is documented on `Merge`. Only the org baseline approves where AI assessment sends code and which models run: its `ai.provider` and `ai.model` are the defaults and `ai.allowed` lists, per provider, the models and endpoints a repo may pick instead (ADR 0025). A repo can't turn the AI on or pick a supplier the org doesn't allow, even with no org baseline; that logic is in `supplier.go`.
- **`internal/content`**: content rules (ADR 0026). Rule packs are ast-grep rules in `rules/*.yml`, embedded; each names the policy rule it fires in `metadata.trigger`. `Scan` copies the changed files it is given into a temporary directory and runs the pinned ast-grep there (`Version`, equal to the `mise.toml` pin) with an empty environment, a timeout and an output cap, and keeps only matches on added lines. Any failure is an error, never "nothing found". The content tests run the real binary, so they need `mise install`.
- **`internal/fixture`**: golden fixtures, each a YAML synthetic PR with the expected risk, review requirement, triggers, and reviewers (`testdata/valid/`). Unknown fields are rejected. Expectations are not exhaustive, so fixtures survive new rules. A `content:` section gives content-rule findings as data, so verdict fixtures need no ast-grep. Unit tests and the planned `priskinator test` command share this harness (ADR 0010).
- **`internal/engine`**: `Evaluate` runs one evaluation from a `Request` (repository, base, head, org baseline) and always returns a verdict, failed closed on any error. It resolves the commits, reads the change set, the base policy and `.gitattributes` from git, layers the policy, computes proposed weakenings, runs the enabled content rules over the head's copies of the changed files (passing the findings to `verdict.Evaluate` as data, ADR 0026), and records the verdict's inputs (tool version, commits, effective-policy hash). It is core (no network, no adapters) and the only caller of `changeset.FromGit`, `MergeBase`, `ResolveCommit` and `ReadFile` outside tests (ADR 0022). With `Request.FromMergeBase` the change is measured from the merge base, as for a pull request, while the policy still comes from the base.
- **`internal/report`**: renders a verdict as human text, JSON or Markdown (`Write`, `ParseFormat`). The JSON is a versioned format (`priskinator.verdict/v1`, ADR 0024) with its own output types and a checked-in JSON Schema (`verdict.v1.schema.json`); add a field to the schema and the mapping in `json.go`, not just to `verdict.Verdict`. It only formats what it is given: no files, git or network. Every entry point renders here, so the CLI and the gate say the same thing (ADR 0022).
- **`internal/forge/github`**: the only package that talks to GitHub, through go-github, whose types stay inside it. `MergedBetween` lists merged pull requests for calibration; `Pull`, `Files`, `Reviews` and `Timeline` read one. For the gate, `DefaultBranch` gives the branch whose policy applies and `OpenPulls` finds the open pull requests into it by head commit (ADR 0029). `PostCheck` posts a check run, `PutComment` keeps one comment by the same App up to date, `AddLabel`, `RemoveLabel` and `RequestTeam` route the pull request, and `RevokeToken` ends the token; they are the only writes. It returns no patches: diffs come from git. Every request goes through `retry`, which waits out rate limits up to `Options.MaxWait`; read lists with `everyPage`. Tests replay recorded responses from `testdata/` through an in-memory transport, inside a `synctest` bubble when they wait.
- **`internal/gate`**: `Run` is one gate evaluation, behind `priskinator gate` (ADR 0022, ADR 0029). It takes only a head commit ID from the event, finds the open pull requests into the default branch with that head, evaluates against the branch's current tip from the merge base, and renders with `report`. No such pull request means nothing to gate; an error means no verdict, never a pass. With `Publish` it gets a token from `broker` and posts the verdict as a check run: always neutral in shadow, and pending in enforcing until review is no longer required. Outside shadow it then labels the pull request with its risk, requests the routed teams once each, and keeps one verdict comment; a failure there is only a warning. It posts nothing when the pull request has moved on. `Heads` turns the Actions event that started the job into the commits to gate, for `gate --github-event`: a `workflow_run`, a command comment from someone with write access, or a push to the default branch.
- **`internal/broker`**: gets the short-lived token the gate publishes with (ADR 0017). `New` returns the `Provider` the configuration selects; octo-sts, the only one so far, trades the Actions OIDC token at a configurable https broker. Any failure is an error with no fallback. `Token` prints as `[redacted]`; only `Reveal` returns the value. Never put a response body or a credential in an error.
- **`internal/fetch`**: `Commits` downloads full commit IDs over https into a bare scratch repository, for `gate --fetch` (ADR 0033). The token goes to git through the environment only.
- **`cmd/priskinator`**: flag parsing, wiring and exit codes only; evaluation goes through `engine` (or `gate`) and output through `report`. `main` only calls `run(args, stdout, stderr) int`. Logic and tests go in `run.go` and the command files; `main.go` is the only coverage exclusion. The CLI's tests are end-to-end goldens in `testdata/evaluate/`.
- **`Dockerfile`**: the gate action's image: `priskinator`, the ast-grep `mise.lock` pins, and git. `.github/workflows/image.yml` builds it on pull requests, checks it with `scripts/check-image.sh`, and publishes it from `main` to GHCR with signed provenance (ADR 0011). The hadolint and trivy hooks check it, and `.trivyignore.yaml` lists the trivy rules that don't apply, with reasons.
- **`internal/testgit`**: `testgit.New(t)` builds a scratch git repository with an isolated, signing-free configuration and no hooks; `Write`, `Symlink` and `Commit` build commits. Import it only from `_test.go` files (depguard's `testgit` rule).
- **`internal/arch`**: no code, only a test that checks the package layers with `go list` (ADR 0022). A new package fails it until you add it to the layer table there.

Fail closed: an unknown or invalid value must make a verdict stricter, never looser. For example, `Risk.Rank` ranks unknown risks highest.

## Rules CI enforces

- **Import boundaries** (depguard in `.golangci.yml`, from ADR 0011 and ADR 0005). The core (`changeset`, `content`, `engine`, `policy`, `scoring`, `triggers`, `verdict`) imports nothing from the network (`net`, `net/http`, `crypto/tls`, go-github) and never imports `forge`, `ai`, or `evidence`: pass their data in instead. Only `changeset`, `content` and `fetch` may import `os/exec`; tests and the test-only `internal/testgit` may too. Use `go.yaml.in/yaml/v3`, not `gopkg.in/yaml.*`, and `errors` with `fmt.Errorf("%w")`, not `github.com/pkg/errors`. A new boundary is a new depguard rule that names its ADR.
- **Package layers** (ADR 0022: depguard, a ruleguard rule, and the `internal/arch` test). `cmd` imports `engine` and `report`, not the core packages; `engine` does not import `report`; `report` imports no `os`, `path/filepath`, `io/fs`, `changeset`, `engine`, network packages or adapters; the core never imports `engine` or `report`; only `engine` calls the git-reading functions in `changeset`. The `internal/arch` test also fails when an offline package (core, engine, report) reaches the network or an adapter through any dependency.
- **No tagless switches** (`switch { case cond: ... }`) outside tests. Write `if` statements. gremlins cannot mutate case conditions, so `tools/lint/rules.go` bans them. Tagged and type switches are fine.
- **Coverage**: at least 95% for every file, every package, and the total (`.testcoverage.yml`). Lowering a threshold or excluding a path needs a reason in that file.
- **Mutation testing**: at least 95% efficacy and 95% mutant coverage, and at most 2% timed-out mutants (`.gremlins.yaml`, `scripts/gremlins.sh`). A surviving mutant needs an assertion that kills it, or a reason in the PR.
- **`//nolint`** must name the linter and give a reason.

## Working conventions

- Write the test or golden fixture before the implementation (aka use Mutation Test Driven Development MTDD, so RED test, GREEN test, MUTATE code, REFACTOR test and code).
- A change that alters a design decision adds or supersedes an ADR in the same PR (start from `docs/adr/template.md` and update the index in `docs/adr/README.md`).
- Commits are signed, follow Conventional Commits, and hold one logical change each.
- Pin everything: actions by exact tag, with `.github/workflows/actions.lock` pinning each tag to a commit (run `mise run actions-lock` after editing a `uses:` line), runners by version (never `*-latest`), remote prek hooks by frozen SHA, and tools in `mise.toml` (run `mise lock` after changing one). Renovate bumps them. Check for the latest release before adding or bumping a dependency.
- Stacked PRs are normal: base a PR on the branch it builds on. Use `.github/pull_request_template.md`.
- Changes under `.github/`, policy files, or `docs/adr/` need a code owner's review.
