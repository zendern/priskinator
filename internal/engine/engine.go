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
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/codeowners"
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
	// Now decides which waivers apply (ADR 0045); zero means the current time.
	Now time.Time
}

// Evaluate evaluates the change in req and returns its verdict. It always
// returns one: any error fails the evaluation closed, as verdict.Failed with
// the error's message (ADR 0003). The verdict's inputs name the tool version
// and whatever commits and policy were known before the failure.
func Evaluate(ctx context.Context, req Request) verdict.Verdict {
	v, _ := Explain(ctx, req)
	return v
}

// Explain is Evaluate, and also returns the effective policy the verdict was
// computed with. The policy is nil when evaluation failed before it was known.
func Explain(ctx context.Context, req Request) (verdict.Verdict, *policy.Policy) {
	k := known{inputs: verdict.Inputs{ToolVersion: req.ToolVersion}}
	v, err := evaluate(ctx, req, &k)
	if err != nil {
		v = verdict.Failed(err)
	}
	v.Inputs = k.inputs
	return v, k.policy
}

// known is what one evaluation has learned so far. It outlives an error.
type known struct {
	inputs verdict.Inputs
	policy *policy.Policy
}

// evaluate reads everything one evaluation needs from the repository and
// returns its verdict, or the first error. It fills in k as each input is
// known.
func evaluate(ctx context.Context, req Request, k *known) (verdict.Verdict, error) {
	in := &k.inputs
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
	in.DiffSHA256 = cs.DiffSHA256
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
	k.policy = res.Policy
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
	hp, proposed := headChanges(guard, org, res, basePF, headPF)
	owned, err := owners(ctx, req, base, cs, gopts)
	if err != nil {
		return verdict.Verdict{}, err
	}
	markCommentOnly(ctx, req, cs, gopts)
	markTests(ctx, req, cs, gopts)
	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}
	v := verdict.Evaluate(verdict.Input{
		Now:       now,
		Policy:    res,
		ChangeSet: *cs,
		Generated: gen,
		Proposed:  proposed,
		Head:      hp,
		Content: mergeContent(
			scanContent(ctx, req, res.Policy, cs, gopts),
			supplyChain(ctx, req, res.Policy, cs, gopts),
			scanSecrets(ctx, req, base, res.Policy, cs, gopts),
		),
	})
	v.CodeOwners = owned
	return v, nil
}

// owners returns who owns the changed files by trusted's CODEOWNERS, the base
// commit's, so a change can't pick its own approvers (ADR 0044). A renamed file
// counts under its old path too. A CODEOWNERS file that can't be read is an
// error, not a repository without owners.
func owners(ctx context.Context, req Request, trusted string, cs *changeset.ChangeSet, gopts changeset.Options) ([]codeowners.Owned, error) {
	var paths []string
	for _, f := range cs.Files {
		paths = append(paths, f.Path)
		if f.Status == changeset.StatusRenamed {
			paths = append(paths, f.OldPath)
		}
	}
	for _, path := range codeowners.Paths {
		data, ok, err := changeset.ReadFile(ctx, req.Repo, trusted, path, codeowners.MaxBytes, gopts)
		if err != nil {
			return nil, err
		}
		if ok {
			return codeowners.Parse(data).Group(paths), nil
		}
	}
	return nil, nil
}

// mergeContent joins the results of the content checks. An error in one fails
// them all closed, but what the others found still counts.
func mergeContent(results ...verdict.Content) verdict.Content {
	var out verdict.Content
	for _, r := range results {
		out.Covered = append(out.Covered, r.Covered...)
		out.Findings = append(out.Findings, r.Findings...)
		out.Err = errors.Join(out.Err, r.Err)
		for _, f := range r.Unread {
			// Several checks can skip the same file; name it once.
			if !slices.ContainsFunc(out.Unread, func(have verdict.UnreadFile) bool { return have.Path == f.Path }) {
				out.Unread = append(out.Unread, f)
			}
		}
	}
	if out.Err != nil {
		out.Covered = nil
	}
	slices.Sort(out.Covered)
	out.Covered = slices.Compact(out.Covered)
	return out
}

