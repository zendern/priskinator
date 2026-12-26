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
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/content"
	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/scoring"
	"github.com/zendern/priskinator/internal/triggers"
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
	// FromMergeBase measures the change from the merge base of Base and Head,
	// as a pull request is, so commits that landed on Base since Head branched
	// off don't count. The policy and .gitattributes still come from Base.
	FromMergeBase bool
	// Parent is the head of the pull request below this one in a stack, or
	// empty for none. FromMergeBase then measures from the merge base of
	// Parent and Head, so only this pull request's own changes count (ADR
	// 0038). The policy and .gitattributes still come from Base.
	Parent string
	// OrgPolicyPath is the org baseline policy file, or empty for none.
	OrgPolicyPath string
	// Git is the git binary to run; empty means git on PATH.
	Git string
	// ToolVersion is the priskinator version, recorded in the verdict's
	// inputs.
	ToolVersion string
	// AstGrep is the ast-grep binary the content rules run with; empty means
	// ast-grep on PATH.
	AstGrep string
	// Gitleaks is the gitleaks binary that looks for secrets; empty means
	// gitleaks on PATH.
	Gitleaks string
	// Rules are the content rules to run; nil means the shipped packs
	// (content.Default).
	Rules *content.Pack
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
	from := base
	if req.FromMergeBase {
		other := base
		if req.Parent != "" {
			if other, err = changeset.ResolveCommit(ctx, req.Repo, req.Parent, gopts); err != nil {
				return verdict.Verdict{}, err
			}
		}
		if from, err = changeset.MergeBase(ctx, req.Repo, other, head, gopts); err != nil {
			return verdict.Verdict{}, err
		}
		in.MergeBase = from
	}
	cs, err := changeset.FromGit(ctx, req.Repo, from, head, gopts)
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
	attrs, _, err := read(base, AttributesPath)
	if err != nil {
		return verdict.Verdict{}, err
	}
	// What the repository leaves out of scoring is judged against every file
	// it tracks at the base commit (ADR 0037).
	tracked, err := changeset.ListFiles(ctx, req.Repo, base, gopts)
	if err != nil {
		return verdict.Verdict{}, err
	}
	marks := scoring.ParseAttributes(attrs)
	guard := func(r *policy.Result) scoring.Generated { return scoring.Guard(r, marks, tracked) }
	gen := guard(res)
	if in.PolicySHA256, err = policyHash(res.Policy); err != nil {
		return verdict.Verdict{}, err
	}
	headPolicy, headHas, err := read(head, PolicyPath)
	if err != nil {
		return verdict.Verdict{}, err
	}
	basePF, headPF := policyFile{basePolicy, baseHas}, policyFile{headPolicy, headHas}
	if req.FromMergeBase {
		fromPolicy, fromHas, err := read(from, PolicyPath)
		if err != nil {
			return verdict.Verdict{}, err
		}
		// A change that didn't touch the policy proposes nothing: merging it
		// keeps the base's policy, even when its own copy is out of date.
		if headPF.equal(policyFile{fromPolicy, fromHas}) {
			headPF = basePF
		}
	}
	hp, proposed := headChanges(guard, org, res.Policy, basePF, headPF)
	return verdict.Evaluate(verdict.Input{
		Policy:    res,
		ChangeSet: *cs,
		Generated: gen,
		Proposed:  proposed,
		Head:      hp,
		Content:   mergeContent(scanContent(ctx, req, res.Policy, cs, gopts), scanSecrets(ctx, req, base, res.Policy, cs, gopts)),
	}), nil
}

// mergeContent joins the results of two content scans. Either error fails both
// closed, but what the other found still counts.
func mergeContent(a, b verdict.Content) verdict.Content {
	out := verdict.Content{Findings: slices.Concat(a.Findings, b.Findings), Err: errors.Join(a.Err, b.Err)}
	if out.Err == nil {
		out.Covered = slices.Concat(a.Covered, b.Covered)
	}
	return out
}

// scanSecrets looks for secrets in the change's added lines with gitleaks,
// when the policy rule for them is enabled (ADR 0039). Every changed text file
// is read, from the head commit's objects. The repository's gitleaks settings,
// and the secrets it has already accepted, come from trusted: the base commit,
// like the policy, so nothing in the change can hide its own secret. Failures
// are handled as in scanContent.
func scanSecrets(ctx context.Context, req Request, trusted string, p *policy.Policy, cs *changeset.ChangeSet, gopts changeset.Options) verdict.Content {
	if t := p.Triggers[content.SecretsTrigger]; t == nil || !t.IsEnabled() {
		return verdict.Content{}
	}
	read := func(commit, path string) ([]byte, bool, error) {
		return changeset.ReadFile(ctx, req.Repo, commit, path, content.MaxSecretFileBytes, gopts)
	}
	var files []content.File
	basePaths := map[string]string{}
	for _, f := range cs.Files {
		if !scannable(f) {
			continue
		}
		data, ok, err := read(cs.Head, f.Path)
		if err == nil && !ok {
			err = fmt.Errorf("%s is missing at %s", f.Path, cs.Head)
		}
		if err != nil {
			return verdict.Content{Err: err}
		}
		files = append(files, content.File{Path: f.Path, Content: data, Added: addedLines(f)})
		basePaths[f.Path] = basePath(f)
	}
	config, err := content.LoadGitleaksConfig(func(path string) ([]byte, bool, error) { return read(trusted, path) })
	if err != nil {
		return verdict.Content{Err: err}
	}
	base := func(path string) (content.File, bool, error) {
		data, ok, err := read(trusted, basePaths[path])
		return content.File{Path: basePaths[path], Content: data}, ok, err
	}
	found, err := content.ScanSecrets(ctx, files, config, base, content.Options{Binary: req.Gitleaks})
	if err != nil {
		return verdict.Content{Err: err}
	}
	out := verdict.Content{Covered: []string{content.SecretsTrigger}}
	for _, fd := range found {
		out.Findings = append(out.Findings, triggers.Finding{Rule: fd.Trigger, Path: fd.Path, Line: fd.Line, Detail: detail(fd)})
	}
	return out
}

