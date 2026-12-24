# priskinator

[![merged](https://github.com/zendern/priskinator/actions/workflows/merged.yml/badge.svg)](https://github.com/zendern/priskinator/actions/workflows/merged.yml)
[![prek](https://img.shields.io/badge/prek-enabled-DE611A?logo=precommit&logoColor=white)](https://github.com/j178/prek)

priskinator runs in CI against pull requests. It decides, deterministically, when a human must review a change: changes to CI, linters, hooks, tests, auth, or the gate itself always require review, and everything else is tiered by a transparent risk score. An optional AI pass can raise the risk level but never lower it. Every decision is recorded as evidence for SOC 2 and ISO 27001.

Design decisions live in [`docs/adr/`](docs/adr/README.md).

## Development

Requirements: [mise](https://mise.jdx.dev). `mise run setup` installs Go, the linters and every other tool at the versions pinned in `mise.toml`, plus the git hooks. See [CONTRIBUTING](CONTRIBUTING.md).

```sh
mise run setup      # install the pinned tools and the git hooks (once per clone)
mise run test       # go test with the race detector
mise run lint       # golangci-lint
mise run fmt        # gofumpt and goimports
mise run check      # fmt-check, lint, all-tests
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
| `cmd/priskinator` | CLI entry point |
| `internal/changeset` | Change set from git, read as data |
| `internal/policy` | Policy schema, validation, layering |
| `internal/triggers` | Mandatory human-review rules (G1-G10) |
| `internal/content` | ast-grep rule packs over added lines |
| `internal/scoring` | Risk score and factor breakdown |
| `internal/verdict` | Fail-closed verdict |
| `internal/evidence` | Evidence records and sinks |
| `internal/forge/github` | GitHub adapter |
| `internal/ai` | Optional AI assessment |
| `internal/fixture` | Golden-fixture test harness |

## License

[Apache-2.0](LICENSE)