// skipLarge records path in unread and returns true when err says a copy of it
// is over the size limit, so one large file doesn't stop the checks on the
// others (ADR 0041). Any other error still fails the whole check.
func skipLarge(unread *[]verdict.UnreadFile, path string, err error) bool {
	if !errors.Is(err, changeset.ErrTooLarge) {
		return false
	}
	*unread = append(*unread, verdict.UnreadFile{Path: path, Reason: err.Error()})
	return true
}

// coveredUnless returns rules, or none when a file was skipped: a check that
// missed a file hasn't covered the change, so its rules stay listed as not
// checked.
func coveredUnless(unread []verdict.UnreadFile, rules []string) []string {
	if len(unread) > 0 {
		return nil
	}
	return rules
}

// supplyChain runs the G8 manifest checks whose policy rule is enabled over
// each changed manifest's base and head copies (ADR 0036). Copies that are
// symlinks, binary or LFS pointers are not read. A manifest with a copy over the
// size limit is skipped and listed as unread; any other copy that can't be read
// fails closed.
func supplyChain(ctx context.Context, req Request, p *policy.Policy, cs *changeset.ChangeSet, gopts changeset.Options) verdict.Content {
	var rules []string
	for _, id := range content.SupplyChainRules {
		if t := p.Triggers[id]; t != nil && t.IsEnabled() {
			rules = append(rules, id)
		}
	}
	if len(rules) == 0 {
		return verdict.Content{}
	}
	var changes []content.Change
	var unread []verdict.UnreadFile
	for _, f := range cs.Files {
		if !content.IsManifest(f.Path) || f.Binary || f.LFS {
			continue
		}
		c := content.Change{Path: f.Path}
		var err error
		if f.Status != changeset.StatusDeleted && regular(f.NewMode) {
			if c.Head, err = readCopy(ctx, req, cs.Head, f.Path, gopts); err != nil {
				if skipLarge(&unread, f.Path, err) {
					continue
				}
				return verdict.Content{Err: err}
			}
		}
		if f.Status != changeset.StatusAdded && regular(f.OldMode) {
			if c.Base, err = readCopy(ctx, req, cs.Base, basePath(f), gopts); err != nil {
				if skipLarge(&unread, f.Path, err) {
					continue
				}
				return verdict.Content{Err: err}
			}
		}
		changes = append(changes, c)
	}
	found, err := content.SupplyChain(changes)
	if err != nil {
		return verdict.Content{Err: err}
	}
	out := verdict.Content{Covered: coveredUnless(unread, rules), Unread: unread}
	for _, fd := range found {
		if slices.Contains(rules, fd.Trigger) {
			out.Findings = append(out.Findings, triggers.Finding{Rule: fd.Trigger, Path: fd.Path, Line: fd.Line, Detail: fd.Message})
		}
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
	var unread []verdict.UnreadFile
	basePaths := map[string]string{}
	for _, f := range cs.Files {
		if !scannable(f) {
			continue
		}
		data, ok, err := read(cs.Head, f.Path)
		if err == nil && !ok {
			err = fmt.Errorf("%s is missing at %s", f.Path, cs.Head)
		}
		if skipLarge(&unread, f.Path, err) {
			continue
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
	out := verdict.Content{Covered: coveredUnless(unread, []string{content.SecretsTrigger}), Unread: unread}
	for _, fd := range found {
		out.Findings = append(out.Findings, triggers.Finding{Rule: fd.Trigger, Path: fd.Path, Line: fd.Line, Detail: detail(fd)})
	}
	return out
}

// detail is a finding's message and the rule that found it.
func detail(fd content.Finding) string {
	if fd.Message == "" {
		return fd.Rule
	}
	return fd.Message + " (" + fd.Rule + ")"
}

func regular(mode string) bool {
	return mode == changeset.ModeRegular || mode == changeset.ModeExecutable
}

// readCopy reads path at commit, failing when it is missing or larger than
// content.MaxFileBytes.
func readCopy(ctx context.Context, req Request, commit, path string, gopts changeset.Options) ([]byte, error) {
	data, ok, err := changeset.ReadFile(ctx, req.Repo, commit, path, content.MaxFileBytes, gopts)
	if err == nil && !ok {
		err = fmt.Errorf("%s is missing at %s", path, commit)
	}
	return data, err
}

// markCommentOnly sets CommentOnly on each file the change edits in place
// whose edits are all to inert comments (ADR 0027). It reads both sides from
// git's objects. A file it can't read or check, or a failed ast-grep run,
// leaves the file at full risk, which is today's behaviour, so nothing here
// fails the evaluation.
func markCommentOnly(ctx context.Context, req Request, cs *changeset.ChangeSet, gopts changeset.Options) {
	var changes []content.Change
	for _, f := range cs.Files {
		if !editedInPlace(f) || !content.CommentAware(f.Path) {
			continue
		}
		// A file modified in place exists on both sides, so only an error,
		// such as a side over the size limit, leaves it unread.
		base, _, err := changeset.ReadFile(ctx, req.Repo, cs.Base, f.Path, content.MaxFileBytes, gopts)
		if err != nil {
			continue
		}
		head, _, err := changeset.ReadFile(ctx, req.Repo, cs.Head, f.Path, content.MaxFileBytes, gopts)
		if err != nil {
			continue
		}
		changes = append(changes, content.Change{Path: f.Path, Base: base, Head: head, Lines: changedLines(f)})
	}
	if len(changes) == 0 {
		return
	}
	only, _ := content.CommentOnly(ctx, changes, content.Options{Binary: req.AstGrep})
	for i := range cs.Files {
		cs.Files[i].CommentOnly = only[cs.Files[i].Path]
	}
}

// markTests sets Test on each file that is a test by scoring.TestFile's
// fixed conventions, reading the head's copy to check for a build
// constraint (ADR 0028). A file it can't read stays a non-test, so a floor
// still covers it.
func markTests(ctx context.Context, req Request, cs *changeset.ChangeSet, gopts changeset.Options) {
	for i, f := range cs.Files {
		if !scoring.TestFile(f, nil) {
			continue
		}
		var head []byte
		if f.Status != changeset.StatusDeleted {
			data, _, err := changeset.ReadFile(ctx, req.Repo, cs.Head, f.Path, content.MaxFileBytes, gopts)
			if err != nil {
				continue
			}
			head = data
		}
		cs.Files[i].Test = scoring.TestFile(f, head)
	}
}

// editedInPlace reports whether f is a text file modified at the same path
// with the same mode: the only kind of change that can be comment-only.
func editedInPlace(f changeset.File) bool {
	return f.Status == changeset.StatusModified && !f.ModeChanged() && !f.Binary && !f.LFS &&
		(f.Kind() == changeset.KindRegular || f.Kind() == changeset.KindExecutable) && len(f.Hunks) > 0
}

func changedLines(f changeset.File) []string {
	var out []string
	for _, h := range f.Hunks {
		for _, l := range slices.Concat(h.Added, h.Removed) {
			out = append(out, l.Text)
		}
	}
	return out
}

// defaultRules loads the shipped content rules. Tests replace it to reach
// the error path.
var defaultRules = content.Default

// scanContent runs the content rules whose policy rule is enabled over the
// change's added lines and returns the result as data for the verdict (ADR
// 0026). Only text files in a language some rule reads are read, from the
// head commit's objects; with no such rule or file, ast-grep never runs. A
// file over the size limit is skipped and listed as unread. Any other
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
	adds, removals := pack.Additions(), pack.Removals()
	read := func(commit, path string, lines []int) (content.File, error) {
		data, ok, err := changeset.ReadFile(ctx, req.Repo, commit, path, content.MaxFileBytes, gopts)
		if err == nil && !ok {
			err = fmt.Errorf("%s is missing at %s", path, commit)
		}
		return content.File{Path: path, Content: data, Added: lines}, err
	}
	var head, headForRemovals, base []content.File
	var unread []verdict.UnreadFile
	for _, f := range cs.Files {
		wantAdds, wantRemovals := scannable(f) && adds.Wants(f.Path), scannable(f) && removals.Wants(f.Path)
		if wantAdds || wantRemovals {
			file, err := read(cs.Head, f.Path, addedLines(f))
			if skipLarge(&unread, f.Path, err) {
				// Without the head, the removal rules can't tell a guard that
				// moved from one that's gone, so skip the base copy too.
				continue
			}
			if err != nil {
				return verdict.Content{Err: err}
			}
			if wantAdds {
				head = append(head, file)
			}
			if wantRemovals {
				headForRemovals = append(headForRemovals, file)
			}
		}
		if baseScannable(f) && removals.Wants(f.Path) {
			file, err := read(cs.Base, basePath(f), removedLines(f))
			if skipLarge(&unread, f.Path, err) {
				continue
			}
			if err != nil {
				return verdict.Content{Err: err}
			}
			// Under the head path, so both sides of a rename pair up.
			file.Path = f.Path
			base = append(base, file)
		}
	}
	opts := content.Options{Binary: req.AstGrep}
	found, err := content.Scan(ctx, adds, head, opts)
	if err != nil {
		return verdict.Content{Err: err}
	}
	removed, err := content.ScanRemovals(ctx, removals, base, headForRemovals, opts)
	if err != nil {
		return verdict.Content{Err: err}
	}
	out := verdict.Content{Covered: coveredUnless(unread, pack.Triggers()), Unread: unread}
	for _, fd := range append(found, removed...) {
		out.Findings = append(out.Findings, triggers.Finding{Rule: fd.Trigger, Path: fd.Path, Line: fd.Line, Detail: detail(fd), Base: fd.Removed})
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

// baseScannable reports whether f's base copy has removed text lines the
// removal rules can read: the file existed before and still exists, is not
// binary or an LFS pointer, and was a regular or executable file. A deleted
// file is left out, since deleting the code a guard protects is not removing
// the guard.
func baseScannable(f changeset.File) bool {
	return f.RemovedLines() > 0 && f.Status != changeset.StatusAdded && f.Status != changeset.StatusDeleted &&
		!f.Binary && !f.LFS && (f.OldMode == changeset.ModeRegular || f.OldMode == changeset.ModeExecutable)
}

// basePath is f's path at the base: the old path of a rename or copy.
func basePath(f changeset.File) string {
	if f.OldPath != "" {
		return f.OldPath
	}
	return f.Path
}

func removedLines(f changeset.File) []int {
	var out []int
	for _, h := range f.Hunks {
		for _, l := range h.Removed {
			out = append(out, l.Line)
		}
	}
	return out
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
// can call out each loosening before it takes effect (ADR 0010, ADR 0020). It
// returns every way the head's effective policy is looser than the base's
// (policy.Loosenings), so a rule the repo set for itself counts even while
// the head is still tighter than the defaults. When the change deletes the
// policy or makes it invalid, every later change would get the org baseline
// and defaults alone, so those are what the base is compared with, and
// HeadPolicy says which happened. For an edit it also returns what the head
// loosens or tries to loosen in the org baseline and defaults that the base
// does not, unless the comparison with the base already covers that field.
//
// The org baseline has already been resolved once, so it cannot fail here; if
// it did, the head policy is reported as invalid, which fails closed. guard
// holds the head policy to the same exclusion limits as the base's, judged
// against the same tracked files, so a refusal the base already reports is
// not a new loosening.
func headChanges(guard func(*policy.Result) scoring.Generated, org []byte, baseRes *policy.Result, base, head policyFile) (verdict.HeadPolicy, []policy.Weakening) {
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
	lost := policy.Loosenings(baseRes.Policy, res.Policy)
	if hp.Deleted || hp.Err != nil {
		return hp, lost
	}
	own := slices.DeleteFunc(res.Weakenings, func(w policy.Weakening) bool {
		return slices.Contains(baseRes.Weakenings, w) ||
			w.Applied && slices.ContainsFunc(lost, func(l policy.Weakening) bool { return l.Path == w.Path })
	})
	return hp, append(own, lost...)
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
	data, err := readPolicyFile(path)
	if err != nil {
		return nil, fmt.Errorf("org baseline: %w", err)
	}
	return data, nil
}

// readPolicyFile reads a policy from disk, up to the size limit.
func readPolicyFile(path string) ([]byte, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, policy.MaxPolicyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > policy.MaxPolicyBytes {
		return nil, errOversizePolicy
	}
	return data, nil
}

var errOversizePolicy = errors.New("over the policy size limit")
