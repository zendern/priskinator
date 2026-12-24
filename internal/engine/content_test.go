package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/content"
	"github.com/zendern/priskinator/internal/testgit"
	"github.com/zendern/priskinator/internal/verdict"
)

func nolintPack(t *testing.T) *content.Pack {
	t.Helper()
	p, err := content.ParsePack([]byte(`id: go-nolint
language: go
message: nolint suppression
metadata: {trigger: G9.suppressions}
rule:
  kind: comment
  regex: '^//\s*nolint'
---
id: go-off
language: go
metadata: {trigger: G9.test-skips}
rule: {kind: comment}
---
id: go-unknown
language: go
metadata: {trigger: X.not-in-policy}
rule: {kind: comment}
`))
	if err != nil {
		t.Fatal(err)
	}
	return &p
}

const offPolicy = "version: 1\ntriggers:\n  G9.test-skips: {enabled: false}\n"

func TestEvaluateRunsTheContentRules(t *testing.T) {
	r := testgit.New(t)
	r.Write(PolicyPath, offPolicy)
	r.Write("a.go", "package a\n\nvar x = 1 //nolint:all // old\n")
	r.Write("big.go", "package a\n")
	r.Write("notes.txt", "//nolint\n")
	base := r.Commit("base")
	r.Write("a.go", "package a\n\nvar x = 1 //nolint:all // old\nvar y = 2 //nolint:all // new\n")
	r.Write("notes.txt", "//nolint\n//nolint again\n")
	r.Write("gone.go", "")
	// Sorted ahead of a.go, so skipping it must not stop the scan.
	r.Write("0-first.md", "//nolint\n")
	head := r.Commit("head")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head, Rules: nolintPack(t)})
	if v.Evaluation != verdict.EvaluationOK {
		t.Fatalf("Evaluate = %+v, want a computed verdict", v)
	}
	want := verdict.Reason{Rule: "G9.suppressions", File: "a.go", Detail: "line 4: nolint suppression (go-nolint)"}
	if !slices.Contains(v.Reasons, want) {
		t.Fatalf("reasons = %+v, want %+v", v.Reasons, want)
	}
	for _, r := range v.Reasons {
		if r.Rule == "G9.suppressions" && r != want {
			t.Errorf("unexpected content reason %+v: only the added Go line counts", r)
		}
	}
	if slices.Contains(v.NotEvaluated, "G9.suppressions") {
		t.Fatalf("NotEvaluated = %v, want the covered rule dropped", v.NotEvaluated)
	}
	if slices.Contains(v.Triggers, "G9.test-skips") || slices.Contains(v.Triggers, "X.not-in-policy") {
		t.Fatalf("triggers = %v: disabled and unknown rules must not run", v.Triggers)
	}
}

func TestEvaluateFailsClosedWhenContentRulesCannotRun(t *testing.T) {
	r := testgit.New(t)
	r.Write("a.go", "package a\n")
	base := r.Commit("base")
	r.Write("a.go", "package a\n\nvar y = 2\n")
	head := r.Commit("head")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head, Rules: nolintPack(t), AstGrep: "/nonexistent/ast-grep"})
	if v.Evaluation != verdict.EvaluationDegraded || !slices.Contains(v.Triggers, verdict.TriggerContentUnavailable) {
		t.Fatalf("Evaluate = %+v, want a degraded verdict with content-unavailable", v)
	}
	if !strings.Contains(v.Error, "find ast-grep") || !slices.Contains(v.NotEvaluated, "G9.suppressions") {
		t.Fatalf("Error %q, NotEvaluated %v", v.Error, v.NotEvaluated)
	}
}

func TestEvaluateNeedsNoAstGrepWithoutWork(t *testing.T) {
	r := testgit.New(t)
	r.Write("a.go", "package a\n")
	r.Write("README.md", "# a\n")
	base := r.Commit("base")
	r.Write("README.md", "# a\n\nmore\n")
	head := r.Commit("head")
	missing := "/nonexistent/ast-grep"

	// No Go file changed, so nothing runs and the rules count as checked.
	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head, Rules: nolintPack(t), AstGrep: missing})
	if v.Evaluation != verdict.EvaluationOK || slices.Contains(v.NotEvaluated, "G9.suppressions") {
		t.Fatalf("Evaluate = %+v", v)
	}
	// No rules at all, so nothing is covered either.
	v = Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head, Rules: &content.Pack{}, AstGrep: missing})
	if v.Evaluation != verdict.EvaluationOK || !slices.Contains(v.NotEvaluated, "G9.suppressions") {
		t.Fatalf("Evaluate = %+v", v)
	}
}

func TestEvaluateFailsClosedOnAnOversizeScannedFile(t *testing.T) {
	r := testgit.New(t)
	r.Write("a.go", "package a\n")
	base := r.Commit("base")
	r.Write("a.go", "package a\n\n//"+strings.Repeat("x", content.MaxFileBytes)+"\n")
	head := r.Commit("head")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head, Rules: nolintPack(t)})
	if v.Evaluation != verdict.EvaluationDegraded || !strings.Contains(v.Error, "over the 1048576-byte limit") {
		t.Fatalf("Evaluate = %+v", v)
	}
}

func TestEvaluateUsesTheShippedRulesByDefault(t *testing.T) {
	r := testgit.New(t)
	r.Write("a.go", "package a\n")
	base := r.Commit("base")
	r.Write("a.go", "package a\n\nvar y = 2\n")
	head := r.Commit("head")

	t.Cleanup(func() { defaultRules = content.Default })
	defaultRules = func() (content.Pack, error) { return content.Pack{}, errors.New("bad shipped pack") }
	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
	if v.Evaluation != verdict.EvaluationDegraded || !strings.Contains(v.Error, "bad shipped pack") {
		t.Fatalf("Evaluate = %+v, want the shipped rules' error to fail closed", v)
	}
	defaultRules = func() (content.Pack, error) { return *nolintPack(t), nil }
	v = Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head})
	if v.Evaluation != verdict.EvaluationOK || slices.Contains(v.NotEvaluated, "G9.suppressions") {
		t.Fatalf("Evaluate = %+v, want the shipped rules run", v)
	}
}

func TestScannable(t *testing.T) {
	added := []changeset.Hunk{{Added: []changeset.Line{{Line: 1, Text: "x"}}}}
	cases := map[string]struct {
		f    changeset.File
		want bool
	}{
		"regular":       {changeset.File{NewMode: changeset.ModeRegular, Hunks: added}, true},
		"executable":    {changeset.File{NewMode: changeset.ModeExecutable, Hunks: added}, true},
		"nothing added": {changeset.File{NewMode: changeset.ModeRegular}, false},
		"binary":        {changeset.File{NewMode: changeset.ModeRegular, Binary: true, Hunks: added}, false},
		"lfs":           {changeset.File{NewMode: changeset.ModeRegular, LFS: true, Hunks: added}, false},
		"symlink":       {changeset.File{NewMode: changeset.ModeSymlink, Hunks: added}, false},
		"submodule":     {changeset.File{NewMode: changeset.ModeSubmodule, Hunks: added}, false},
	}
	for name, tc := range cases {
		if got := scannable(tc.f); got != tc.want {
			t.Errorf("%s: scannable = %v, want %v", name, got, tc.want)
		}
	}
	f := changeset.File{Hunks: []changeset.Hunk{{Added: []changeset.Line{{Line: 2}, {Line: 3}}}, {Added: []changeset.Line{{Line: 9}}}}}
	if got := addedLines(f); !slices.Equal(got, []int{2, 3, 9}) {
		t.Fatalf("addedLines = %v", got)
	}
}
