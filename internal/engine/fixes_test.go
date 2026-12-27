package engine

import (
	"context"
	"testing"
	"time"

	"github.com/zendern/priskinator/internal/calibration"
	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/testgit"
)

// simulateAll scores every pull request in r.
func simulateAll(t *testing.T, r *testgit.Repo) map[int]calibration.PR {
	t.Helper()
	sim, err := Simulate(context.Background(), SimulateRequest{Repo: r.Dir, Since: utc(1), Until: utc(100)})
	if err != nil {
		t.Fatal(err)
	}
	if sim.UntracedFixes != 0 {
		t.Errorf("%d fixes were not traced", sim.UntracedFixes)
	}
	out := map[int]calibration.PR{}
	for _, pr := range sim.PRs {
		out[pr.Number] = pr
	}
	return out
}

func fixedBy(pr calibration.PR) int {
	if pr.FixedBy == nil {
		return 0
	}
	return pr.FixedBy.Number
}

func TestSimulateMarksFixes(t *testing.T) {
	r := testgit.New(t)
	step := func(day int, subject string, files map[string]string) {
		t.Helper()
		r.At(on(day))
		for path, content := range files {
			r.Write(path, content)
		}
		r.Commit(subject)
	}
	step(1, "feat: a and b (#1)", map[string]string{"a.go": "package a\n\nvar one = 1\nvar two = 2\n", "b.go": "package b\n", "a_test.go": "package a\n", "doc.md": "doc\n"})
	step(2, "feat: three (#2)", map[string]string{"a.go": "package a\n\nvar one = 1\nvar two = 2\nvar three = 3\n"})
	step(3, "feat: rewrite two (#3)", map[string]string{"a.go": "package a\n\nvar one = 1\nvar two = 22\nvar three = 3\n"})
	// Not code, only a test, and only new lines: none of these blame #1.
	step(4, "fix: typo (#4)", map[string]string{"doc.md": "docs\n"})
	step(5, "fix: flaky test (#5)", map[string]string{"a_test.go": "package a_test\n"})
	step(6, "fix: missing value (#6)", map[string]string{"a.go": "package a\n\nvar one = 1\nvar two = 22\nvar three = 3\nvar four = 4\n"})
	step(7, "refactor: three (#7)", map[string]string{"a.go": "package a\n\nvar one = 1\nvar two = 22\nvar three = 33\nvar four = 4\n"})
	step(8, "Fix two (#8)", map[string]string{"a.go": "package a\n\nvar one = 1\nvar two = 2\nvar three = 33\nvar four = 4\n"})
	step(9, "fix: two and four (#9)", map[string]string{"a.go": "package a\n\nvar one = 1\nvar two = 20\nvar three = 33\nvar four = 44\n"})

	got := simulateAll(t, r)
	for number, want := range map[int]int{
		1: 0, 2: 0,
		3: 8, // #8 changed the line #3 had last written.
		6: 9,
		7: 0,
		8: 9, // A fix can need a fix.
		9: 0,
	} {
		if by := fixedBy(got[number]); by != want {
			t.Errorf("#%d fixed by #%d, want #%d", number, by, want)
		}
	}
	if by := got[3].FixedBy; by == nil || !by.At.Equal(utc(8)) || by.Commit != got[8].Commit {
		t.Errorf("#3 fixed by %+v, want the commit of #8", by)
	}
}

func TestSimulateKeepsTheFirstFix(t *testing.T) {
	r := testgit.New(t)
	for i, s := range []struct{ subject, content string }{
		{"feat: a (#1)", "package a\n\nvar x = 1\nvar y = 1\n"},
		{"fix: x (#2)", "package a\n\nvar x = 2\nvar y = 1\n"},
		{"fix: y (#3)", "package a\n\nvar x = 2\nvar y = 2\n"},
	} {
		r.At(on(i + 1))
		r.Write("a.go", s.content)
		r.Commit(s.subject)
	}
	if by := fixedBy(simulateAll(t, r)[1]); by != 2 {
		t.Errorf("#1 fixed by #%d, want #2, the first", by)
	}
}

func TestSimulateFixWindow(t *testing.T) {
	for day, want := range map[int]int{31: 3, 32: 0} {
		r := testgit.New(t)
		r.At(on(1))
		r.Write("old.go", "package a\n\nvar x = 1\n")
		r.Commit("feat: a (#1)")
		r.At(on(20))
		r.Commit("chore: nothing (#2)")
		r.At(utc(day).Format(time.RFC3339))
		// Traced through the rename, to the path #1 wrote.
		r.Git("mv", "old.go", "new.go")
		r.Write("new.go", "package a\n\nvar x = 2\n")
		r.Commit("fix: x (#3)")
		if by := fixedBy(simulateAll(t, r)[1]); by != want {
			t.Errorf("fix %d days after the merge: fixed by #%d, want #%d", day-1, by, want)
		}
	}
}