// basePath is f's path at the base: the old path of a rename or copy.
func basePath(f changeset.File) string {
	if f.OldPath != "" {
		return f.OldPath
	}
	return f.Path
}

// detail is a finding's message and the rule that found it.
func detail(fd content.Finding) string {
	if fd.Message == "" {
		return fd.Rule
	}
	return fd.Message + " (" + fd.Rule + ")"
}

// defaultRules loads the shipped content rules. Tests replace it to reach
// the error path.
var defaultRules = content.Default

// scanContent runs the content rules whose policy rule is enabled over the
// change's added lines and returns the result as data for the verdict (ADR
// 0026). Only text files in a language some rule reads are read, from the
// head commit's objects; with no such rule or file, ast-grep never runs. Any
// failure comes back as the result's Err, which the verdict fails closed on,
// so the rest of the verdict is still computed.
func scanContent(ctx context.Context, req Request, p *policy.Policy, cs *changeset.ChangeSet, gopts changeset.Options) verdict.Content {
	pack, err := rules(req)
	if err != nil {
		return verdict.Content{Err: err}
	}
	pack = pack.Select(func(id string) bool {
		t := p.Triggers[id]
		return t != nil && t.IsEnabled()
	})
	if len(pack.Rules) == 0 {
		return verdict.Content{}
	}
	var files []content.File
	for _, f := range cs.Files {
		if !scannable(f) || !pack.Wants(f.Path) {
			continue
		}
		data, ok, err := changeset.ReadFile(ctx, req.Repo, cs.Head, f.Path, content.MaxFileBytes, gopts)
		if err == nil && !ok {
			err = fmt.Errorf("%s is missing at %s", f.Path, cs.Head)
		}
		if err != nil {
			return verdict.Content{Err: err}
		}
		files = append(files, content.File{Path: f.Path, Content: data, Added: addedLines(f)})
	}
	found, err := content.Scan(ctx, pack, files, content.Options{Binary: req.AstGrep})
	if err != nil {
		return verdict.Content{Err: err}
	}
	out := verdict.Content{Covered: pack.Triggers()}
	for _, fd := range found {
		out.Findings = append(out.Findings, triggers.Finding{Rule: fd.Trigger, Path: fd.Path, Line: fd.Line, Detail: detail(fd)})
	}
	return out
}

func rules(req Request) (content.Pack, error) {
	if req.Rules != nil {
		return *req.Rules, nil
	}
	return defaultRules()
}

// scannable reports whether f has added text lines the content rules can
// read: not binary, not an LFS pointer, and a regular or executable file.
func scannable(f changeset.File) bool {
	kind := f.Kind()
	return f.AddedLines() > 0 && !f.Binary && !f.LFS && (kind == changeset.KindRegular || kind == changeset.KindExecutable)
}

func addedLines(f changeset.File) []int {
	var out []int
	for _, h := range f.Hunks {
		for _, l := range h.Added {
			out = append(out, l.Line)
		}
	}
	return out
}

// policyFile is the repo policy file at one commit.
type policyFile struct {
	data   []byte
	exists bool
}

func (f policyFile) equal(other policyFile) bool {
	return f.exists == other.exists && bytes.Equal(f.data, other.data)
}

// headChanges compares the head's repo policy with the base's, so the verdict
// can call out each loosening before it takes effect (ADR 0010). When the
// change edits the policy, it returns the head's own weakenings. When the
// change deletes the policy or makes it invalid, every later change would get
// the org baseline and defaults alone, so it returns each base rule that
// would stop applying (policy.Loosenings), and says which happened. The org
// baseline has already been resolved once, so it cannot fail here; if it
// did, the head policy is reported as invalid, which fails closed. guard
// holds the head policy to the same exclusion limits as the base's, judged
// against the same tracked files, so a refusal the base already reports is
// not a new loosening.
func headChanges(guard func(*policy.Result) scoring.Generated, org []byte, baseEffective *policy.Policy, base, head policyFile) (verdict.HeadPolicy, []policy.Weakening) {
	hp := verdict.HeadPolicy{Path: PolicyPath}
	if head.equal(base) {
		return hp, nil
	}
	hp.Deleted = !head.exists
	res, err := policy.Resolve(org, head.data)
	if err != nil {
		hp.Err = err
		return hp, nil
	}
	hp.Err = res.ConfigErr
	guard(res)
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
