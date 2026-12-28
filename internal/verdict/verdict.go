package verdict

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/codeowners"
	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/scoring"
	"github.com/zendern/priskinator/internal/triggers"
)

// Triggers the verdict itself can fire (ADR 0003), alongside the rule IDs
// from triggers and the policy layer's config-invalid and
// policy-weakening-attempt.
const (
	TriggerEvaluationError = "evaluation-error"
	TriggerOversize        = "oversize"
	TriggerAIUnavailable   = "ai-unavailable"
	// TriggerContentUnavailable fires when the content rules could not run,
	// such as a missing or mismatched ast-grep, so the rules they cover were
	// not checked (ADR 0026), or when they skipped a file too large to read
	// (ADR 0041).
	TriggerContentUnavailable = "content-unavailable"
	// TriggerPolicyLoosening fires when the change's own policy file loosens
	// a field the base policy does not, so a human sees the loosening before it
	// takes effect (ADR 0010).
	TriggerPolicyLoosening = "policy-loosening"
)

var errNoPolicy = errors.New("no base policy to evaluate against")

// Evaluation is how completely the verdict was computed.
type Evaluation string

const (
	EvaluationOK       Evaluation = "ok"
	EvaluationDegraded Evaluation = "degraded"
	EvaluationError    Evaluation = "error"
)

// Human review requirements. Optional is reserved for change classes enabled
// under ADR 0004 option B, and none can be enabled yet.
const (
	HumanReviewRequired = "required"
	HumanReviewOptional = "optional"
)

// Verdict is the outcome of one evaluation, in the shape of ADR 0003. It is
// the engine's internal result: the published JSON format is internal/report's
// versioned output types, mapped from it field by field, so a refactor here
// cannot change what readers of the JSON see.
type Verdict struct {
	// Inputs identifies what the verdict was computed from.
	Inputs      Inputs
	Risk        policy.Risk
	HumanReview string
	// BotEligible and ChangeClass are computed and recorded but never acted on
	// under ADR 0004 option A.
	BotEligible bool
	ChangeClass string
	Triggers    []string
	// RuleRisks is the risk each fired trigger fired at, plus RuleFloor when a
	// scoring floor raised the score's risk. The verdict JSON records the
	// triggers' risks here and each floor's under the score.
	RuleRisks         map[string]policy.Risk
	RequiredReviewers []string
	// CodeOwners are the owners of the changed files, from the base commit's
	// CODEOWNERS (ADR 0044). The engine fills it in; the gate counts approvals
	// with it, and the verdict JSON leaves it out.
	CodeOwners []codeowners.Owned
	// Descriptions give the policy's description of each fired or
	// unevaluated rule that has one, so a report can say what the rule is for.
	Descriptions map[string]string
	Reasons      []Reason
	Evaluation   Evaluation
	// NotEvaluated lists, sorted, the enabled rules no engine evaluated yet
	// (triggers.Unevaluated), so a reader does not take them as covered. Nil
	// when evaluation failed.
	NotEvaluated []string
	// Score is the scoring breakdown, nil when evaluation failed.
	Score *scoring.Result
	// Error says why evaluation failed or was degraded.
	Error string
}

// Inputs identifies what a verdict was computed from, so a stored verdict can
// be tied to its commits, policy and tool (ADR 0003 reproducibility, ADR 0009).
// A field is empty when evaluation failed before it was known.
type Inputs struct {
	// ToolVersion is the priskinator version that computed the verdict.
	ToolVersion string
	// Base and Head are the full commit IDs compared.
	Base, Head string
	// MergeBase is the full ID of the commit the change was measured from when
	// that is not Base itself but a merge base with Head: Base's, or for a
	// stacked pull request that of the one below it. Empty otherwise.
	MergeBase string
	// PolicySHA256 is the hex SHA-256 of the effective policy (see
	// internal/engine).
	PolicySHA256 string
	// OrgPolicySHA256 and RepoPolicySHA256 are the hex SHA-256 of the org
	// baseline and the base commit's repo policy as read, empty when there is
	// none. The effective policy alone doesn't fix the verdict: which layer set
	// a value decides whether a loosening is applied or refused (ADR 0020).
	OrgPolicySHA256, RepoPolicySHA256 string
	// DiffSHA256 is the hex SHA-256 of the diff that was evaluated (see
	// internal/changeset). The evidence record stores it; the verdict JSON
	// leaves it out, since the commits already name the change.
	DiffSHA256 string
}

