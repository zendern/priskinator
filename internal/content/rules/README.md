# Content rule packs

Each `*.yml` file here is a pack of [ast-grep](https://ast-grep.github.io/)
rules, written for the ast-grep version in `content.Version` (and pinned in
`mise.toml`). priskinator embeds them, runs the rules whose policy rule is
enabled over each change's added lines, and fires that policy rule for every
match (ADR 0026).

A rule is an ordinary ast-grep rule with three extra requirements:

- `metadata.trigger` names the policy rule a match fires, such as
  `G9.suppressions`.
- `language` is one `internal/content` supports: bash, go, javascript, json,
  python, tsx, typescript or yaml.
- `severity`, if set, is `hint`, `info` or `warning`, never `error`.
- `metadata.fires_on`, if set, is `removal`: the rule matches something
  protective, such as an auth guard, and fires when a change removes more of
  its matches from a file than it adds (`ScanRemovals`, ADR 0035).

Rule IDs are unique across every pack. Each rule needs positive and negative
cases in `internal/content`'s tests.

## Packs

- `g9.yml`: G9 gaming signals (ADR 0034): suppressions and skipped tests in
  Go, Python, JavaScript and TypeScript, and CI escape hatches in GitHub
  Actions, GitLab CI and CircleCI files. Fixtures are in `../testdata/g9`;
  `TestG9Rules` lists every match they must give.
- `g7.yml`: G7 security-sensitive logic (ADR 0035): TLS verification off, JWT
  without an algorithm allow list, CORS for any origin with credentials,
  cookie flags off, credentials in the source and SQL built from strings,
  and removed auth guards (`*-auth-guard-removed`, fired on removal, with
  before-and-after fixtures in `../testdata/g7-removed`).
  Fixtures are in `../testdata/g7`; `TestG7Rules` lists every match they
  must give, and the JavaScript, TypeScript and TSX copies of each rule must
  stay identical.
