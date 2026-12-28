package policy

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Weakening is one field a repo policy loosens. A repo may loosen what only
// the built-in defaults set, and then Applied is true: the repo's value takes
// effect and the weakening is reported so verdicts and evidence can name it. A
// field the org baseline sets is a floor: Applied is false, the baseline value
// stays, and the evaluation fires TriggerPolicyWeakeningAttempt.
type Weakening struct {
	Rule    string // trigger ID, empty for fields outside a rule
	Path    string // JSON pointer to the field in the repo policy
	Message string
	Applied bool
}

// Result is the effective policy for one change and what layering found.
type Result struct {
	Policy     *Policy
	Weakenings []Weakening
	// Triggers the policy layer fired, from TriggerConfigInvalid and
	// TriggerPolicyWeakeningAttempt.
	Triggers []string
	// ConfigErr says why the repo policy was ignored, when TriggerConfigInvalid fired.
	ConfigErr error
	// RepoExcludes are the exclude_paths patterns the repo policy added and
	// that apply, in order. The engine judges them against the files tracked
	// at the base commit and drops any that cover too much (ADR 0037).
	RepoExcludes []string
}

// Refuse reports a loosening at path that does not apply, such as a
// .gitattributes mark the engine ignores, and fires
// policy-weakening-attempt.
func (r *Result) Refuse(path, message string) {
	r.Weakenings = append(r.Weakenings, Weakening{Path: path, Message: message})
	if !slices.Contains(r.Triggers, TriggerPolicyWeakeningAttempt) {
		r.Triggers = append(r.Triggers, TriggerPolicyWeakeningAttempt)
	}
}

// DropExclude takes one of RepoExcludes out of the effective policy because
// of reason, and reports it as refused in place of the loosening it reported
// when it applied.
func (r *Result) DropExclude(pattern, reason string) {
	r.RepoExcludes = slices.DeleteFunc(r.RepoExcludes, func(p string) bool { return p == pattern })
	r.Policy.Scoring.ExcludePaths = slices.DeleteFunc(r.Policy.Scoring.ExcludePaths, func(p string) bool { return p == pattern })
	r.Weakenings = slices.DeleteFunc(r.Weakenings, func(w Weakening) bool {
		return w.Path == "/scoring/exclude_paths" && w.Message == excludeMessage+pattern
	})
	r.Refuse("/scoring/exclude_paths", "refuses "+pattern+": "+reason)
}

// Resolve builds the effective policy: built-in defaults, then the org
// baseline, then the repo policy (ADR 0010). A nil org or repo is a layer that
// does not exist. An invalid org baseline is an error, because there is no
// safe fallback for it. An invalid repo policy is ignored and fires
// config-invalid. A repo policy may loosen what only the defaults set, and
// each loosening is reported as an applied Weakening. Loosening a field the org
// baseline sets is left out and fires policy-weakening-attempt.
func Resolve(org, repo []byte) (*Result, error) {
	base := Defaults()
	locked := func(string) bool { return false }
	if org != nil {
		o, err := Parse(org)
		if err != nil {
			return nil, fmt.Errorf("org baseline: %w", err)
		}
		base = Overlay(base, o)
		if problems := check(base); len(problems) > 0 {
			return nil, fmt.Errorf("org baseline: %w", &Error{Problems: problems})
		}
		// Parse has already decoded org, so this can't fail.
		doc, _ := decodeYAML(org)
		obj, _ := doc.(map[string]any)
		locked = setBy(obj)
	}
	res := &Result{Policy: base}
	if repo == nil {
		return res, nil
	}
	r, err := Parse(repo)
	if err != nil {
		res.Triggers = []string{TriggerConfigInvalid}
		res.ConfigErr = err
		return res, nil
	}
	res.Policy, res.Weakenings = merge(base, r, locked)
	res.RepoExcludes = difference(res.Policy.Scoring.ExcludePaths, base.Scoring.ExcludePaths)
	if slices.ContainsFunc(res.Weakenings, func(w Weakening) bool { return !w.Applied }) {
		res.Triggers = []string{TriggerPolicyWeakeningAttempt}
	}
	return res, nil
}

