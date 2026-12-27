package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zendern/priskinator/internal/calibration"
	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/content"
	"github.com/zendern/priskinator/internal/testgit"
	"github.com/zendern/priskinator/internal/verdict"
)

func utc(day int) time.Time { return time.Date(2026, 5, day, 12, 0, 0, 0, time.UTC) }

func on(day int) string { return utc(day).Format(time.RFC3339) }

// history builds a mainline with every way a commit gets there.
func history(t *testing.T) (r *testgit.Repo, commits map[string]string) {
	t.Helper()
	r = testgit.New(t)
	commits = map[string]string{}
	r.At(on(1))
	r.Write("README.md", "one\n")
	commits["before"] = r.Commit("docs: before the period (#1)")
	r.At(on(2))
	r.Write("README.md", "two\n")
	commits["squash"] = r.Commit("docs: squashed (#2)")
	r.At(on(3))
	r.Write("README.md", "three\n")
	commits["direct"] = r.Commit("docs: pushed straight to main, see #3")
	r.Git("checkout", "-q", "-b", "topic")
	r.At(on(4))
	r.Write(".github/workflows/ci.yml", "on: push\n")
	r.Commit("ci: on the topic branch")
	r.Git("checkout", "-q", "main")
	r.At(on(5))
	r.Git("merge", "-q", "--no-ff", "-m", "Merge pull request #4 from zendern/topic", "topic")
	commits["merge"] = r.Git("rev-parse", "HEAD")
	r.At(on(6))
	r.Write("README.md", "six\n")
	commits["after"] = r.Commit("docs: at the end of the period (#5)")
	return r, commits
}

func numbers(prs []calibration.PR) []int {
	var out []int
	for _, p := range prs {
		out = append(out, p.Number)
	}
	return out
}

func TestSimulate(t *testing.T) {
	r, commits := history(t)
	sim, err := Simulate(context.Background(), SimulateRequest{Repo: r.Dir, Since: utc(2), Until: utc(6), ToolVersion: "v9"})
	if err != nil {
		t.Fatal(err)
	}
	if !sim.Since.Equal(utc(2)) || !sim.Until.Equal(utc(6)) || sim.Skipped != 1 {
		t.Errorf("period %s to %s with %d skipped, want the one asked for and the direct push skipped", sim.Since, sim.Until, sim.Skipped)
	}
	if !slices.Equal(numbers(sim.PRs), []int{2, 4}) {
		t.Fatalf("scored %v, want 2 then 4", numbers(sim.PRs))
	}
	docs, ci := sim.PRs[0], sim.PRs[1]
	if docs.Title != "docs: squashed (#2)" || docs.Commit != commits["squash"] || !docs.MergedAt.Equal(utc(2)) {
		t.Errorf("squashed pull request = %+v", docs)
	}
	if in := docs.Verdict.Inputs; in.Base != commits["before"] || in.Head != commits["squash"] || in.ToolVersion != "v9" {
		t.Errorf("squashed pull request inputs = %+v", in)
	}
	if docs.Verdict.Risk != "low" || docs.Verdict.Evaluation != verdict.EvaluationOK {
		t.Errorf("squashed pull request verdict = %+v, want low", docs.Verdict)
	}
	// The whole topic branch, against main as it was before the merge.
	if in := ci.Verdict.Inputs; in.Base != commits["direct"] || in.Head != commits["merge"] {
		t.Errorf("merged pull request inputs = %+v", in)
	}
	if !slices.ContainsFunc(ci.Verdict.Triggers, func(id string) bool { return strings.HasPrefix(id, "G1.") }) {
		t.Errorf("merged pull request triggers = %v, want the CI one", ci.Verdict.Triggers)
	}
}

func TestSimulateUsesTheGivenGitleaks(t *testing.T) {
	r, _ := history(t)
	sim, err := Simulate(context.Background(), SimulateRequest{Repo: r.Dir, Since: utc(2), Until: utc(3), Gitleaks: "/nonexistent/gitleaks"})
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%+v", sim.PRs); !strings.Contains(got, "find gitleaks") {
		t.Errorf("scored %s, want the given gitleaks looked for", got)
	}
}

func TestSimulateBranch(t *testing.T) {
	r, _ := history(t)
	r.Git("branch", "release", "HEAD~2")
	sim, err := Simulate(context.Background(), SimulateRequest{Repo: r.Dir, Branch: "release", Since: utc(1), Until: utc(30)})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(numbers(sim.PRs), []int{1, 2}) {
		t.Errorf("scored %v, want 1 and 2", numbers(sim.PRs))
	}
}