func TestIsFix(t *testing.T) {
	for title, want := range map[string]bool{
		"fix: x": true, "fix(cli)!: x": true, "Fixes a crash": true, "Fixed it": true, "hotfix for x": true, "Bugfix": true,
		"handle the regression in x": true, "Bug 123": true, "fix: revert x": true,
		"feat: prefix the names": false, "chore: fixture update": false, "debug output": false, "feat: x": false,
		`Revert "fix: x"`: false, "revert: fix x": false,
	} {
		if got := isFix(title); got != want {
			t.Errorf("isFix(%q) = %v, want %v", title, got, want)
		}
	}
}

func TestTitle(t *testing.T) {
	const merge = "Merge pull request #1 from a/fix-x"
	for _, tc := range []struct {
		c    changeset.MainlineCommit
		want string
	}{
		{changeset.MainlineCommit{Subject: "feat: x (#1)", Body: "Details\n"}, "feat: x (#1)"},
		{changeset.MainlineCommit{Subject: "feat: x (#1)", Body: "Details\n", Merge: true}, "feat: x (#1)"},
		{changeset.MainlineCommit{Subject: merge, Body: "\nAdd x\n\nMore\n", Merge: true}, "Add x"},
		{changeset.MainlineCommit{Subject: merge, Body: "Add x"}, merge},
		{changeset.MainlineCommit{Subject: merge, Merge: true}, merge},
	} {
		if got := title(tc.c); got != tc.want {
			t.Errorf("title(%+v) = %q, want %q", tc.c, got, tc.want)
		}
	}
}

func TestMarkFixedCountsWhatItCannotTrace(t *testing.T) {
	r := testgit.New(t)
	root := r.Git("rev-parse", "HEAD")
	r.Write("a.go", "package a\n")
	first := r.Commit("feat: a (#1)")
	r.Write("a.go", "package b\n")
	second := r.Commit("fix: a (#2)")
	history := []changeset.MainlineCommit{
		{SHA: second, Parent: first, Subject: "fix: a (#2)", Committed: utc(2)},
		{SHA: first, Parent: root, Subject: "feat: a (#1)", Committed: utc(1)},
		{SHA: root, Subject: "fix: a root commit has nothing to trace", Committed: utc(1)},
	}
	for name, tc := range map[string]struct {
		breakIt func(h []changeset.MainlineCommit)
		want    int
	}{
		"traced":       {func([]changeset.MainlineCommit) {}, 0},
		"unread diff":  {func(h []changeset.MainlineCommit) { h[0].SHA = "gone" }, 1},
		"unread blame": {func(h []changeset.MainlineCommit) { h[2].SHA = "gone" }, 1},
	} {
		h := append([]changeset.MainlineCommit(nil), history...)
		tc.breakIt(h)
		sim := calibration.Simulation{PRs: []calibration.PR{{Number: 1, Commit: first}}}
		markFixed(context.Background(), r.Dir, &sim, h, owners{first: 0}, changeset.Options{})
		if sim.UntracedFixes != tc.want || (sim.PRs[0].FixedBy != nil) != (tc.want == 0) {
			t.Errorf("%s: %d untraced, fixed by %+v", name, sim.UntracedFixes, sim.PRs[0].FixedBy)
		}
	}
}

// One change that isn't a fix, can't be traced, or isn't code must not hide the
// ones after it.
func TestMarkFixedLooksPastWhatItSkips(t *testing.T) {
	r := testgit.New(t)
	root := r.Git("rev-parse", "HEAD")
	r.Write("b.go", "package a\n")
	first := r.Commit("feat: b (#1)")
	r.Write("a.go", "package a\n")
	r.Write("b.go", "package b\n")
	second := r.Commit("fix: b (#2)")
	sim := calibration.Simulation{PRs: []calibration.PR{{Number: 1, Commit: first}}}
	markFixed(context.Background(), r.Dir, &sim, []changeset.MainlineCommit{
		{SHA: "newest", Parent: "gone", Subject: "chore: c (#4)", Committed: utc(4)},
		{SHA: "gone", Parent: second, Subject: "fix: c (#3)", Committed: utc(3)},
		{SHA: second, Parent: first, Subject: "fix: b (#2)", Committed: utc(2)},
		{SHA: first, Parent: root, Subject: "feat: b (#1)", Committed: utc(1)},
		{SHA: root, Committed: utc(1)},
	}, owners{first: 0}, changeset.Options{})
	if by := fixedBy(sim.PRs[0]); by != 2 || sim.UntracedFixes != 1 {
		t.Errorf("fixed by #%d with %d untraced, want #2 and 1", by, sim.UntracedFixes)
	}
}
