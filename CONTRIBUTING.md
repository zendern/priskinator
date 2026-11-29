# Contributing

## Ground rules

- **Decisions first.** Design decisions are recorded as ADRs in [`docs/adr/`](docs/adr/README.md). A change that alters a decision adds or supersedes an ADR in the same PR.
- **Tests first.** Write the test or golden fixture (`internal/fixture`) before the implementation.
- **Signed, conventional commits.** Every commit is signed and follows [Conventional Commits](https://www.conventionalcommits.org/) (`feat(policy): add layering`). The `commit-msg` hook ([conventional-pre-commit](https://github.com/compilerla/conventional-pre-commit)) checks the format.
- **Small, atomic commits.** One logical change per commit.
- **Pinned dependencies.** Check for the latest release before adding or bumping a dependency. Workflows reference GitHub Actions by tag, and `.github/workflows/actions.lock` pins each tag to a commit SHA (a workflow lockfile that `gh actions-lock` writes). After editing a `uses:` line, run `mise run lock` and commit the lockfile; the `gh-actions-lock-verify-local` hook fails a commit that leaves it out of date, and CI also checks it against GitHub. Renovate updates tags and regenerates the lockfile. Pin runner images to a specific version (`ubuntu-24.04`), never `ubuntu-latest`. Give every workflow job a `timeout-minutes`, so a hung run is cancelled long before GitHub's 6-hour default. A job that calls a reusable workflow (`uses:`) can't set one; the called workflow's jobs carry the limits instead. The shared `no-latest-runners` and `require-timeouts` hooks check both.

## Setup

1. Install Go (version in `go.mod`), [mise](https://mise.jdx.dev), [prek](https://prek.j178.dev), and the [`gh` CLI](https://cli.github.com) with the `gh actions-lock` extension (`gh extension install github/gh-actions-lock`; `mise run lock` runs it). mise installs the pinned Go, prek and the Go tools itself, so run `mise install` in the repo:
   ```sh
   mise install
   ```
   `mise` reads the pinned prek version from `mise.toml`. zizmor needs no install: prek builds the pinned `zizmor-pre-commit` hook itself.
2. Run `prek install` to enable the hooks in `.pre-commit-config.yaml`:
   - pre-commit: file hygiene checks built into prek, then `gofumpt`, `golangci-lint`, `zizmor` on changed workflows, and the offline workflow lockfile check, in parallel
   - commit-msg: Conventional Commits check
   - pre-push: `mise run cover` (tests plus the coverage gate)
3. Run `mise run check` while you work. `mise tasks ls` shows every task.

The other Go tools (golangci-lint, gofumpt, govulncheck, go-licenses, go-test-coverage, gremlins) are installed by mise at the versions pinned in `mise.toml`, built with the `go.mod` toolchain.

## Quality gates

- **Import boundaries** are depguard rules in `.golangci.yml`, so `mise run lint` enforces them (`mise run imports` runs only them). The evaluation core (`changeset`, `content`, `policy`, `scoring`, `triggers`, `verdict`) has no network imports and does not import `forge`, `ai`, or `evidence` (ADR 0011). Only `changeset` and `content` may import `os/exec` (ADR 0005); tests may too. A new boundary is a new rule there, with the ADR it comes from in its `desc`.
- **No tagless switches**: write `if` statements instead of `switch { case cond: ... }`. gremlins can't mutate case conditions, because Go's coverage profile has no statement on a case line, so those mutants would never run. A gocritic ruleguard rule in `tools/lint/rules.go` enforces this in `mise run lint`. Tagged (`switch x {`) and type switches are fine, and so is anything in tests, which aren't mutated.
- **Coverage**: `mise run cover` runs the race tests with a coverage profile and fails under 95% for any file, package, or the total (`.testcoverage.yml`). CI runs it in place of `mise run test`. Excluding a path needs a reason in that file; today only `cmd/priskinator/main.go`, which holds just `main`, is excluded.
- **Mutation testing**: [gremlins](https://gremlins.dev) mutates covered code and fails under 95% test efficacy or 95% mutant coverage (`.gremlins.yaml`), or when more than 2% of mutants time out, because gremlins leaves timed-out mutants out of efficacy. It takes minutes rather than seconds, so it isn't in `mise run check` or the hooks. `BASE=<branch> mise run mutate-diff` mutates every package with Go changes since that branch, tests included, so a PR that only adds tests is measured too. The `mutation` workflow runs that on non-draft PRs that target `main` (a stacked PR runs it once it is retargeted to `main`) and `mise run mutate` on the whole module weekly. A surviving (`LIVED`) mutant is a line whose change no test notices: add the assertion, or say in the PR why it doesn't matter (for example, an equivalent mutant).

## Pull requests

- Use the PR template and link the issue.
- Stacked PRs are fine: base the PR on the branch it builds on.
- Changes under `.github/`, policy files, or `docs/adr/` require review from a code owner.
