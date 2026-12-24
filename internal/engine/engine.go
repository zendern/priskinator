package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v3"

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
	// ToolVersion is the priskinator version, recorded in the verdict's
	// inputs.
	ToolVersion string
}

// Evaluate evaluates the change in req and returns its verdict. It always
// returns one: any error fails the evaluation closed, as verdict.Failed with
// the error's message (ADR 0003). The verdict's inputs name the tool version
// and whatever commits and policy were known before the failure.
func Evaluate(ctx context.Context, req Request) verdict.Verdict {
	in := verdict.Inputs{ToolVersion: req.ToolVersion}
	v, err := evaluate(ctx, req, &in)
	if err != nil {
		v = verdict.Failed(err)
	}
	v.Inputs = in
	return v
}

// evaluate reads everything one evaluation needs from the repository and
// returns its verdict, or the first error. It fills in as each input is
// known.
func evaluate(ctx context.Context, req Request, in *verdict.Inputs) (verdict.Verdict, error) {
	gopts := changeset.Options{Git: req.Git}
	base, err := changeset.ResolveCommit(ctx, req.Repo, req.Base, gopts)
	if err != nil {
		return verdict.Verdict{}, err
	}
	in.Base = base
	head, err := changeset.ResolveCommit(ctx, req.Repo, req.Head, gopts)
	if err != nil {
		return verdict.Verdict{}, err
	}
	in.Head = head
	org, err := readOrgPolicy(req.OrgPolicyPath)
	if err != nil {
		return verdict.Verdict{}, err
	}
	in.OrgPolicySHA256 = fileHash(org, org != nil)
	cs, err := changeset.FromGit(ctx, req.Repo, base, head, gopts)
	if err != nil {
		return verdict.Verdict{}, err
	}
	read := func(commit, path string) ([]byte, bool, error) {
		return changeset.ReadFile(ctx, req.Repo, commit, path, policy.MaxPolicyBytes, gopts)
	}
	basePolicy, baseHas, err := read(base, PolicyPath)
	if err != nil {
		return verdict.Verdict{}, err
	}
	in.RepoPolicySHA256 = fileHash(basePolicy, baseHas)
	res, err := policy.Resolve(org, basePolicy)
	if err != nil {
		return verdict.Verdict{}, err
	}
	if in.PolicySHA256, err = policyHash(res.Policy); err != nil {
		return verdict.Verdict{}, err
	}
	attrs, _, err := read(base, AttributesPath)
	if err != nil {
		return verdict.Verdict{}, err
	}
	headPolicy, headHas, err := read(head, PolicyPath)
	if err != nil {
		return verdict.Verdict{}, err
	}
	hp, proposed := headChanges(org, res.Policy, policyFile{basePolicy, baseHas}, policyFile{headPolicy, headHas})
	return verdict.Evaluate(verdict.Input{
		Policy:    res,
		ChangeSet: *cs,
		Generated: scoring.ParseAttributes(attrs),
		Proposed:  proposed,
		Head:      hp,
	}), nil
}

// policyFile is the repo policy file at one commit.
type policyFile struct {
	data   []byte
	exists bool
}

// headChanges compares the head's repo policy with the base's, so the verdict
// can call out each loosening before it takes effect (ADR 0010). When the
// change edits the policy, it returns the head's own weakenings. When the
// change deletes the policy or makes it invalid, every later change would get
// the org baseline and defaults alone, so it returns each base rule that
// would stop applying (policy.Loosenings), and says which happened. The org
// baseline has already been resolved once, so it cannot fail here; if it
// did, the head policy is reported as invalid, which fails closed.
func headChanges(org []byte, baseEffective *policy.Policy, base, head policyFile) (verdict.HeadPolicy, []policy.Weakening) {
	hp := verdict.HeadPolicy{Path: PolicyPath}
	if head.exists == base.exists && bytes.Equal(head.data, base.data) {
		return hp, nil
	}
	hp.Deleted = !head.exists
	res, err := policy.Resolve(org, head.data)
	if err != nil {
		hp.Err = err
		return hp, nil
	}
	hp.Err = res.ConfigErr
	if hp.Deleted || hp.Err != nil {
		return hp, policy.Loosenings(baseEffective, res.Policy)
	}
	return hp, res.Weakenings
}

// marshalPolicy encodes the effective policy for hashing. Tests replace it to
// reach the error path.
var marshalPolicy = func(p *policy.Policy) ([]byte, error) { return yaml.Marshal(p) }

// policyHash returns the hex SHA-256 of the effective policy encoded as YAML
// by go.yaml.in/yaml/v3, which writes map keys in sorted order, so the same
// policy always gives the same hash. It identifies the policy a verdict used;
// the encoding can change between priskinator versions, so compare hashes
// from the same tool version.
func policyHash(p *policy.Policy) (string, error) {
	data, err := marshalPolicy(p)
	if err != nil {
		return "", fmt.Errorf("hash effective policy: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// fileHash returns the hex SHA-256 of a policy file as read, or "" when there
// is no file. An empty file still has a hash.
func fileHash(data []byte, exists bool) string {
	if !exists {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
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