// setBy returns a check for whether the org baseline doc sets the field at
// a JSON pointer, in the form Merge reports weakenings. It is built from the
// keys the org file actually holds, so a new setting is locked as soon as an
// org sets it, with no list to keep in step. A path is set when the file
// holds it or a value above it that is not an object (a whole list or a
// scalar). Two cases are not plain keys: a rule the org configures with
// anything but a description can't be switched off by a repo, and add_paths
// counts as setting paths.
func setBy(doc map[string]any) func(path string) bool {
	set := map[string]bool{}
	var walk func(at string, v any)
	walk = func(at string, v any) {
		obj, ok := v.(map[string]any)
		if !ok || len(obj) == 0 {
			set[at] = true
			return
		}
		for k, child := range obj {
			walk(at+"/"+k, child)
		}
	}
	walk("", doc)
	if triggers, ok := doc["triggers"].(map[string]any); ok {
		for id, v := range triggers {
			at := "/triggers/" + id
			t, _ := v.(map[string]any)
			if _, ok := t["add_paths"]; ok {
				set[at+"/paths"] = true
			}
			for k := range t {
				if k != "description" {
					set[at+"/enabled"] = true
				}
			}
		}
	}
	return func(path string) bool {
		for p := path; p != ""; p = p[:strings.LastIndex(p, "/")] {
			if set[p] {
				return true
			}
		}
		return false
	}
}

// Overlay applies a trusted layer (the org baseline) over base. The org may
// replace anything, including the placeholder reviewers in the defaults. Only
// fields the org sets change. Neither input is modified.
func Overlay(base, org *Policy) *Policy {
	out := clone(base)
	if org.Match.CaseSensitive != nil {
		out.Match.CaseSensitive = ptr(*org.Match.CaseSensitive)
	}
	setPtr(&out.Limits.MaxFileBytes, org.Limits.MaxFileBytes)
	setPtr(&out.Limits.MaxChangedFiles, org.Limits.MaxChangedFiles)
	setPtr(&out.Limits.MaxChangedLines, org.Limits.MaxChangedLines)

	for id, ot := range org.Triggers {
		bt := out.Triggers[id]
		if bt == nil {
			bt = &Trigger{}
			out.Triggers[id] = bt
		}
		if ot.Description != "" {
			bt.Description = ot.Description
		}
		setPtr(&bt.Enabled, ot.Enabled)
		if ot.Paths != nil {
			bt.Paths = slices.Clone(ot.Paths)
		}
		bt.Paths = union(bt.Paths, ot.AddPaths)
		if ot.Reviewers != nil {
			bt.Reviewers = slices.Clone(ot.Reviewers)
		}
		if ot.Risk != "" {
			bt.Risk = ot.Risk
		}
		setStr(&bt.CommentOnly, ot.CommentOnly)
	}
	out.Waivers = append(out.Waivers, cloneWaivers(org.Waivers)...)
	if org.CommentOnly.Risk != "" {
		out.CommentOnly.Risk = org.CommentOnly.Risk
	}

	if th := org.Scoring.Thresholds; th != nil {
		out.Scoring.Thresholds = &Thresholds{Medium: th.Medium, High: th.High}
	}
	for _, f := range factorsOf(&out.Scoring.Factors, &org.Scoring.Factors) {
		if len(f.over) > 0 {
			*f.dst = cloneBands(f.over)
		}
	}
	for _, of := range org.Scoring.Floors {
		i := floorIndex(out.Scoring.Floors, of)
		if i < 0 {
			out.Scoring.Floors = appendFloors(out.Scoring.Floors, []Floor{of})
			i = len(out.Scoring.Floors) - 1
		}
		out.Scoring.Floors[i].org = true
		out.Scoring.Floors[i].SkipTests = of.SkipTests
	}
	setPtr(&out.Scoring.RepoSkipTests, org.Scoring.RepoSkipTests)
	if org.Scoring.ExcludePaths != nil {
		out.Scoring.ExcludePaths = slices.Clone(org.Scoring.ExcludePaths)
	}
	setPtr(&out.Scoring.ExcludeLimits.MaxExcludedPercent, org.Scoring.ExcludeLimits.MaxExcludedPercent)
	setPtr(&out.Scoring.ExcludeLimits.MaxRepoPatterns, org.Scoring.ExcludeLimits.MaxRepoPatterns)

	setPtr(&out.AI.Enabled, org.AI.Enabled)
	setPtr(&out.AI.Required, org.AI.Required)
	setStr(&out.AI.Provider, org.AI.Provider)
	setStr(&out.AI.Model, org.AI.Model)
	setStr(&out.AI.Endpoint, org.AI.Endpoint)
	setInt(&out.AI.MaxInputTokens, org.AI.MaxInputTokens)
	setInt(&out.AI.TimeoutSeconds, org.AI.TimeoutSeconds)
	if org.AI.Allowed != nil {
		out.AI.Allowed = cloneSuppliers(org.AI.Allowed)
	}
	return out
}

