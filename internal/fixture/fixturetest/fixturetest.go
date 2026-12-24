// Package fixturetest runs golden fixtures as subtests. It is separate from
// package fixture so the testing package stays out of the priskinator binary
// (ADR 0010). Import it only from _test.go files.
package fixturetest

import (
	"testing"

	"github.com/zendern/priskinator/internal/fixture"
)

// Run loads the fixtures in dir and checks eval against each one as a subtest.
func Run(t *testing.T, dir string, eval func(fixture.Fixture) (fixture.Result, error)) {
	t.Helper()
	for _, f := range mustLoad(t, dir) {
		t.Run(f.Name, func(t *testing.T) { check(t, f, eval) })
	}
}

func mustLoad(t testing.TB, dir string) []fixture.Fixture {
	t.Helper()
	fixtures, err := fixture.Load(dir)
	if err != nil {
		t.Fatalf("load fixtures: %v", err)
	}
	return fixtures
}

// check evaluates one fixture and reports every unmet expectation.
func check(t testing.TB, f fixture.Fixture, eval func(fixture.Fixture) (fixture.Result, error)) {
	t.Helper()
	got, err := eval(f)
	if err != nil {
		t.Fatalf("%s: evaluate: %v", f.Path, err)
	}
	for _, d := range fixture.Compare(f.Expect, got) {
		t.Errorf("%s: %s", f.Path, d)
	}
}