// RuleFloor names a scoring floor in a verdict's reasons and RuleRisks: floors
// have a description but no ID.
const RuleFloor = "floor"

// RuleWaiver names a waiver in a verdict's reasons: one that kept a rule from
// firing for a file, or one that would have but doesn't apply (ADR 0045).
const RuleWaiver = "waiver"

// waiverWarnDays is how long before a waiver's last day its reason counts down.
const waiverWarnDays = 14

// waiverDetail says what w did, with who answers for it and until when.
func waiverDetail(w triggers.Waived, now time.Time) string {
	left := w.Waiver.DaysLeft(now)
	if left < 0 {
		return fmt.Sprintf("%s for %s expired on %s", w.Waiver.ID, w.Waiver.Rule, w.Waiver.Expires)
	}
	if !w.Active {
		return fmt.Sprintf("%s for %s does not apply: it expires on %s, more than %d days ahead", w.Waiver.ID, w.Waiver.Rule, w.Waiver.Expires, policy.MaxWaiverDays)
	}
	soon := ""
	if left <= waiverWarnDays {
		soon = fmt.Sprintf(", %d days left", left)
	}
	return fmt.Sprintf("%s waives %s until %s%s (owner %s): %s", w.Waiver.ID, w.Waiver.Rule, w.Waiver.Expires, soon, w.Waiver.Owner, w.Waiver.Justification)
}

// Reason is one thing that contributed to the verdict, with its evidence.
type Reason struct {
	Rule   string
	File   string
	Detail string
}

// AI is the optional AI assessment as data (ADR 0008). Runs holds every
// successful run for the current head SHA, so escalations are sticky: the
// verdict takes the highest risk and every finding across them, and a later,
// calmer run cannot remove an earlier escalation (ADR 0003).
type AI struct {
	Enabled bool
	Runs    []AIRun
	// Err is the latest failure when no run succeeded.
	Err error
}

// AIRun is one successful AI assessment.
type AIRun struct {
	Risk     policy.Risk
	Findings []AIFinding
}

// AIFinding is a trigger the AI raised. It requires human review like any
// other trigger.
type AIFinding struct {
	Rule   string
	Detail string
}

// Input is everything one evaluation reads, all of it data.
type Input struct {
	// Policy is the effective base-branch policy (policy.Resolve).
	Policy    *policy.Result
	ChangeSet changeset.ChangeSet
	// Generated is the base branch's linguist-generated and vendored paths.
	Generated scoring.Generated
	// Proposed holds what the change's repo policy loosens that the base's
	// does not, when the change edits it. Each one fires policy-loosening.
	// When the change deletes the repo policy or makes it invalid, it holds
	// the repo rules that stop applying (policy.Loosenings).
	Proposed []policy.Weakening
	// Head says whether the change deletes the repo policy or makes it
	// invalid.
	Head HeadPolicy
	// Content is the content rules' result, run outside Evaluate.
	Content Content
	AI      AI
	// Now decides which waivers apply (ADR 0045). With the zero time none do.
	Now time.Time
}

// Content is the content rules' result as data (ADR 0026): the engine runs
// ast-grep outside Evaluate, so the verdict runs no programs and its tests
// need no ast-grep, the same way the AI result comes in (ADR 0008).
type Content struct {
	// Covered lists the rules the content engine checked this change for, so
	// the verdict stops listing them as not checked yet. It counts only when
	// Err is nil.
	Covered []string
	// Findings are the matches on added lines. They fire like path rules.
	Findings []triggers.Finding
	// Err says why the content rules could not run. The verdict is then
	// degraded and fires content-unavailable at high risk: a rule that
	// couldn't run is not a rule that found nothing (ADR 0003).
	Err error
	// Unread lists the files a content check skipped. It still ran over the
	// others, so its Findings count, but the verdict is degraded and fires content-unavailable at high risk, naming each file
	// (ADR 0041).
	Unread []UnreadFile
}

// UnreadFile is a changed file the content rules skipped, and why.
type UnreadFile struct {
	Path   string
	Reason string
}

// HeadPolicy is what the change does to the repo policy file, beyond editing
// it.
type HeadPolicy struct {
	// Path is the repo policy file, named in the verdict's reasons.
	Path string
	// Deleted is true when the change deletes the repo policy.
	Deleted bool
	// Err is why the head's repo policy is invalid, when it is. Every later
	// change would ignore it and fire config-invalid.
	Err error
}

// EvaluationFailed reports whether the verdict is an evaluation error rather
// than a computed result, the case a command exits non-zero for.
func (v Verdict) EvaluationFailed() bool {
	return v.Evaluation == EvaluationError
}