// Merge applies a repo policy over base so the repo can only tighten (ADR
// 0010). Tightenings are applied. Anything that would loosen the baseline is
// left out and reported, field by field. Neither input is modified.
//
// What counts as tighter, per field:
//   - limits, thresholds, ai.max_input_tokens, ai.timeout_seconds: lower. A
//     smaller cap or threshold sends more changes to a human.
//   - risk floors: higher.
//   - case sensitivity: insensitive, which matches more paths.
//   - rule paths and reviewers: a superset. Paths are compared as written, so
//     a narrower glob is a removal even when it would match the same files.
//   - scoring bands: at least the baseline's points for every value.
//   - scoring floors: any floor can be added; none can be removed. skip_tests
//     on a floor is reported, and refused on an org floor or when
//     scoring.repo_skip_tests is false (ADR 0028).
//   - scoring.exclude_paths: added to the baseline's, never replacing it; each
//     pattern the baseline lacks is a loosening, since excluding hides it. A
//     pattern that names no literal directory, file name or extension is
//     refused, and so is each one past scoring.exclude_limits.max_repo_patterns.
//   - scoring.exclude_limits: lower. Raising one is refused even over the
//     defaults: only the org baseline decides how much a repo can leave out of
//     scoring (ADR 0037).
//   - rules: enabled, never disabled; new rules can be added.
//   - comment_only.risk: higher. A rule's comment_only: full, never back to
//     reduced (ADR 0027).
//   - ai: off is refused only when the baseline requires it. Where source
//     code is sent and which model runs are the org's decision (ADR 0025):
//     turning the AI on needs a provider the baseline approves; the provider,
//     model and endpoint must be the baseline's or allowed together by its
//     ai.allowed list; that list can only shrink. These refusals are never
//     applied, even over the defaults (see mergeSupplier).
//   - waivers: fewer. Each one a repo adds is a loosening of the rule it
//     names, refused where the repo couldn't switch that rule off.
func Merge(base, repo *Policy) (*Policy, []Weakening) {
	return merge(base, repo, func(string) bool { return true })
}

