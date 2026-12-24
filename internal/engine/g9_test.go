package engine

import (
	"context"
	"slices"
	"testing"

	"github.com/zendern/priskinator/internal/testgit"
	"github.com/zendern/priskinator/internal/verdict"
)

// TestEvaluateRunsTheShippedG9Rules replays a pull request that games the
// checks every way G9 covers, through the shipped rules (ADR 0034, #25).
func TestEvaluateRunsTheShippedG9Rules(t *testing.T) {
	r := testgit.New(t)
	r.Write("a/a.go", "package a\n\nfunc F() int { return 1 }\n")
	r.Write("a/a_test.go", "package a\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n\tif F() != 1 {\n\t\tt.Fatal(\"F\")\n\t}\n}\n")
	r.Write("b/b_test.go", "package b\n\nimport \"testing\"\n\nfunc TestB(t *testing.T) {}\n")
	r.Write(".github/workflows/ci.yml", "jobs:\n  test:\n    steps:\n      - run: make test\n")
	base := r.Commit("base")
	r.Write("a/a.go", "package a\n\nfunc F() int { return 1 } //nolint:revive\n")
	r.Write("a/a_test.go", "package a\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n\tt.Skip(\"later\")\n}\n")
	r.Git("rm", "-q", "b/b_test.go")
	r.Write(".github/workflows/ci.yml", "jobs:\n  test:\n    steps:\n      - run: make test || true\n")
	head := r.Commit("head")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
	if v.Evaluation != verdict.EvaluationOK {
		t.Fatalf("Evaluate = %+v, want a computed verdict", v)
	}
	for _, rule := range []string{"G9.suppressions", "G9.test-skips", "G9.ci-escape-hatches", "G9.test-deletion"} {
		if !slices.Contains(v.Triggers, rule) {
			t.Errorf("triggers = %v, want %s", v.Triggers, rule)
		}
		if slices.Contains(v.NotEvaluated, rule) {
			t.Errorf("NotEvaluated = %v lists %s", v.NotEvaluated, rule)
		}
	}
	want := []verdict.Reason{
		{Rule: "G9.suppressions", File: "a/a.go", Detail: "line 3: lint suppression (go-nolint)"},
		{Rule: "G9.test-skips", File: "a/a_test.go", Detail: "line 6: test skipped (go-skip)"},
		{Rule: "G9.ci-escape-hatches", File: ".github/workflows/ci.yml", Detail: "line 4: runs a command that lets a failure pass (ci-run-hatch)"},
	}
	for _, w := range want {
		if !slices.Contains(v.Reasons, w) {
			t.Errorf("reasons = %+v, want %+v", v.Reasons, w)
		}
	}
}
