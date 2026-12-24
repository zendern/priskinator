package engine

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/content"
	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/testgit"
	"github.com/zendern/priskinator/internal/verdict"
)

const replayPolicy = `version: 1
triggers:
  G2.gate-governance:
    add_paths: ["internal/policy/defaults.yaml"]
scoring:
  floors:
    - description: the policy layer decides what the gate enforces
      paths: ["internal/policy/**"]
      risk: high
`

// TestEvaluateReplaysACommentOnlyEdit replays PR 156: one comment edited in
// a file G2 watches and a high floor covers, rated high before ADR 0027.
func TestEvaluateReplaysACommentOnlyEdit(t *testing.T) {
	r := testgit.New(t)
	r.Write(PolicyPath, replayPolicy)
	r.Write("internal/policy/defaults.yaml", "# Starting points until the backtest\n# calibrates them.\nversion: 1\n")
	r.Write("docs/adr/0023.md", "# ADR\n")
	base := r.Commit("base")
	r.Write("internal/policy/defaults.yaml", "# Starting points until calibration\n# on past PRs tunes them.\nversion: 1\n")
	r.Write("docs/adr/0023.md", "# ADR\n\nNew words.\n")
	head := r.Commit("head")

	v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: head, Rules: &content.Pack{}})
	if v.Risk != policy.RiskLow || !slices.Contains(v.Triggers, "G2.gate-governance") {
		t.Fatalf("verdict = %+v, want low with G2 still listed", v)
	}
	want := verdict.Reason{Rule: "G2.gate-governance", File: "internal/policy/defaults.yaml", Detail: `comment-only change, matches "internal/policy/defaults.yaml"`}
	if !slices.Contains(v.Reasons, want) {
		t.Fatalf("reasons = %+v, want %+v", v.Reasons, want)
	}

	// The same file with a value changed is high again.
	r.Write("internal/policy/defaults.yaml", "# Starting points until calibration\n# on past PRs tunes them.\nversion: 2\n")
	code := r.Commit("code")
	if v := Evaluate(context.Background(), Request{Repo: r.Dir, Base: base, Head: code, Rules: &content.Pack{}}); v.Risk != policy.RiskHigh {
		t.Fatalf("a value change = %s, want high", v.Risk)
	}
}

func TestMarkCommentOnly(t *testing.T) {
	r := testgit.New(t)
	r.Write("a.go", "package a\n\n// A is a.\nvar A = 1\n")
	r.Write("b.py", "x = 1  # one\n")
	r.Write("c.go", "package a\n")
	r.Write("run.sh", "# run\necho hi\n")
	// Sorted ahead of a.go, these can't be read on one side or the other,
	// and must not stop the rest being checked.
	big := "package a\n\n// " + strings.Repeat("x", content.MaxFileBytes) + "\n"
	r.Write("0-base-big.go", big)
	r.Write("0-head-big.go", "package a\n")
	base := r.Commit("base")
	r.Write("0-base-big.go", "package a\n\n// short\n")
	r.Write("0-head-big.go", big)
	r.Write("a.go", "package a\n\n// A is the letter a.\nvar A = 1\n")
	r.Write("b.py", "x = 1  # uno\n")
	r.Write("c.go", "package a\n\nvar C = 3\n")
	r.Write("run.sh", "# run it\necho hi\n")
	r.Git("add", "-A")
	r.Git("update-index", "--chmod=+x", "run.sh")
	r.Git("commit", "-q", "-m", "head")
	head := r.Git("rev-parse", "HEAD")

	cs := func(astGrep string) map[string]bool {
		t.Helper()
		gopts := changeset.Options{}
		set, err := changeset.FromGit(context.Background(), r.Dir, r.Git("rev-parse", base), r.Git("rev-parse", head), gopts)
		if err != nil {
			t.Fatal(err)
		}
		markCommentOnly(context.Background(), Request{Repo: r.Dir, AstGrep: astGrep}, set, gopts)
		out := map[string]bool{}
		for _, f := range set.Files {
			out[f.Path] = f.CommentOnly
		}
		return out
	}
	got := cs("")
	want := map[string]bool{"a.go": true, "b.py": true, "c.go": false, "run.sh": false, "0-base-big.go": false, "0-head-big.go": false}
	for p, w := range want {
		if got[p] != w {
			t.Errorf("%s: CommentOnly = %v, want %v (mode changes never count)", p, got[p], w)
		}
	}
	// Without ast-grep, only the Python file loses its finding.
	if got := cs("/nonexistent/ast-grep"); !got["a.go"] || got["b.py"] {
		t.Errorf("without ast-grep: %v", got)
	}
}

