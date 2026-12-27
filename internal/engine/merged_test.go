package engine

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/calibration"
	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/testgit"
)

// rebased is a branch where #1 was rebased as two commits, the second fixing
// the first, #2 was squashed, #3 was rebased as one commit that fixes #1, and
// one commit was pushed directly.
func rebased(t *testing.T) (r *testgit.Repo, merged MergedPulls, commits map[string]string) {
	t.Helper()
	r = testgit.New(t)
	commits = map[string]string{"root": r.Git("rev-parse", "HEAD")}
	step := func(day int, name, content, subject string) {
		t.Helper()
		r.At(on(day))
		r.Write("a.go", content)
		commits[name] = r.Commit(subject)
	}
	r.Git("checkout", "-q", "-b", "topic")
	step(1, "own1", "package a\n\nvar x = 1\nvar y = 1\n", "feat: a")
	step(2, "own2", "package a\n\nvar x = 1\nvar y = 2\n", "fix: y")
	r.Git("checkout", "-q", "main")
	r.At(on(3))
	r.Git("commit", "-q", "--allow-empty", "-m", "chore: pushed")
	commits["pushed"] = r.Git("rev-parse", "HEAD")
	r.At(on(4))
	r.Git("cherry-pick", "topic~1", "topic")
	commits["rebased2"], commits["rebased1"] = r.Git("rev-parse", "HEAD"), r.Git("rev-parse", "HEAD~1")
	step(5, "squashed", "package a\n\nvar x = 1\nvar y = 2\nvar z = 3\n", "feat: z (#2)")
	step(6, "single", "package a\n\nvar x = 9\nvar y = 2\nvar z = 3\n", "fix: x")
	merged = MergedPulls{
		List: []MergedPull{
			{Number: 1, Title: "Add a", Commit: commits["rebased2"], MergedAt: utc(4)},
			{Number: 2, Title: "Add z", Commit: commits["squashed"], MergedAt: utc(5)},
			{Number: 3, Title: "Fix x", Commit: commits["single"], MergedAt: utc(6)},
			{Number: 4, Title: "Elsewhere", Commit: strings.Repeat("e", 40), MergedAt: utc(6)},
		},
		Commits: func(_ context.Context, number int) ([]PullCommit, error) {
			switch number {
			case 1:
				return []PullCommit{{utc(1), "feat: a"}, {utc(2), "fix: y\n\nWhy"}}, nil
			case 3:
				return []PullCommit{{utc(6), "fix: x"}}, nil
			}
			t.Errorf("asked for the commits of #%d, whose commit names it", number)
			return nil, nil
		},
	}
	return r, merged, commits
}

func TestSimulateMergedPulls(t *testing.T) {
	r, merged, commits := rebased(t)
	sim, err := Simulate(context.Background(), SimulateRequest{Repo: r.Dir, Since: utc(3), Until: utc(7), Merged: &merged})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(numbers(sim.PRs), []int{1, 2, 3}) || sim.Skipped != 1 || sim.Missing != 1 {
		t.Fatalf("scored %v with %d skipped and %d missing, want 1 to 3, the direct push and #4", numbers(sim.PRs), sim.Skipped, sim.Missing)
	}
	for i, base := range []string{"pushed", "rebased2", "squashed"} {
		if got := sim.PRs[i].Verdict.Inputs.Base; got != commits[base] {
			t.Errorf("#%d scored from %s, want %s", i+1, got, commits[base])
		}
	}
	first := sim.PRs[0]
	if first.Title != "Add a" || first.Commit != commits["rebased2"] || !first.MergedAt.Equal(utc(4)) || first.Verdict.Inputs.Head != first.Commit {
		t.Errorf("rebased pull request = %+v", first)
	}
	// #3 changed a line of its first commit. Its own second commit doesn't count.
	if by := first.FixedBy; by == nil || by.Number != 3 || by.Commit != commits["single"] {
		t.Errorf("#1 fixed by %+v, want #3", by)
	}
}

func TestSimulateIgnoresAPullRequestFixingItself(t *testing.T) {
	r, merged, _ := rebased(t)
	merged.List = merged.List[:1]
	sim, err := Simulate(context.Background(), SimulateRequest{Repo: r.Dir, Branch: "main~2", Since: utc(3), Until: utc(7), Merged: &merged})
	if err != nil {
		t.Fatal(err)
	}
	if by := sim.PRs[0].FixedBy; by != nil {
		t.Errorf("#1 fixed by %+v, its own commit", by)
	}
}

