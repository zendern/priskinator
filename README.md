<div align="center">

<picture>
  <source media="(prefers-reduced-motion: reduce) and (prefers-color-scheme: dark)" srcset="assets/logo/logo-dark.svg">
  <source media="(prefers-reduced-motion: reduce)" srcset="assets/logo/logo-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="assets/logo/logo-animated-dark.svg">
  <img src="assets/logo/logo-animated-light.svg" alt="priskinator logo: glasses, a raised eyebrow and a green, amber and red mouth" width="160" height="160">
</picture>

# priskinator

[![ci](https://github.com/zendern/priskinator/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/zendern/priskinator/actions/workflows/ci.yml?query=branch%3Amain)
[![mutation](https://github.com/zendern/priskinator/actions/workflows/mutation.yml/badge.svg?branch=main)](https://github.com/zendern/priskinator/actions/workflows/mutation.yml?query=branch%3Amain)
[![CodeRabbit Pull Request Reviews](https://img.shields.io/coderabbit/prs/github/zendern/priskinator?utm_source=oss&utm_medium=github&utm_campaign=zendern%2Fpriskinator&labelColor=171717&color=FF570A&link=https%3A%2F%2Fcoderabbit.ai&label=CodeRabbit+Reviews)](https://coderabbit.ai)
[![Go](https://img.shields.io/github/go-mod/go-version/zendern/priskinator?logo=go&logoColor=white)](go.mod)
[![Docs](https://img.shields.io/badge/docs-zendern.github.io%2Fpriskinator-2E7D32)](https://zendern.github.io/priskinator/)
[![License: Apache 2.0](https://img.shields.io/badge/License-Apache_2.0-blue)](LICENSE)
[![mise](https://img.shields.io/badge/mise-enabled-7C4DFF?logo=mise&logoColor=white)](https://mise.jdx.dev)
[![prek](https://img.shields.io/badge/prek-enabled-DE611A?logo=precommit&logoColor=white)](https://prek.j178.dev)
[![golangci-lint](https://img.shields.io/badge/golangci--lint-enabled-00ADD8?logo=go&logoColor=white)](https://golangci-lint.run)
[![gremlins](https://img.shields.io/badge/gremlins-mutation_testing-6E4C9E)](https://github.com/go-gremlins/gremlins)
[![arbitre](https://img.shields.io/badge/arbitre-enabled-2088FF?logo=githubactions&logoColor=white)](https://github.com/jdx/arbitre)
[![Renovate](https://img.shields.io/badge/Renovate-enabled-1A1F6C?logo=renovatebot&logoColor=white)](https://docs.renovatebot.com)
[![Conventional Commits](https://img.shields.io/badge/Conventional_Commits-1.0.0-FE5196?logo=conventionalcommits&logoColor=white)](https://www.conventionalcommits.org)

</div>

AI writes code faster than people can review it. Rating each change by risk shows reviewers where to look first, and is the first step to merging low-risk changes automatically, up to the risk a team accepts. Teams under SOC 2 or similar rules also have to prove how each change was controlled, which takes fixed rules and an audit trail, not a model's opinion. [Why priskinator](https://zendern.github.io/priskinator/why.html) says more.

priskinator rates the merge risk of a pull request and says when a human must review it. The rules are fixed and explained, so the same change always gets the same answer:

- **Some changes always need a human**: changes to CI, linters, hooks, tests, auth, dependencies, or the gate itself.
- **Everything else gets a risk score** of low, medium or high, with each point accounted for.
- **When a check can't run, the rating goes up**, never down.

[How priskinator rates a PR](docs/verdict.md) lists the rules and the score.

It is early: until 1.0, any release may change a format. The gate advises and doesn't block merges yet, and a person reviews every change. Automatic approval of low-risk changes, an optional AI pass, which can raise a rating but never lower it, and write-once evidence storage for SOC 2 and ISO 27001 audits are planned.

## Use it on pull requests

[Set up the gate](docs/setup.md) to rate every pull request in GitHub Actions and post the result as a check. It starts in a mode that blocks nothing and posts only that check. A repository can adjust the rules in `.priskinator/policy.yaml`; [this repository's policy](.priskinator/policy.yaml) is an example.

## Use it on your machine

Each [release](https://github.com/zendern/priskinator/releases) has binaries for Linux and macOS, on amd64 and arm64. Verify the archive you download before you unpack it:

```sh
gh attestation verify priskinator_*.tar.gz --repo zendern/priskinator --signer-workflow zendern/priskinator/.github/workflows/release.yml
```

priskinator also needs `git`, [ast-grep](https://ast-grep.github.io) and [gitleaks](https://github.com/gitleaks/gitleaks) on your `PATH`, at the versions in [`mise.toml`](mise.toml). Without the last two, every change is rated high. Then rate a branch in its clone:

```sh
priskinator evaluate           # rate what this branch adds to the default branch
priskinator evaluate --pr 123  # rate a GitHub pull request, with a token in GH_TOKEN
priskinator explain            # show why the branch got its rating
```

## Design

Design decisions live in [`docs/adr/`](docs/adr/README.md). [`docs/architecture/`](docs/architecture/README.md) shows how the parts fit together, today and in the planned end state.

## Development

Requirements: [mise](https://mise.jdx.dev). `mise run setup` installs Go, the linters and every other tool at the versions pinned in `mise.toml`, plus the git hooks. See [CONTRIBUTING](CONTRIBUTING.md).

```sh
mise run setup      # install the pinned tools and the git hooks (once per clone)
mise run test       # go test with the race detector
mise run lint       # golangci-lint
mise run fmt        # gofumpt and goimports
mise run check      # every pre-commit hook on every file (CI runs the same; tests are all-tests)
mise run cover      # tests with the coverage gate (.testcoverage.yml)
mise run all-tests  # every test suite (the pre-push hook and CI)
mise run imports    # import boundary rules only (also part of lint)
mise run mutate     # mutation testing with gremlins (slow; BASE=<ref> mise run mutate-diff for changed packages)
mise run vuln       # govulncheck
mise run licenses   # dependency license check
mise run build      # ./bin/priskinator
mise run release-check  # is main ready for a release? (docs/releasing.md)
```

Layout:

| Path | Purpose |
|---|---|
| `cmd/priskinator` | CLI entry point: flags, wiring, exit codes |
| `internal/engine` | One evaluation end to end, from a request to a verdict |
| `internal/report` | Human, JSON and Markdown rendering of a verdict |
| `internal/changeset` | Change set from git, read as data |
| `internal/policy` | Policy schema, validation, layering |
| `internal/triggers` | Mandatory human-review rules (G1-G10) |
| `internal/content` | ast-grep rule packs and gitleaks over added lines |
| `internal/scoring` | Risk score and factor breakdown |
| `internal/verdict` | Fail-closed verdict |
| `internal/evidence` | Evidence records |
| `internal/evidence/sink` | Where evidence records are stored, one package per store |
| `internal/forge/github` | GitHub adapter |
| `internal/ai` | Optional AI assessment |
| `internal/gate` | One gate run: find the pull request, rate it, post the verdict |
| `internal/broker` | Short-lived token the gate posts with |
| `internal/fetch` | Downloads the commits the gate rates |
| `internal/fixture` | Golden fixtures: loading and comparing |
| `internal/testgit` | Scratch git repositories for tests |
| `internal/arch` | Test that checks the package layers (ADR 0022) |

## License

[Apache-2.0](LICENSE)
