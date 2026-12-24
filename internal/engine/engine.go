package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/scoring"
	"github.com/zendern/priskinator/internal/verdict"
)

// Paths Evaluate reads from the base and head commits.
const (
	PolicyPath     = ".priskinator/policy.yaml"
	AttributesPath = ".gitattributes"
)

// Request names the change to evaluate and where its inputs are.
type Request struct {
	// Repo is the path to the git repository.
	Repo string
	// Base and Head are the revisions to compare. The base commit's policy
	// and .gitattributes apply; the head's policy is read only to call out
	// loosenings.
	Base, Head string
	// OrgPolicyPath is the org baseline policy file, or empty for none.
	OrgPolicyPath string
	// Git is the git binary to run; empty means git on PATH.
	Git string
}

// Evaluate evaluates the change in req and returns its verdict. It always
// returns one: any error fails the evaluation closed, as verdict.Failed with
// the error's message (ADR 0003).
func Evaluate(ctx context.Context, req Request) verdict.Verdict {
	v, err := evaluate(ctx, req)
	if err != nil {
		return verdict.Failed(err)
	}
	return v
}

// evaluate reads everything one evaluation needs from the repository and
// returns its verdict, or the first error.
func evaluate(ctx context.Context, req Request) (verdict.Verdict, error) {
	gopts := changeset.Options{Git: req.Git}
	base, err := changeset.ResolveCommit(ctx, req.Repo, req.Base, gopts)
	if err != nil {
		return verdict.Verdict{}, err
	}
	head, err := changeset.ResolveCommit(ctx, req.Repo, req.Head, gopts)
	if err != nil {
		return verdict.Verdict{}, err
	}
	org, err := readOrgPolicy(req.OrgPolicyPath)
	if err != nil {
		return verdict.Verdict{}, err
	}
	cs, err := changeset.FromGit(ctx, req.Repo, base, head, gopts)
	if err != nil {
		return verdict.Verdict{}, err
	}
	read := func(commit, path string) ([]byte, error) {
		data, _, err := changeset.ReadFile(ctx, req.Repo, commit, path, policy.MaxPolicyBytes, gopts)
		return data, err
	}
	basePolicy, err := read(base, PolicyPath)
	if err != nil {
		return verdict.Verdict{}, err
	}
	res, err := policy.Resolve(org, basePolicy)
	if err != nil {
		return verdict.Verdict{}, err
	}
	attrs, err := read(base, AttributesPath)
	if err != nil {
		return verdict.Verdict{}, err
	}
	proposed, err := proposedWeakenings(org, basePolicy, func() ([]byte, error) { return read(head, PolicyPath) })
	if err != nil {
		return verdict.Verdict{}, err
	}
	return verdict.Evaluate(verdict.Input{
		Policy:    res,
		ChangeSet: *cs,
		Generated: scoring.ParseAttributes(attrs),
		Proposed:  proposed,
	}), nil
}

// proposedWeakenings returns the weakenings in the head's repo policy when the
// change edits it, so the verdict can call out each loosening before it takes
// effect (ADR 0010).
func proposedWeakenings(org, basePolicy []byte, readHead func() ([]byte, error)) ([]policy.Weakening, error) {
	headPolicy, err := readHead()
	if err != nil {
		return nil, err
	}
	if headPolicy == nil || bytes.Equal(headPolicy, basePolicy) {
		return nil, nil
	}
	res, err := policy.Resolve(org, headPolicy)
	if err != nil {
		return nil, err
	}
	return res.Weakenings, nil
}

// readOrgPolicy reads the org baseline, or returns nil when none is given.
func readOrgPolicy(path string) ([]byte, error) {
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("org baseline: %w", err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, policy.MaxPolicyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("org baseline: %w", err)
	}
	if len(data) > policy.MaxPolicyBytes {
		return nil, fmt.Errorf("org baseline: %w", errOversizePolicy)
	}
	return data, nil
}

var errOversizePolicy = errors.New("over the policy size limit")