// Failed is the verdict when evaluation could not run: an engine error, an
// unreadable diff, or a missing base policy. It is high risk and needs a
// human (ADR 0003). A nil err still fails closed rather than panicking.
func Failed(err error) Verdict {
	msg := "evaluation failed"
	if err != nil {
		msg = err.Error()
	}
	return Verdict{
		Risk:        policy.RiskHigh,
		HumanReview: HumanReviewRequired,
		Triggers:    []string{TriggerEvaluationError},
		RuleRisks:   map[string]policy.Risk{TriggerEvaluationError: policy.RiskHigh},
		Reasons:     []Reason{{Rule: TriggerEvaluationError, Detail: msg}},
		Evaluation:  EvaluationError,
		Error:       msg,
	}
}

// Evaluate combines the mandatory triggers, the risk score, and the optional AI
// result into a verdict. The deterministic result is the floor; the AI can only
// raise risk and add triggers.
func Evaluate(in Input) Verdict {
	if in.Policy == nil || in.Policy.Policy == nil {
		return Failed(errNoPolicy)
	}
	p := in.Policy.Policy
	v := Verdict{Risk: policy.RiskLow, HumanReview: HumanReviewRequired, Evaluation: EvaluationOK}
	b := builder{v: &v}

	hits := slices.Concat(triggers.Evaluate(p, in.ChangeSet), triggers.ContentHits(p, in.Content.Findings))
	hits, waived := triggers.Waive(p, hits, in.Now)
	for _, h := range hits {
		b.fire(h.Rule, h.Risk, h.Reviewers)
		for _, e := range h.Files {
			b.reason(h.Rule, e.Path, e.Reason)
		}
	}
	for _, w := range waived {
		b.reason(RuleWaiver, w.Path, waiverDetail(w, in.Now))
	}
	if in.Content.Err != nil {
		b.degrade(TriggerContentUnavailable, "", policy.RiskHigh, "content rules did not run: "+in.Content.Err.Error())
	}
	for _, f := range in.Content.Unread {
		b.degrade(TriggerContentUnavailable, f.Path, policy.RiskHigh, "content rules skipped a file: "+f.Reason)
	}

	for _, id := range in.Policy.Triggers {
		b.fire(id, policy.RiskHigh, nil)
	}
	if in.Policy.ConfigErr != nil {
		b.reason(policy.TriggerConfigInvalid, "", "repo policy ignored: "+in.Policy.ConfigErr.Error())
	}
	// An applied weakening is already merged and was called out by the PR
	// that added it, so only the ones the baseline blocked are reasons here.
	for _, w := range in.Policy.Weakenings {
		if w.Applied {
			continue
		}
		b.reason(policy.TriggerPolicyWeakeningAttempt, w.Path, w.Message)
	}
	if in.Head.Err != nil {
		// An invalid policy is ignored by every later change, so the repo's
		// own rules stop applying whether or not any is tighter: fail closed.
		b.fire(TriggerPolicyLoosening, policy.RiskHigh, nil)
		b.reason(TriggerPolicyLoosening, in.Head.Path, "makes the repo policy invalid, so later changes ignore it: "+in.Head.Err.Error())
	} else if in.Head.Deleted && len(in.Proposed) > 0 {
		b.reason(TriggerPolicyLoosening, in.Head.Path, "deletes the repo policy; the repo rules below stop applying")
	}
	for _, w := range in.Proposed {
		b.fire(TriggerPolicyLoosening, policy.RiskHigh, nil)
		b.reason(TriggerPolicyLoosening, w.Path, w.Message)
	}

	v.NotEvaluated = triggers.Unevaluated(p)
	if in.Content.Err == nil {
		v.NotEvaluated = slices.DeleteFunc(v.NotEvaluated, func(id string) bool {
			return slices.Contains(in.Content.Covered, id)
		})
	}

	score := scoring.Score(p, in.ChangeSet, in.Generated)
	v.Score = &score
	by := "" // the points alone are not a rule
	if score.Risk != score.Tier {
		by = RuleFloor
	}
	b.raise(by, score.Risk)
	for _, fl := range score.Floors {
		for _, path := range fl.Paths {
			b.reason(RuleFloor, path, string(fl.Risk)+" floor: "+fl.Description)
		}
	}
	for _, f := range score.Factors {
		if f.Points > 0 {
			b.reason("score."+f.Name, "", f.Detail)
		}
	}

	// The caps count what scoring counts, so excluded lockfiles and generated
	// code don't make a dependency bump oversize.
	oversize := over(p.Limits.MaxChangedFiles, factorValue(score, scoring.FactorFiles), "changed files")
	oversize = append(oversize, over(p.Limits.MaxChangedLines, factorValue(score, scoring.FactorSize), "changed lines")...)
	for _, o := range oversize {
		b.fire(TriggerOversize, policy.RiskHigh, nil)
		b.reason(TriggerOversize, "", o)
	}

	// An oversize change skips the AI rather than degrading the evaluation.
	if in.AI.Enabled && len(oversize) == 0 {
		b.ai(in.AI)
	}

	slices.Sort(v.Triggers)
	for _, id := range slices.Concat(v.Triggers, v.NotEvaluated) {
		if t := p.Triggers[id]; t != nil && t.Description != "" {
			if v.Descriptions == nil {
				v.Descriptions = map[string]string{}
			}
			v.Descriptions[id] = t.Description
		}
	}
	v.BotEligible = eligible(v)
	return v
}

