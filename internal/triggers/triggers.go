package triggers

import (
	"fmt"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/policy"
)

// G10 rules fire on the shape of a change rather than its paths (ADR 0006).
// Their risk and reviewers come from policy like any other rule.
const (
	RuleSubmodule       = "G10.submodule"
	RuleSymlink         = "G10.symlink"
	RuleExecutableMode  = "G10.executable-mode"
	RuleBinary          = "G10.binary"
	RuleLFS             = "G10.lfs"
	RuleOversizeFile    = "G10.oversize-file"
	RuleWatchedPathMove = "G10.watched-path-moved"
)

// shapeRules are the rules without paths this package evaluates: the G10
// rules and two G9 rules.
var shapeRules = []string{
	RuleSubmodule, RuleSymlink, RuleExecutableMode, RuleBinary, RuleLFS, RuleOversizeFile, RuleWatchedPathMove,
	RuleTestDeletion, RuleSnapshotOnly,
}

// Unevaluated returns, sorted, every enabled rule in p that no engine here
// evaluates: a rule with no paths that is not a G10 shape rule. Content rules
// (G7.security-content, most of G8, the G9 rules) run outside this package;
// the verdict drops the ones the content engine covered and lists the rest, so
// nobody reads them as covered (ADR 0003, ADR 0006, ADR 0026).
func Unevaluated(p *policy.Policy) []string {
	var out []string
	for id, t := range p.Triggers {
		if t.IsEnabled() && len(t.Paths) == 0 && !slices.Contains(shapeRules, id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// Hit is one rule that fired, with its routing from policy and the files that
// fired it.
type Hit struct {
	Rule      string
	Risk      policy.Risk
	Reviewers []string
	Files     []Evidence
}

// Evidence is one file that fired a rule, and why.
type Evidence struct {
	Path    string
	OldPath string
	Reason  string
	// CommentOnly is true when a path rule matched a file whose change only
	// edits inert comments (ADR 0027).
	CommentOnly bool
}

// Finding is one content-rule match on an added line, found outside this
// package (internal/content) and passed in as data (ADR 0026).
type Finding struct {
	// Rule is the policy rule the match fires, such as G9.suppressions.
	Rule string
	Path string
	// Line is the head-side line number of the added line that matched, or
	// for Base, the base-side number of the removed line.
	Line int
	// Detail says what matched, such as the content rule's message and ID.
	Detail string
	// Base marks a match on a removed line, such as a removed auth guard.
	Base bool
}

// ContentHits groups findings into one Hit per rule, routed by p like the path
// rules, so path and content rules share one hit type. A finding for a
// disabled rule is dropped. A finding for a rule p doesn't define still fires,
// at high risk with no reviewers, because a match nobody can route must not
// pass unseen (ADR 0003). Hits are sorted by rule ID, and each lists its
// evidence in the order the findings came.
func ContentHits(p *policy.Policy, findings []Finding) []Hit {
	files := map[string][]Evidence{}
	for _, f := range findings {
		if t := p.Triggers[f.Rule]; t != nil && !t.IsEnabled() {
			continue
		}
		where := "line"
		if f.Base {
			where = "removed line"
		}
		files[f.Rule] = append(files[f.Rule], Evidence{Path: f.Path, Reason: fmt.Sprintf("%s %d: %s", where, f.Line, f.Detail)})
	}
	ids := make([]string, 0, len(files))
	for id := range files {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	hits := make([]Hit, 0, len(ids))
	for _, id := range ids {
		h := Hit{Rule: id, Risk: policy.RiskHigh, Files: files[id]}
		if t := p.Triggers[id]; t != nil {
			h.Risk, h.Reviewers = t.Risk, slices.Clone(t.Reviewers)
		}
		hits = append(hits, h)
	}
	return hits
}

// Evaluate runs every enabled path rule, G10 rule and the G9 rules in this
// package (g9.go) in p over cs. Path rules
// match both the old and new path of a rename, so a move out of a watched path
// still fires. Rules without paths other than G10 are content rules and are
// left to their own engines. Hits are sorted by rule ID, and each lists its
// files in change-set order.
//
// When every file a path rule matched is comment-only, the rule still fires
// and names its reviewers, but at p's comment_only.risk if that is lower than
// its own, unless the rule sets comment_only: full (ADR 0027).
func Evaluate(p *policy.Policy, cs changeset.ChangeSet) []Hit {
	e := evaluator{
		policy: p,
		fold:   p.Match.CaseSensitive == nil || !*p.Match.CaseSensitive,
		files:  map[string][]Evidence{},
	}
	// Rules without paths never match one, so they need no filtering here.
	for id, t := range p.Triggers {
		if t.IsEnabled() {
			e.pathRules = append(e.pathRules, id)
		}
	}
	slices.Sort(e.pathRules)

	for _, f := range cs.Files {
		e.matchPaths(f)
		e.matchShape(f)
		e.matchTests(f)
	}
	e.matchSnapshots(cs.Files)

	ids := make([]string, 0, len(e.files))
	for id := range e.files {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	hits := make([]Hit, 0, len(ids))
	for _, id := range ids {
		t := p.Triggers[id]
		hits = append(hits, Hit{Rule: id, Risk: risk(p, t, e.files[id]), Reviewers: slices.Clone(t.Reviewers), Files: e.files[id]})
	}
	return hits
}

// risk is the risk rule t fires at for the files that fired it: its own,
// or p's comment-only risk when that is lower and every file is
// comment-only.
func risk(p *policy.Policy, t *policy.Trigger, files []Evidence) policy.Risk {
	reduced := p.CommentOnly.Risk
	if reduced == "" || t.KeepsFullRisk() || reduced.Rank() >= t.Risk.Rank() {
		return t.Risk
	}
	for _, f := range files {
		if !f.CommentOnly {
			return t.Risk
		}
	}
	return reduced
}

type evaluator struct {
	policy    *policy.Policy
	fold      bool
	pathRules []string
	files     map[string][]Evidence
}

func (e *evaluator) fire(id string, f changeset.File, format string, args ...any) {
	e.files[id] = append(e.files[id], Evidence{Path: f.Path, OldPath: f.OldPath, Reason: fmt.Sprintf(format, args...)})
}

// matchPaths fires each path rule at most once per file, naming the first glob
// that matched and whether it matched the old path.
func (e *evaluator) matchPaths(f changeset.File) {
	for _, id := range e.pathRules {
		for i, name := range f.Paths() {
			glob, why, ok := e.match(id, name)
			if !ok {
				continue
			}
			side := ""
			if i > 0 {
				side = "old path "
			}
			if f.CommentOnly {
				side = "comment-only change, " + side
			}
			e.fire(id, f, "%s%s %q%s", side, why, glob, suffix(why))
			e.files[id][len(e.files[id])-1].CommentOnly = f.CommentOnly
			break
		}
	}
}

// match reports the first glob of rule id that name matches. A glob that fails
// to parse counts as a match, so a bad policy sends changes to a human.
func (e *evaluator) match(id, name string) (glob, why string, ok bool) {
	if e.fold {
		name = strings.ToLower(name)
	}
	for _, g := range e.policy.Triggers[id].Paths {
		pattern := g
		if e.fold {
			pattern = strings.ToLower(g)
		}
		matched, err := doublestar.Match(pattern, name)
		if err != nil {
			return g, "invalid glob", true
		}
		if matched {
			return g, "matches", true
		}
	}
	return "", "", false
}

func suffix(why string) string {
	if why == "invalid glob" {
		return " counts as a match"
	}
	return ""
}

func (e *evaluator) enabled(id string) bool {
	t := e.policy.Triggers[id]
	return t != nil && t.IsEnabled()
}

// matchShape fires the G10 hidden-change rules for one file.
func (e *evaluator) matchShape(f changeset.File) {
	if e.enabled(RuleSubmodule) && (f.OldMode == changeset.ModeSubmodule || f.NewMode == changeset.ModeSubmodule) {
		e.fire(RuleSubmodule, f, "submodule pointer")
	}
	if e.enabled(RuleSymlink) && f.NewMode == changeset.ModeSymlink {
		e.fire(RuleSymlink, f, "symlink to %q", f.SymlinkTarget)
	}
	if e.enabled(RuleExecutableMode) && f.ModeChanged() && f.NewMode == changeset.ModeExecutable {
		e.fire(RuleExecutableMode, f, "mode %s to %s", f.OldMode, f.NewMode)
	}
	if e.enabled(RuleBinary) && f.Binary {
		e.fire(RuleBinary, f, "binary content")
	}
	if e.enabled(RuleLFS) && f.LFS {
		e.fire(RuleLFS, f, "Git LFS pointer")
	}
	if limit := e.policy.Limits.MaxFileBytes; e.enabled(RuleOversizeFile) && limit != nil && f.Size > *limit {
		e.fire(RuleOversizeFile, f, "%d bytes, over the %d-byte limit", f.Size, *limit)
	}
	if e.enabled(RuleWatchedPathMove) {
		e.matchMove(f)
	}
}

// matchMove fires when a deletion or rename touches a file whose old path a
// rule watched, even when the new path is still watched (ADR 0006). A copy
// leaves the original in place.
func (e *evaluator) matchMove(f changeset.File) {
	if f.Status != changeset.StatusDeleted && f.Status != changeset.StatusRenamed {
		return
	}
	old := f.Path
	if f.Status == changeset.StatusRenamed {
		old = f.OldPath
	}
	var left []string
	for _, id := range e.pathRules {
		if _, _, ok := e.match(id, old); !ok {
			continue
		}
		left = append(left, id)
	}
	if len(left) == 0 {
		return
	}
	verb := "moved from"
	if f.Status == changeset.StatusDeleted {
		verb = "deleted from"
	}
	e.fire(RuleWatchedPathMove, f, "%s %s", verb, strings.Join(left, ", "))
}
