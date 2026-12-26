//go:build ruleguard

// Package gorules holds gocritic ruleguard rules (see .golangci.yml).
package gorules

import "github.com/quasilyte/go-ruleguard/dsl"

// taglessSwitch bans `switch { case cond: ... }`. gremlins cannot mutation
// test case conditions: Go's coverage profile has no statement on a case
// line, so every mutant there is reported NOT COVERED and never run. Use if
// statements (guard clauses read best). Tagged and type switches are fine:
// their cases are constants and types, which gremlins has nothing to mutate.
// Tests are not mutated, so they may use any switch.
func taglessSwitch(m dsl.Matcher) {
	m.Match(`switch { $*_ }`, `switch $_; { $*_ }`).
		Where(!m.File().Name.Matches(`_test\.go$`)).
		Report(`use if statements instead of a tagless switch: gremlins cannot mutate case conditions`)
}

// gitReadsOutsideEngine keeps the calls that read the repository under review
// in internal/engine (ADR 0022). The head is untrusted (ADR 0005), and one
// caller means one place that decides which commits and files are read and
// with which limits. Other packages take the change set as data. Tests may
// call these functions to build inputs.
func gitReadsOutsideEngine(m dsl.Matcher) {
	m.Import("github.com/zendern/priskinator/internal/changeset")
	m.Match(`changeset.FromGit`, `changeset.ResolveCommit`, `changeset.ReadFile`, `changeset.MergeBase`, `changeset.ListFiles`, `changeset.Mainline`, `changeset.Blame`).
		Where(!m.File().PkgPath.Matches(`/internal/engine$`) && !m.File().Name.Matches(`_test\.go$`)).
		Report(`only internal/engine reads git through internal/changeset (ADR 0022); pass the change set in as data`)
}