func TestSimulateWithAnotherPolicy(t *testing.T) {
	r, _ := history(t)
	dir := t.TempDir()
	file := func(name, content string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	strict := file("strict.yaml", "version: 1\nscoring:\n  floors:\n    - {paths: [\"**/*.md\"], risk: high}\n")
	req := SimulateRequest{Repo: r.Dir, Since: utc(2), Until: utc(3)}

	req.PolicyPath = strict
	sim, err := Simulate(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	v := sim.PRs[0].Verdict
	if v.Risk != "high" || v.Inputs.RepoPolicySHA256 == "" || v.Inputs.OrgPolicySHA256 != "" {
		t.Errorf("with a policy: %+v, want high from it", v)
	}

	req.PolicyPath, req.OrgPolicyPath = "", strict
	if sim, err = Simulate(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	v = sim.PRs[0].Verdict
	if v.Risk != "high" || v.Inputs.RepoPolicySHA256 != "" || v.Inputs.OrgPolicySHA256 == "" {
		t.Errorf("with an org policy: %+v, want high from it", v)
	}

	bad := file("bad.yaml", "version: 1\nnope: true\n")
	for name, tc := range map[string]struct{ policy, org, want string }{
		"missing policy":     {filepath.Join(dir, "none"), "", "policy: open"},
		"invalid policy":     {bad, "", "policy " + bad},
		"missing org policy": {"", filepath.Join(dir, "none"), "org baseline: open"},
		"invalid org policy": {"", bad, "nope"},
	} {
		req.PolicyPath, req.OrgPolicyPath = tc.policy, tc.org
		if _, err := Simulate(context.Background(), req); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want %q", name, err, tc.want)
		}
	}
}

func TestSimulateErrors(t *testing.T) {
	r, _ := history(t)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for name, tc := range map[string]struct {
		ctx  context.Context
		req  SimulateRequest
		want string
	}{
		"empty period":   {context.Background(), SimulateRequest{Repo: r.Dir, Since: utc(2), Until: utc(2)}, "not before its end"},
		"unknown branch": {context.Background(), SimulateRequest{Repo: r.Dir, Branch: "nope", Since: utc(1), Until: utc(2)}, "resolve nope"},
		"no git":         {context.Background(), SimulateRequest{Repo: r.Dir, Git: "/no/such/git", Since: utc(1), Until: utc(2)}, "no such file"},
		"cancelled":      {cancelled, SimulateRequest{Repo: r.Dir, Since: utc(1), Until: utc(2)}, "context canceled"},
	} {
		if _, err := Simulate(tc.ctx, tc.req); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want %q", name, err, tc.want)
		}
	}
}

// A run stopped part way must not pass off the verdicts it cut short as results.
func TestSimulateStoppedPartWay(t *testing.T) {
	r, _ := history(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	real := defaultRules
	t.Cleanup(func() { defaultRules = real })
	defaultRules = func() (content.Pack, error) {
		cancel()
		return real()
	}
	if _, err := Simulate(ctx, SimulateRequest{Repo: r.Dir, Since: utc(1), Until: utc(30)}); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want canceled", err)
	}
}

func TestSimulateSkipsACommitWithNoParent(t *testing.T) {
	sim := calibration.Simulation{Since: utc(1), Until: utc(30)}
	requests, _ := selectPRs(&sim, []changeset.MainlineCommit{{SHA: "a", Committed: utc(2), Subject: "shallow (#7)"}})
	if len(requests) != 0 || len(sim.PRs) != 0 || sim.Skipped != 1 {
		t.Errorf("got %d requests, %+v", len(requests), sim)
	}
}

func TestPullNumber(t *testing.T) {
	for _, tc := range []struct {
		subject string
		merge   bool
		want    int
	}{
		{"feat: x (#12)", false, 12},
		{"feat: x (#12)", true, 12},
		{"backport: x (#12) (#34)", false, 34},
		{`Revert "feat: x (#12)" (#34)`, false, 34},
		{`Revert "feat: x (#12)"`, false, 0},
		{"feat: x (#12) again", false, 0},
		{"feat: x, see #12", false, 0},
		{"feat: x (#1234567890)", false, 0},
		{"Merge pull request #12 from a/b", true, 12},
		// Anyone can write that subject on an ordinary commit.
		{"Merge pull request #12 from a/b", false, 0},
		{"Merge branch 'main' into x", true, 0},
	} {
		got, ok := pullNumber(changeset.MainlineCommit{Subject: tc.subject, Merge: tc.merge})
		if got != tc.want || ok != (tc.want != 0) {
			t.Errorf("pullNumber(%q, merge %v) = %d, %v, want %d", tc.subject, tc.merge, got, ok, tc.want)
		}
	}
}