// merge is Merge where only the fields locked reports are held to tighten-only.
// A weakening of any other field is applied and reported as Applied.
func merge(base, repo *Policy, locked func(path string) bool) (*Policy, []Weakening) {
	out := clone(base)
	var ws []Weakening
	weaken := func(rule, path, format string, args ...any) bool {
		applied := !locked(path)
		ws = append(ws, Weakening{Rule: rule, Path: path, Message: fmt.Sprintf(format, args...), Applied: applied})
		return applied
	}
	// refuse reports a weakening that is never applied, whichever layer set
	// the field: where source code goes is the org's decision (ADR 0025).
	refuse := func(path, format string, args ...any) {
		ws = append(ws, Weakening{Path: path, Message: fmt.Sprintf(format, args...)})
	}

	// Case-insensitive matching is the stricter mode.
	if c := repo.Match.CaseSensitive; c != nil {
		if !*c || isTrue(base.Match.CaseSensitive) ||
			weaken("", "/match/case_sensitive", "case-sensitive matching misses paths the baseline matches") {
			out.Match.CaseSensitive = ptr(*c)
		}
	}

	lower(&out.Limits.MaxFileBytes, repo.Limits.MaxFileBytes, "/limits/max_file_bytes", weaken)
	lower(&out.Limits.MaxChangedFiles, repo.Limits.MaxChangedFiles, "/limits/max_changed_files", weaken)
	lower(&out.Limits.MaxChangedLines, repo.Limits.MaxChangedLines, "/limits/max_changed_lines", weaken)

	ids := make([]string, 0, len(repo.Triggers))
	for id := range repo.Triggers {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		rt := repo.Triggers[id]
		bt := out.Triggers[id]
		if bt == nil {
			out.Triggers[id] = &Trigger{
				Description: rt.Description,
				Enabled:     cloneBoolPtr(rt.Enabled),
				Paths:       union(nil, rt.Paths, rt.AddPaths),
				Reviewers:   slices.Clone(rt.Reviewers),
				Risk:        rt.Risk,
				CommentOnly: rt.CommentOnly,
			}
			continue
		}
		mergeTrigger(id, bt, rt, weaken)
	}

	if rth := repo.Scoring.Thresholds; rth != nil {
		if out.Scoring.Thresholds == nil {
			out.Scoring.Thresholds = &Thresholds{Medium: rth.Medium, High: rth.High}
		} else {
			m, h := ptr(out.Scoring.Thresholds.Medium), ptr(out.Scoring.Thresholds.High)
			lower(&m, ptr(rth.Medium), "/scoring/thresholds/medium", weaken)
			lower(&h, ptr(rth.High), "/scoring/thresholds/high", weaken)
			out.Scoring.Thresholds = &Thresholds{Medium: *m, High: *h}
		}
	}
	names := []string{"size", "files", "diffusion", "complexity_delta", "test_signal"}
	for i, f := range factorsOf(&out.Scoring.Factors, &repo.Scoring.Factors) {
		if len(f.over) == 0 {
			continue
		}
		if len(*f.dst) != 0 && !bandsDominate(f.over, *f.dst) &&
			!weaken("", "/scoring/factors/"+names[i], "gives some values fewer points than the baseline") {
			continue
		}
		*f.dst = cloneBands(f.over)
	}
	if r := repo.Scoring.RepoSkipTests; r != nil {
		if !*r || out.Scoring.RepoSkipTests == nil || *out.Scoring.RepoSkipTests ||
			weaken("", "/scoring/repo_skip_tests", "lets repos skip tests in floors the baseline forbids it for") {
			out.Scoring.RepoSkipTests = ptr(*r)
		}
	}
	mergeFloors(&out.Scoring, repo.Scoring.Floors, func(w Weakening) { ws = append(ws, w) }, refuse)
	mergeExcludes(&out.Scoring, repo.Scoring, weaken, refuse)

	if r := repo.CommentOnly.Risk; r != "" {
		if out.CommentOnly.Risk == "" || r.Rank() >= out.CommentOnly.Risk.Rank() ||
			weaken("", "/comment_only/risk", "lowers the risk of comment-only edits from %s to %s", out.CommentOnly.Risk, r) {
			out.CommentOnly.Risk = r
		}
	}

	mergeAI(&out.AI, base.AI, repo.AI, weaken, refuse)
	mergeWaivers(out, repo.Waivers, locked, func(w Weakening) { ws = append(ws, w) })
	return out, ws
}

// weakenFn reports a loosening and returns whether to apply it.
type weakenFn func(rule, path, format string, args ...any) bool

// mergeExcludes applies a repo's exclude limits and exclude_paths over out
// (ADR 0037). The limits can only go down. Each exclude pattern the baseline
// lacks is judged on its own, so one refused pattern leaves the rest in force
// (ADR 0019): a catch-all is refused, then each pattern past the cap, and the
// rest are loosenings that apply unless the baseline locks exclude_paths.
// Every baseline exclusion stays.
func mergeExcludes(out *Scoring, repo Scoring, weaken weakenFn, refuse refuseFn) {
	limits := []struct {
		dst  **int
		repo *int
		name string
	}{
		{&out.ExcludeLimits.MaxExcludedPercent, repo.ExcludeLimits.MaxExcludedPercent, "max_excluded_percent"},
		{&out.ExcludeLimits.MaxRepoPatterns, repo.ExcludeLimits.MaxRepoPatterns, "max_repo_patterns"},
	}
	for _, l := range limits {
		if l.repo == nil {
			continue
		}
		if *l.dst != nil && *l.repo > **l.dst {
			refuse("/scoring/exclude_limits/"+l.name, "raises %d to %d; only the org baseline can raise it", **l.dst, *l.repo)
			continue
		}
		*l.dst = ptr(*l.repo)
	}

	const at = "/scoring/exclude_paths"
	added := 0
	for _, p := range difference(repo.ExcludePaths, out.ExcludePaths) {
		if CatchAll(p) {
			refuse(at, "refuses %s: it names no directory, file name or extension, so it matches every path", p)
			continue
		}
		if limit := out.ExcludeLimits.MaxRepoPatterns; limit != nil && added >= *limit {
			refuse(at, "refuses %s: %s", p, patternCap(*limit))
			continue
		}
		if weaken("", at, "%s%s", excludeMessage, p) {
			out.ExcludePaths = append(out.ExcludePaths, p)
			added++
		}
	}
}

