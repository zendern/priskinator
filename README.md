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

priskinator runs in CI against pull requests. It decides, deterministically, when a human must review a change: changes to CI, linters, hooks, tests, auth, or the gate itself always require review, and everything else is tiered by a transparent risk score. An optional AI pass can raise the risk level but never lower it. Every decision is recorded as evidence for SOC 2 and ISO 27001.

To use it in a repository, see [Set up the gate](docs/setup.md).

Design decisions live in [`docs/adr/`](docs/adr/README.md).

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
| `internal/fixture` | Golden fixtures: loading and comparing |
| `internal/arch` | Test that checks the package layers (ADR 0022) |

## License

[Apache-2.0](LICENSE)
