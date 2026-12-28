# Contributing

## Ground rules

- **Decisions first.** Design decisions are recorded as ADRs in [`docs/adr/`](docs/adr/README.md). A change that alters a decision adds or supersedes an ADR in the same PR.
- **Tests first.** Write the test or golden fixture (`internal/fixture`) before the implementation.
- **Signed, conventional commits.** Every commit is signed and follows [Conventional Commits](https://www.conventionalcommits.org/) (`feat(policy): add layering`). The `commit-msg` hook ([conventional-pre-commit](https://github.com/compilerla/conventional-pre-commit)) checks the format.
- **Small, atomic commits.** One logical change per commit.
- **Pinned dependencies.** Check for the latest release before adding or bumping a dependency. Workflows reference GitHub Actions by tag, and `.github/workflows/actions.lock` pins each tag to a commit SHA (a workflow lockfile that `gh actions-lock` writes). After editing a `uses:` line, run `mise run actions-lock` and commit the lockfile; the `gh-actions-lock-verify-local` hook fails a commit that leaves it out of date, and CI also checks it against GitHub. Renovate updates tags and regenerates the lockfile. Pin runner images to a specific version (`ubuntu-26.04-arm`), never `ubuntu-latest`. Give every workflow job a `timeout-minutes`, so a hung run is cancelled long before GitHub's 6-hour default. A job that calls a reusable workflow (`uses:`) can't set one; the called workflow's jobs carry the limits instead. The shared `no-latest-runners` and `require-timeouts` hooks check both.

## Setup

1. Install [mise](https://mise.jdx.dev). It installs everything else, Go included, at the versions pinned in `mise.toml` and checked against `mise.lock`.
2. Run `mise run setup` once per clone. It installs the tools, then the hooks in `.pre-commit-config.yaml`:
   - pre-commit: file hygiene checks built into prek, then secret scanning, `golangci-lint` (lint and format), `go mod tidy`, `govulncheck`, `go-licenses`, `arbitre` and the shared [pre-commit-hooks](https://github.com/zendern/pre-commit-hooks) on workflows, and shell checks
   - commit-msg: Conventional Commits check
   - pre-push: rejects unsigned commits and pushes to `main`, then `mise run all-tests` (every test suite: today, tests plus the coverage gate)
3. Run `mise run check` (every pre-commit hook, on every file) and `mise run all-tests` while you work. `mise tasks ls` shows every task.

The Go tools are built with the pinned Go, so they can analyze this module. `mise.toml` sets `locked = true`, so a tool missing from `mise.lock` fails instead of installing unchecked: after changing a pin, run `mise lock` and commit `mise.lock` too. Renovate does both. Keep the `go` pin at or above the `go` line in `go.mod`, because Go won't download a newer toolchain on its own here.

## Quality gates

- **Import boundaries** are depguard rules in `.golangci.yml`, so `mise run lint` enforces them (`mise run imports` runs only them). The evaluation core (`approval`, `changeset`, `codeowners`, `content`, `engine`, `policy`, `scoring`, `triggers`, `verdict`) has no network imports and does not import `forge`, `ai`, or `evidence` (ADR 0011). Only `changeset`, `content` and `fetch` may import `os/exec` (ADR 0005, ADR 0033); tests may too. The packages are layered (ADR 0022): `cmd/priskinator` imports only `internal/engine`, `internal/report`, `internal/gate` and `internal/evidence` with its sinks; `engine` is core and does not render; `report` reads no files, git or network; the core never imports `engine` or `report`; and only `engine` calls the git-reading functions in `changeset` (a ruleguard rule). The test in `internal/arch` checks the same layers with `go list`, including transitive dependencies, and fails for a package that is in no layer. A new boundary is a new rule there, with the ADR it comes from in its `desc`.
- **No tagless switches**: write `if` statements instead of `switch { case cond: ... }`. gremlins can't mutate case conditions, because Go's coverage profile has no statement on a case line, so those mutants would never run. A gocritic ruleguard rule in `tools/lint/rules.go` enforces this in `mise run lint`. Tagged (`switch x {`) and type switches are fine, and so is anything in tests, which aren't mutated.
- **Coverage**: `mise run cover` runs the race tests with a coverage profile and fails under 95% for any file, package, or the total (`.testcoverage.yml`). CI runs it through `mise run all-tests`. Excluding a path needs a reason in that file; today only `cmd/priskinator/main.go`, which holds just `main`, is excluded.
- **Mutation testing**: [gremlins](https://gremlins.dev) mutates covered code and fails under 95% test efficacy or 95% mutant coverage (`.gremlins.yaml`), or when more than 2% of mutants time out or never get a test result, because gremlins leaves those out of efficacy. It takes minutes rather than seconds, so it isn't in `mise run check` or the hooks. `BASE=<branch> mise run mutate-diff` mutates every package with Go changes since that branch, tests included, so a PR that only adds tests is measured too. The `mutation` workflow runs that on non-draft PRs that target `main` (a stacked PR runs it once it is retargeted to `main`) and `mise run mutate` on the whole module weekly. A surviving (`LIVED`) mutant is a line whose change no test notices: add the assertion, or say in the PR why it doesn't matter (for example, an equivalent mutant).

## Docs site

`docs/` is published at <https://zendern.github.io/priskinator/> when `main` changes. `mise run docs` previews it, and `mise run docs-build` checks its links and runs the tests of the policy that the guide shows (`docs/examples/shop`). List a new page in `docs/SUMMARY.md`. The `lychee` hook checks every link in the Markdown files, other sites included; one that can't be checked goes in `.lycheeignore` with a reason. A new command or flag needs its page updated in the same PR. Keep pages short, and link decision records by their GitHub URL, because they aren't on the site.

## Pull requests

- Use the PR template and link the issue.
- Stacked PRs are fine: base the PR on the branch it builds on. To update a stack, rebase its branches; GitHub won't merge a stack that has merge commits.
- The `priskinator-gate` workflow rates every PR in advisory mode: a check, a risk label and one comment. It never blocks a merge. It runs the published gate version that the workflow names, so a rule you change counts only after that version moves. `BASE=<base> mise run verdict` rates your branch locally with your own code. [docs/setup.md](docs/setup.md) explains the workflow.
- Changes under `.github/`, policy files, or `docs/adr/` require review from a code owner.