func TestSimulateNoMergedPulls(t *testing.T) {
	r, _, _ := rebased(t)
	sim, err := Simulate(context.Background(), SimulateRequest{Repo: r.Dir, Since: utc(4), Until: utc(6), Merged: &MergedPulls{}})
	// The two rebased commits and the squashed one: the list decides, not the subject.
	if err != nil || len(sim.PRs) != 0 || sim.Skipped != 3 {
		t.Errorf("got %+v, %v, want nothing scored and 3 skipped", sim, err)
	}
}

func TestSimulateMergedPullsError(t *testing.T) {
	r, merged, _ := rebased(t)
	broken := errors.New("no route")
	merged.Commits = func(context.Context, int) ([]PullCommit, error) { return nil, broken }
	_, err := Simulate(context.Background(), SimulateRequest{Repo: r.Dir, Since: utc(3), Until: utc(7), Merged: &merged})
	if !errors.Is(err, broken) || !strings.Contains(err.Error(), "commits of pull request #1") {
		t.Errorf("error = %v, want it for #1", err)
	}
}

func TestLanded(t *testing.T) {
	commit := func(sha string, day int, subject string) changeset.MainlineCommit {
		return changeset.MainlineCommit{SHA: sha, Authored: utc(day), Subject: subject}
	}
	line := []changeset.MainlineCommit{commit("c", 3, "three"), commit("b", 2, "two  words"), commit("a", 1, "one")}
	merge := slices.Clone(line)
	merge[0].Merge = true
	one, two, three := PullCommit{utc(1), "one"}, PullCommit{utc(2), "\r\ntwo\r\nwords\r\n\r\nbody"}, PullCommit{utc(3), "three\n"}
	for name, tc := range map[string]struct {
		history []changeset.MainlineCommit
		last    string
		own     []PullCommit
		want    int
	}{
		"rebased":                           {line, "c", []PullCommit{one, two, three}, 3},
		"in another order":                  {line, "c", []PullCommit{three, one, two}, 3},
		"started before":                    {line, "c", []PullCommit{two, three}, 2},
		"a commit dropped as empty":         {line, "c", []PullCommit{one, {utc(2), "empty"}, two, three}, 3},
		"stops at the first that is not":    {line, "c", []PullCommit{one, three}, 1},
		"stops at another one's last":       {line, "b", []PullCommit{one, two, three}, 1},
		"squashed under another title":      {line, "c", []PullCommit{one, two}, 1},
		"same subject, other time":          {line, "c", []PullCommit{{utc(4), "three"}, two}, 1},
		"merge commit":                      {merge, "c", []PullCommit{one, two, three}, 1},
		"more commits than the forge lists": {line, "c", nil, 0},
	} {
		list := func(context.Context, int) ([]PullCommit, error) { return tc.own, nil }
		got, err := landed(context.Background(), MergedPull{Number: 1}, tc.history, map[string]bool{tc.last: true}, list)
		if err != nil || len(got) != tc.want {
			t.Errorf("%s: %d commits, %v, want %d", name, len(got), err, tc.want)
		}
	}
}

func TestSelectMergedLeavesOutWhatItCannotCompare(t *testing.T) {
	sim := calibration.Simulation{Since: utc(1), Until: utc(30)}
	history := []changeset.MainlineCommit{
		{SHA: "b", Parent: "a", Committed: utc(3), Subject: "feat: huge"},
		{SHA: "a", Committed: utc(2), Subject: "shallow (#7)"},
	}
	requests, owner, err := selectMerged(context.Background(), &sim, history, MergedPulls{
		List:    []MergedPull{{Number: 7, Commit: "a"}, {Number: 8, Commit: "b"}},
		Commits: func(context.Context, int) ([]PullCommit, error) { return nil, nil },
	})
	if err != nil || len(requests) != 0 || len(owner) != 0 || len(sim.PRs) != 0 || sim.Missing != 2 || sim.Skipped != 2 {
		t.Errorf("got %d requests, %v, %+v, want both left out", len(requests), err, sim)
	}
}

// A commit that reverts part of a rebased pull request reverts it. One of its
// own commits doesn't, and neither names a number.
func TestMarkRevertedRebased(t *testing.T) {
	first, second := strings.Repeat("a", 40), strings.Repeat("b", 40)
	history := []changeset.MainlineCommit{
		{SHA: "c", Subject: "Roll back", Body: "This reverts commit " + first + ".", Committed: utc(5)},
		{SHA: second, Subject: "Undo", Body: "This reverts commit " + first + ".", Committed: utc(4)},
		{SHA: first, Subject: "feat: x", Committed: utc(4)},
	}
	prs := []calibration.PR{{Number: 1, Commit: second}, {Number: 2, Commit: "c"}}
	markReverted(prs, history, owners{first: 0, second: 0, "c": 1})
	if by := prs[0].RevertedBy; by == nil || by.Commit != "c" || by.Number != 2 {
		t.Errorf("#1 reverted by %+v, want #2", by)
	}
}