// eligible applies the ADR 0004 option B conditions. No change class can be
// matched yet, so it is always false; the other conditions are checked first
// so they stay tested when classes arrive.
func eligible(v Verdict) bool {
	if v.Risk != policy.RiskLow || len(v.Triggers) > 0 || v.Evaluation != EvaluationOK {
		return false
	}
	// A waived rule would have asked for a person, so a bot can't approve.
	if slices.ContainsFunc(v.Reasons, func(r Reason) bool { return r.Rule == RuleWaiver }) {
		return false
	}
	return v.ChangeClass != ""
}

type builder struct {
	v *Verdict
}

// raise lifts the verdict's risk to r and records it for by, the rule behind it,
// if any. A risk the verdict can't name, such
// as a custom rule that sets none, counts as high, so the verdict always
// carries low, medium or high (ADR 0003, fail closed).
func (b builder) raise(by string, r policy.Risk) {
	if r != policy.RiskLow && r != policy.RiskMedium {
		r = policy.RiskHigh
	}
	b.v.Risk = policy.MaxRisk(b.v.Risk, r)
	if by == "" {
		return
	}
	if b.v.RuleRisks == nil {
		b.v.RuleRisks = map[string]policy.Risk{}
	}
	// Two engines can fire one rule; it keeps the higher risk.
	if have, ok := b.v.RuleRisks[by]; ok {
		r = policy.MaxRisk(have, r)
	}
	b.v.RuleRisks[by] = r
}

func (b builder) fire(id string, r policy.Risk, reviewers []string) {
	if !slices.Contains(b.v.Triggers, id) {
		b.v.Triggers = append(b.v.Triggers, id)
	}
	b.raise(id, r)
	for _, rv := range reviewers {
		if !slices.Contains(b.v.RequiredReviewers, rv) {
			b.v.RequiredReviewers = append(b.v.RequiredReviewers, rv)
		}
	}
}

func (b builder) reason(rule, file, detail string) {
	b.v.Reasons = append(b.v.Reasons, Reason{Rule: rule, File: file, Detail: detail})
}

// degrade marks the evaluation degraded by rule, at risk r, adding detail to
// the verdict's error after any earlier one. file is the file at fault, or
// empty when it isn't one file.
func (b builder) degrade(rule, file string, r policy.Risk, detail string) {
	b.v.Evaluation = EvaluationDegraded
	if b.v.Error != "" {
		b.v.Error += "; "
	}
	b.v.Error += detail
	b.fire(rule, r, nil)
	b.reason(rule, file, detail)
}

func (b builder) ai(ai AI) {
	if len(ai.Runs) == 0 {
		detail := "AI assessment did not return a result"
		if ai.Err != nil {
			detail += ": " + ai.Err.Error()
		}
		b.degrade(TriggerAIUnavailable, "", policy.RiskLow, detail)
		return
	}
	for _, run := range ai.Runs {
		b.raise("", run.Risk)
		for _, f := range run.Findings {
			b.fire(f.Rule, policy.RiskLow, nil)
			b.reason(f.Rule, "", f.Detail)
		}
	}
}

func factorValue(r scoring.Result, name string) int {
	value := 0
	for _, f := range r.Factors {
		if f.Name == name {
			value = f.Value
		}
	}
	return value
}

// over describes value exceeding limit, or returns nothing when it does not.
func over(limit *int, value int, what string) []string {
	if limit == nil || value <= *limit {
		return nil
	}
	return []string{fmt.Sprintf("%d %s, over the limit of %d", value, what, *limit)}
}