// excludeMessage starts the message of the weakening a repo exclude_paths
// pattern reports, before the pattern.
const excludeMessage = "excludes paths the baseline scores: "

func patternCap(limit int) string {
	if limit == 0 {
		return "the baseline forbids repo exclusions"
	}
	return fmt.Sprintf("the baseline caps repo exclude_paths patterns at %d", limit)
}

// CatchAll reports whether glob has no literal path segment and no literal
// file extension, so it matches paths whatever they are named: **, *, **/*,
// */**, **/*.* and the like (ADR 0037). A brace list of literals counts as
// literal, so **/*.{png,svg} is not a catch-all.
func CatchAll(glob string) bool {
	segs := strings.Split(glob, "/")
	for _, s := range segs {
		if literal(s) {
			return false
		}
	}
	// With no dot this checks the whole last segment again, which is not
	// literal by now.
	last := segs[len(segs)-1]
	return !literal(last[strings.LastIndex(last, ".")+1:])
}

// literal reports whether s, without brace and comma characters, is
// non-empty and has no wildcard or escape.
func literal(s string) bool {
	s = strings.NewReplacer("{", "", "}", "", ",", "").Replace(s)
	return s != "" && !strings.ContainsAny(s, `*?[\`)
}

func mergeTrigger(id string, out, repo *Trigger, weaken weakenFn) {
	at := "/triggers/" + id
	if repo.Enabled != nil {
		if *repo.Enabled || !out.IsEnabled() || weaken(id, at+"/enabled", "disables a baseline rule") {
			out.Enabled = ptr(*repo.Enabled)
		}
	}
	if repo.Paths != nil {
		if missing := difference(out.Paths, repo.Paths); len(missing) > 0 && weaken(id, at+"/paths", "removes baseline paths: %v", missing) {
			out.Paths = nil
		}
		out.Paths = union(out.Paths, repo.Paths)
	}
	out.Paths = union(out.Paths, repo.AddPaths)
	if repo.Reviewers != nil {
		if missing := difference(out.Reviewers, repo.Reviewers); len(missing) > 0 && weaken(id, at+"/reviewers", "removes baseline reviewers: %v", missing) {
			out.Reviewers = nil
		}
		out.Reviewers = union(out.Reviewers, repo.Reviewers)
	}
	if repo.Risk != "" {
		if out.Risk == "" || repo.Risk.Rank() >= out.Risk.Rank() ||
			weaken(id, at+"/risk", "lowers the risk floor from %s to %s", out.Risk, repo.Risk) {
			out.Risk = repo.Risk
		}
	}
	if repo.CommentOnly != "" {
		if repo.KeepsFullRisk() || !out.KeepsFullRisk() ||
			weaken(id, at+"/comment_only", "lowers comment-only edits below the rule's risk") {
			out.CommentOnly = repo.CommentOnly
		}
	}
	if out.Description == "" {
		out.Description = repo.Description
	}
}

// refuseFn reports a weakening that is never applied.
type refuseFn func(path, format string, args ...any)

func mergeAI(out *AI, base, repo AI, weaken weakenFn, refuse refuseFn) {
	if repo.Required != nil {
		if *repo.Required || !base.IsRequired() || weaken("", "/ai/required", "stops requiring the AI assessment") {
			out.Required = ptr(*repo.Required)
		}
	}
	if repo.Enabled != nil {
		if *repo.Enabled && !base.IsEnabled() && !base.HasSupplier() {
			refuse("/ai/enabled", "turns the AI on, but %s", noSupplier)
		} else if *repo.Enabled || !out.IsRequired() || !out.IsEnabled() ||
			weaken("", "/ai/enabled", "disables a required AI assessment") {
			out.Enabled = ptr(*repo.Enabled)
		}
	}
	mergeSupplier(out, base, repo, refuse)

	for _, f := range []struct {
		dst        *int
		base, repo int
		path       string
	}{
		{&out.MaxInputTokens, base.MaxInputTokens, repo.MaxInputTokens, "/ai/max_input_tokens"},
		{&out.TimeoutSeconds, base.TimeoutSeconds, repo.TimeoutSeconds, "/ai/timeout_seconds"},
	} {
		if f.repo == 0 {
			continue
		}
		v := ptr(f.base)
		if f.base == 0 {
			v = nil
		}
		lower(&v, ptr(f.repo), f.path, weaken)
		*f.dst = *v
	}
}

// lower sets *dst to repo when repo is not above it. A higher repo is
// reported, and applied only when weaken allows it. An unset repo value
// inherits; an unset base takes repo's.
func lower[T cmp.Ordered](dst **T, repo *T, path string, weaken weakenFn) {
	if repo == nil {
		return
	}
	if *dst != nil && *repo > **dst && !weaken("", path, "raises %v to %v", **dst, *repo) {
		return
	}
	*dst = ptr(*repo)
}

// bandsDominate reports whether repo gives at least as many points as base for
// every value. Both are step functions, so checking each breakpoint and the
// value after it covers every segment.
func bandsDominate(repo, base Bands) bool {
	values := []int{0}
	for _, bs := range []Bands{repo, base} {
		for _, b := range bs {
			if b.UpTo != nil {
				values = append(values, *b.UpTo, *b.UpTo+1)
			}
		}
	}
	for _, v := range values {
		if repo.Points(v) < base.Points(v) {
			return false
		}
	}
	return true
}

type factorPair struct {
	dst  *Bands
	over Bands
}

// factorsOf pairs each scoring factor in dst with its counterpart in over, in
// schema order.
func factorsOf(dst, over *Factors) []factorPair {
	return []factorPair{
		{&dst.Size, over.Size},
		{&dst.Files, over.Files},
		{&dst.Diffusion, over.Diffusion},
		{&dst.ComplexityDelta, over.ComplexityDelta},
		{&dst.TestSignal, over.TestSignal},
	}
}

func appendFloors(dst, add []Floor) []Floor {
	for _, f := range add {
		if floorIndex(dst, f) < 0 {
			dst = append(dst, Floor{Description: f.Description, Paths: slices.Clone(f.Paths), Risk: f.Risk, SkipTests: f.SkipTests, org: f.org})
		}
	}
	return dst
}

// floorIndex returns the index of the floor in floors with f's paths and
// risk, the identity a floor has across layers, or -1.
func floorIndex(floors []Floor, f Floor) int {
	return slices.IndexFunc(floors, func(e Floor) bool { return e.Risk == f.Risk && slices.Equal(e.Paths, f.Paths) })
}

// mergeFloors adds the repo's floors to out, which a repo may always do,
// and applies their skip_tests switches (ADR 0028). Skipping tests loosens
// a floor, so each switch turned on is reported as an applied weakening,
// which makes the change that adds it fire policy-loosening. It is refused,
// whichever layer set what, on a floor the org baseline set and whenever
// the org sets repo_skip_tests: false. A repo names an existing floor by
// repeating its paths and risk.
func mergeFloors(out *Scoring, repo []Floor, report func(Weakening), refuse refuseFn) {
	forbidden := out.RepoSkipTests != nil && !*out.RepoSkipTests
	for _, rf := range repo {
		i := floorIndex(out.Floors, rf)
		if i < 0 {
			out.Floors = append(out.Floors, Floor{Description: rf.Description, Paths: slices.Clone(rf.Paths), Risk: rf.Risk})
			i = len(out.Floors) - 1
		}
		fl := &out.Floors[i]
		if !rf.SkipTests || fl.SkipTests {
			continue
		}
		if forbidden {
			refuse("/scoring/floors", "floor %q can't skip tests: the org baseline forbids repos to", fl.Description)
			continue
		}
		if fl.org {
			refuse("/scoring/floors", "floor %q is the org baseline's, so a repo can't make it skip tests", fl.Description)
			continue
		}
		fl.SkipTests = true
		report(Weakening{Path: "/scoring/floors", Message: fmt.Sprintf("floor %q skips test files", fl.Description), Applied: true})
	}
}

// union appends each list's new items to a copy of base, keeping order.
func union(base []string, lists ...[]string) []string {
	out := slices.Clone(base)
	for _, l := range lists {
		for _, s := range l {
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

// difference returns the items of want that have is not.
func difference(want, have []string) []string {
	var out []string
	for _, s := range want {
		if !slices.Contains(have, s) {
			out = append(out, s)
		}
	}
	return out
}

func ptr[T any](v T) *T { return &v }

func isTrue(b *bool) bool { return b != nil && *b }

func clonePtr[T any](v *T) *T {
	if v == nil {
		return nil
	}
	return ptr(*v)
}

func cloneBoolPtr(b *bool) *bool {
	if b == nil {
		return nil
	}
	return ptr(*b)
}

func setPtr[T any](dst **T, src *T) {
	if src != nil {
		*dst = ptr(*src)
	}
}

func setStr(dst *string, src string) {
	if src != "" {
		*dst = src
	}
}

func setInt(dst *int, src int) {
	if src != 0 {
		*dst = src
	}
}

func cloneBands(b Bands) Bands {
	out := make(Bands, len(b))
	for i, band := range b {
		out[i] = Band{Points: band.Points}
		if band.UpTo != nil {
			out[i].UpTo = ptr(*band.UpTo)
		}
	}
	return out
}

// clone deep-copies a policy so layering never shares memory with its inputs.
func clone(p *Policy) *Policy {
	out := *p
	out.Match.CaseSensitive = cloneBoolPtr(p.Match.CaseSensitive)
	if p.Limits.MaxFileBytes != nil {
		out.Limits.MaxFileBytes = ptr(*p.Limits.MaxFileBytes)
	}
	if p.Limits.MaxChangedFiles != nil {
		out.Limits.MaxChangedFiles = ptr(*p.Limits.MaxChangedFiles)
	}
	if p.Limits.MaxChangedLines != nil {
		out.Limits.MaxChangedLines = ptr(*p.Limits.MaxChangedLines)
	}
	out.Triggers = make(map[string]*Trigger, len(p.Triggers))
	for id, t := range p.Triggers {
		c := *t
		c.Enabled = cloneBoolPtr(t.Enabled)
		c.Paths = slices.Clone(t.Paths)
		c.AddPaths = slices.Clone(t.AddPaths)
		c.Reviewers = slices.Clone(t.Reviewers)
		out.Triggers[id] = &c
	}
	if p.Scoring.Thresholds != nil {
		out.Scoring.Thresholds = ptr(*p.Scoring.Thresholds)
	}
	f := &out.Scoring.Factors
	for _, pair := range factorsOf(f, &p.Scoring.Factors) {
		*pair.dst = cloneBands(pair.over)
		if pair.over == nil {
			*pair.dst = nil
		}
	}
	out.Scoring.Floors = appendFloors([]Floor{}, p.Scoring.Floors)
	out.Scoring.RepoSkipTests = cloneBoolPtr(p.Scoring.RepoSkipTests)
	out.Scoring.ExcludePaths = slices.Clone(p.Scoring.ExcludePaths)
	out.Scoring.ExcludeLimits.MaxExcludedPercent = clonePtr(p.Scoring.ExcludeLimits.MaxExcludedPercent)
	out.Scoring.ExcludeLimits.MaxRepoPatterns = clonePtr(p.Scoring.ExcludeLimits.MaxRepoPatterns)
	out.AI.Enabled = cloneBoolPtr(p.AI.Enabled)
	out.AI.Required = cloneBoolPtr(p.AI.Required)
	out.AI.Allowed = cloneSuppliers(p.AI.Allowed)
	out.Waivers = cloneWaivers(p.Waivers)
	return &out
}
