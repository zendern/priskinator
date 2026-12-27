package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/calibration"
	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/testgit"
)

func TestMarkReverted(t *testing.T) {
	sha := strings.Repeat("a", 40)
	target := changeset.MainlineCommit{SHA: sha, Subject: "feat: x (#1)", Committed: utc(1)}
	for name, tc := range map[string]struct {
		commit changeset.MainlineCommit
		want   bool
	}{
		"git revert": {changeset.MainlineCommit{Subject: `Revert "feat: x"`, Body: "This reverts commit " + sha + ".\n"}, true},
		"git revert of several": {changeset.MainlineCommit{
			Subject: "Roll back", Body: "This reverts commit " + strings.Repeat("b", 40) + ".\nThis reverts commit " + sha + ".\n",
		}, true},
		"GitHub body":                {changeset.MainlineCommit{Subject: "Roll back (#2)", Body: "Because.\n\nReverts zendern/priskinator#1\n"}, true},
		"GitHub body, short":         {changeset.MainlineCommit{Subject: "Roll back (#2)", Body: "Reverts #1"}, true},
		"GitHub body, several":       {changeset.MainlineCommit{Subject: "Roll back (#4)", Body: "Reverts #3\nReverts #1\n"}, true},
		"GitHub title":               {changeset.MainlineCommit{Subject: `Revert "feat: x (#1)" (#2)`}, true},
		"GitHub branch":              {changeset.MainlineCommit{Subject: "Merge pull request #2 from zendern/revert-1-x", Merge: true}, true},
		"branch name, not a merge":   {changeset.MainlineCommit{Subject: "Merge pull request #2 from zendern/revert-1-x"}, false},
		"revert of the revert":       {changeset.MainlineCommit{Subject: `Revert "Revert "feat: x (#1)" (#2)" (#3)`}, false},
		"revert of another":          {changeset.MainlineCommit{Subject: `Revert "feat: y (#11)" (#12)`, Body: "Reverts #11"}, false},
		"mentions it":                {changeset.MainlineCommit{Subject: "fix: follow up on #1 (#2)", Body: "This is not what Reverts #1 means"}, false},
		"reverts an unknown commit":  {changeset.MainlineCommit{Subject: "Roll back", Body: "This reverts commit " + strings.Repeat("c", 40)}, false},
		"commit ID with extra digit": {changeset.MainlineCommit{Subject: "Roll back", Body: "This reverts commit " + sha + "a"}, false},
	} {
		tc.commit.SHA, tc.commit.Committed = "later", utc(3)
		prs := []calibration.PR{{Number: 1, Commit: sha}}
		markReverted(prs, []changeset.MainlineCommit{tc.commit, target}, owners{sha: 0})
		if got := prs[0].RevertedBy != nil; got != tc.want {
			t.Errorf("%s: reverted = %v, want %v", name, got, tc.want)
		}
		// Nothing can revert a pull request before it is merged.
		prs[0].RevertedBy = nil
		markReverted(prs, []changeset.MainlineCommit{target, tc.commit}, owners{sha: 0})
		if prs[0].RevertedBy != nil {
			t.Errorf("%s: reverted by an earlier commit", name)
		}
	}
}

func TestMarkRevertedKeepsTheFirst(t *testing.T) {
	prs := []calibration.PR{{Number: 1, Commit: "a"}, {Number: 5, Commit: "b"}}
	markReverted(prs, []changeset.MainlineCommit{
		{SHA: "e", Subject: `Revert "x (#1)" (#9)`, Body: "Reverts #5", Committed: utc(5)},
		{SHA: "d", Subject: `Revert "x (#1)"`, Committed: utc(4)},
		{SHA: "b", Subject: "y (#5)"},
		{SHA: "a", Subject: "x (#1)"},
	}, owners{"a": 0, "b": 1})
	if got, want := *prs[0].RevertedBy, (calibration.Followup{Commit: "d", At: utc(4)}); got != want {
		t.Errorf("#1 reverted by %+v, want %+v", got, want)
	}
	if got, want := *prs[1].RevertedBy, (calibration.Followup{Commit: "e", Number: 9, At: utc(5)}); got != want {
		t.Errorf("#5 reverted by %+v, want %+v", got, want)
	}
}

// A revert counts even when it lands after the period.
func TestSimulateMarksLaterReverts(t *testing.T) {
	r := testgit.New(t)
	r.At(on(1))
	r.Write("a.go", "package a\n")
	r.Commit("feat: a (#1)")
	r.At(on(9))
	r.Git("revert", "--no-edit", "HEAD")
	sim, err := Simulate(context.Background(), SimulateRequest{Repo: r.Dir, Since: utc(1), Until: utc(2)})
	if err != nil {
		t.Fatal(err)
	}
	by := sim.PRs[0].RevertedBy
	if by == nil || by.Commit != r.Git("rev-parse", "HEAD") || !by.At.Equal(utc(9)) {
		t.Errorf("reverted by %+v, want the last commit", by)
	}
}