func TestEditedInPlace(t *testing.T) {
	hunk := []changeset.Hunk{{Added: []changeset.Line{{Line: 1, Text: "x"}}, Removed: []changeset.Line{{Line: 1, Text: "y"}}}}
	ok := changeset.File{Status: changeset.StatusModified, OldMode: changeset.ModeRegular, NewMode: changeset.ModeRegular, Hunks: hunk}
	if !editedInPlace(ok) || !slices.Equal(changedLines(ok), []string{"x", "y"}) {
		t.Fatalf("editedInPlace(%+v) = false or lines %q", ok, changedLines(ok))
	}
	exec := ok
	exec.OldMode, exec.NewMode = changeset.ModeExecutable, changeset.ModeExecutable
	if !editedInPlace(exec) {
		t.Error("an executable edited in place doesn't count")
	}
	for name, f := range map[string]changeset.File{
		"added":    {Status: changeset.StatusAdded, NewMode: changeset.ModeRegular, Hunks: hunk},
		"renamed":  {Status: changeset.StatusRenamed, OldMode: changeset.ModeRegular, NewMode: changeset.ModeRegular, Hunks: hunk},
		"mode":     {Status: changeset.StatusModified, OldMode: changeset.ModeRegular, NewMode: changeset.ModeExecutable, Hunks: hunk},
		"binary":   {Status: changeset.StatusModified, OldMode: changeset.ModeRegular, NewMode: changeset.ModeRegular, Binary: true, Hunks: hunk},
		"lfs":      {Status: changeset.StatusModified, OldMode: changeset.ModeRegular, NewMode: changeset.ModeRegular, LFS: true, Hunks: hunk},
		"symlink":  {Status: changeset.StatusModified, OldMode: changeset.ModeSymlink, NewMode: changeset.ModeSymlink, Hunks: hunk},
		"no hunks": {Status: changeset.StatusModified, OldMode: changeset.ModeRegular, NewMode: changeset.ModeRegular},
	} {
		if editedInPlace(f) {
			t.Errorf("%s counts as edited in place", name)
		}
	}
}

func TestMarkTests(t *testing.T) {
	r := testgit.New(t)
	r.Write("a/a_test.go", "package a\n")
	r.Write("a/gone_test.go", "package a\n")
	r.Write("a/x.go", "package a\n")
	base := r.Commit("base")
	r.Write("0_big_test.go", "package a\n\n// "+strings.Repeat("x", content.MaxFileBytes)+"\n")
	r.Write("a/a_test.go", "package a\n\nfunc TestA(t *testing.T) {}\n")
	r.Write("a/tagged_test.go", "//go:build integration\n\npackage a\n")
	r.Write("a/x.go", "package a\n\nvar X = 1\n")
	r.Write("web/a.test.ts", "test('a', () => {})\n")
	r.Git("rm", "-q", "a/gone_test.go")
	head := r.Commit("head")

	gopts := changeset.Options{}
	set, err := changeset.FromGit(context.Background(), r.Dir, base, head, gopts)
	if err != nil {
		t.Fatal(err)
	}
	markTests(context.Background(), Request{Repo: r.Dir}, set, gopts)
	got := map[string]bool{}
	for _, f := range set.Files {
		got[f.Path] = f.Test
	}
	want := map[string]bool{
		"0_big_test.go": false, "a/a_test.go": true, "a/gone_test.go": true,
		"a/tagged_test.go": false, "a/x.go": false, "web/a.test.ts": true,
	}
	for p, w := range want {
		if got[p] != w {
			t.Errorf("%s: Test = %v, want %v", p, got[p], w)
		}
	}
}
