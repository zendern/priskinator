package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/zendern/priskinator/internal/fixture"
	"github.com/zendern/priskinator/internal/fixture/changes"
	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/triggers"
	"github.com/zendern/priskinator/internal/verdict"
)

// TestsPath is where a repo keeps its policy fixtures (ADR 0010).
const TestsPath = ".priskinator/tests"

// PolicyTest names a policy and the fixtures to check it against. Everything
// is read from the working tree, so an author can test before committing.
type PolicyTest struct {
	// Repo is the path to the repository.
	Repo string
	// Dir is the fixture directory, or empty for TestsPath in Repo.
	Dir string
	// PolicyPath is the repo policy file, or empty for PolicyPath in Repo,
	// which may be missing. One named here must exist.
	PolicyPath string
	// OrgPolicyPath is the org baseline policy file, or empty for none.
	OrgPolicyPath string
}

// TestPolicy evaluates every fixture in t and returns how each did, in file
// name order. A fixture that sets its own policy uses that in place of the
// repo policy file. It is an error, not a pass, when there is nothing to test
// or a policy file is invalid (ADR 0031). Waivers don't apply, so a fixture
// gives the same result every day.
func TestPolicy(t PolicyTest) ([]fixture.Outcome, error) {
	org, err := readOrgPolicy(t.OrgPolicyPath)
	if err != nil {
		return nil, err
	}
	repo, err := workingPolicy(t)
	if err != nil {
		return nil, fmt.Errorf("repo policy: %w", err)
	}
	res, err := policy.Resolve(org, repo)
	if err != nil {
		return nil, err
	}
	if res.ConfigErr != nil {
		return nil, fmt.Errorf("repo policy: %w", res.ConfigErr)
	}

	dir := t.Dir
	if dir == "" {
		dir = filepath.Join(t.Repo, TestsPath)
	}
	fixtures, err := fixture.Load(dir)
	if err != nil {
		return nil, err
	}
	if len(fixtures) == 0 {
		return nil, fmt.Errorf("no fixtures in %s", dir)
	}
	out := make([]fixture.Outcome, 0, len(fixtures))
	for _, f := range fixtures {
		use := res
		if f.Policy != nil {
			// Resolve fails only on the org baseline, which has already been
			// resolved once; a nil result would fail the evaluation closed.
			use, _ = policy.Resolve(org, f.PolicyYAML())
		}
		v := verdict.Evaluate(verdict.Input{Policy: use, ChangeSet: changes.Build(f.Change), Content: fixtureContent(f.Content)})
		out = append(out, fixture.Outcome{Name: f.Name, Path: f.Path, Problems: fixture.Compare(f.Expect, fixtureResult(v))})
	}
	return out, nil
}

// workingPolicy reads the repo policy file t names, or nil when t names none
// and the default one does not exist.
func workingPolicy(t PolicyTest) ([]byte, error) {
	if t.PolicyPath != "" {
		return readPolicyFile(t.PolicyPath)
	}
	data, err := readPolicyFile(filepath.Join(t.Repo, PolicyPath))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

// fixtureContent is the content rules' result a fixture gives as data, so
// fixtures need no ast-grep (ADR 0026).
func fixtureContent(c fixture.Content) verdict.Content {
	out := verdict.Content{Covered: c.Covered}
	for _, f := range c.Findings {
		out.Findings = append(out.Findings, triggers.Finding{Rule: f.Rule, Path: f.Path, Line: f.Line, Detail: f.Detail})
	}
	return out
}

// fixtureResult is the part of v that fixtures assert on.
func fixtureResult(v verdict.Verdict) fixture.Result {
	r := fixture.Result{
		Risk:        string(v.Risk),
		HumanReview: v.HumanReview,
		Triggers:    v.Triggers,
		Reviewers:   v.RequiredReviewers,
		Points:      map[string]int{},
	}
	if v.Score != nil {
		for _, f := range v.Score.Factors {
			if f.Measured {
				r.Points[f.Name] = f.Points
			}
		}
	}
	return r
}
