// Package policy loads, validates, and layers priskinator policy: built-in defaults, org baseline, then repo policy, where a repo can loosen the defaults but only tighten the org baseline (ADR 0010).
package policy

import (
	_ "embed"
	"slices"
)

// Version is the policy schema version this build reads.
const Version = 1

// MaxPolicyBytes caps the size of one policy file.
const MaxPolicyBytes = 1 << 20

// Triggers the policy layer itself can fire (ADR 0003, ADR 0010).
const (
	TriggerConfigInvalid          = "config-invalid"
	TriggerPolicyWeakeningAttempt = "policy-weakening-attempt"
)

//go:embed policy.v1.schema.json
var schemaJSON []byte

//go:embed defaults.yaml
var defaultsYAML []byte

// SchemaJSON returns the published JSON Schema for policy version 1.
func SchemaJSON() []byte { return slices.Clone(schemaJSON) }

// Risk is an ordinal risk level.
type Risk string

const (
	RiskLow    Risk = "low"
	RiskMedium Risk = "medium"
	RiskHigh   Risk = "high"
)

// Rank orders risks: low < medium < high. Unknown values rank highest, so a
// bad value can only make a verdict stricter.
func (r Risk) Rank() int {
	switch r {
	case RiskLow:
		return 0
	case RiskMedium:
		return 1
	default:
		return 2
	}
}

// MaxRisk returns the highest of the given risks, or low when none are given.
func MaxRisk(risks ...Risk) Risk {
	out := RiskLow
	for _, r := range risks {
		if r.Rank() > out.Rank() {
			out = r
		}
	}
	return out
}

// Policy is one policy layer, as written. Optional scalars are pointers so a
// layer can leave a field unset and inherit it.
type Policy struct {
	Version  int                 `yaml:"version"`
	Extends  string              `yaml:"extends"`
	Match    Match               `yaml:"match"`
	Limits   Limits              `yaml:"limits"`
	Triggers map[string]*Trigger `yaml:"triggers"`
	Scoring  Scoring             `yaml:"scoring"`
	AI       AI                  `yaml:"ai"`
	// CommentOnly sets how path rules treat changes that only edit inert
	// comments (ADR 0027).
	CommentOnly CommentOnly `yaml:"comment_only"`
	// Waivers are time-limited exceptions to rules (ADR 0045).
	Waivers []Waiver `yaml:"waivers,omitempty"`
}

// CommentOnly sets how path rules treat a file whose change only edits inert
// comments (ADR 0027).
type CommentOnly struct {
	// Risk is what a path rule fires at when every file it matched is
	// comment-only, unless the rule keeps its full risk. It never raises a
	// rule above its own risk. Empty means no reduction.
	Risk Risk `yaml:"risk"`
}

// Values of a rule's comment_only setting.
const (
	// CommentOnlyReduced, the default, fires the rule at comment_only.risk
	// when every file it matched is comment-only.
	CommentOnlyReduced = "reduced"
	// CommentOnlyFull keeps the rule's own risk for comment-only edits, for
	// rules where any edit matters.
	CommentOnlyFull = "full"
)

type Match struct {
	CaseSensitive *bool `yaml:"case_sensitive"`
}

type Limits struct {
	MaxFileBytes    *int64 `yaml:"max_file_bytes"`
	MaxChangedFiles *int   `yaml:"max_changed_files"`
	MaxChangedLines *int   `yaml:"max_changed_lines"`
}

// Trigger configures one mandatory-review rule (ADR 0006).
type Trigger struct {
	Description string   `yaml:"description"`
	Enabled     *bool    `yaml:"enabled"`
	Paths       []string `yaml:"paths"`
	AddPaths    []string `yaml:"add_paths"`
	Reviewers   []string `yaml:"reviewers"`
	Risk        Risk     `yaml:"risk"`
	// CommentOnly is "full" to keep the rule's risk for comment-only edits,
	// or "reduced" (the default when empty) to lower it to the policy's
	// comment_only.risk (ADR 0027).
	CommentOnly string `yaml:"comment_only"`
}

// IsEnabled reports whether the rule is on. Rules are on unless disabled.
func (t *Trigger) IsEnabled() bool { return t.Enabled == nil || *t.Enabled }

// KeepsFullRisk reports whether comment-only edits fire the rule at its own
// risk (comment_only: full).
func (t *Trigger) KeepsFullRisk() bool { return t.CommentOnly == CommentOnlyFull }

type Scoring struct {
	Thresholds    *Thresholds   `yaml:"thresholds"`
	Factors       Factors       `yaml:"factors"`
	Floors        []Floor       `yaml:"floors"`
	ExcludePaths  []string      `yaml:"exclude_paths"`
	ExcludeLimits ExcludeLimits `yaml:"exclude_limits"`
	// RepoSkipTests, when false, stops a repo policy from setting skip_tests
	// on any floor (ADR 0028). Unset means repos may.
	RepoSkipTests *bool `yaml:"repo_skip_tests"`
}

// ExcludeLimits bound what a repository can leave out of scoring through its
// repo policy's exclude_paths and its .gitattributes linguist marks (ADR
// 0037). A repo policy can lower them; only the org baseline can raise them.
type ExcludeLimits struct {
	// MaxExcludedPercent is the percentage of the files tracked at the base
	// commit that repo exclude_paths and linguist marks may cover together.
	// Unset means no limit.
	MaxExcludedPercent *int `yaml:"max_excluded_percent"`
	// MaxRepoPatterns caps how many exclude_paths patterns a repo policy may
	// add; 0 forbids repo exclusions. Unset means no cap.
	MaxRepoPatterns *int `yaml:"max_repo_patterns"`
}

// Thresholds are the total points at which the score tier becomes medium and high.
type Thresholds struct {
	Medium int `yaml:"medium" json:"medium"`
	High   int `yaml:"high" json:"high"`
}

// Factors map each scoring factor's raw value to points (ADR 0007).
type Factors struct {
	Size            Bands `yaml:"size"`
	Files           Bands `yaml:"files"`
	Diffusion       Bands `yaml:"diffusion"`
	ComplexityDelta Bands `yaml:"complexity_delta"`
	TestSignal      Bands `yaml:"test_signal"`
}

// Bands are ordered by UpTo; the last band has no UpTo and covers the rest.
type Bands []Band

type Band struct {
	UpTo   *int `yaml:"up_to"`
	Points int  `yaml:"points"`
}

// Points returns the points for a raw value.
func (b Bands) Points(value int) int {
	for _, band := range b {
		if band.UpTo == nil || value <= *band.UpTo {
			return band.Points
		}
	}
	return 0
}

// Floor sets a minimum risk for changes to its paths.
type Floor struct {
	Description string   `yaml:"description"`
	Paths       []string `yaml:"paths"`
	Risk        Risk     `yaml:"risk"`
	// SkipTests leaves out the files the engine identifies as tests by its
	// own fixed conventions, never paths a policy supplies (ADR 0028).
	SkipTests bool `yaml:"skip_tests"`
	// org marks a floor the org baseline set, which a repo can't loosen.
	org bool
}

// AI configures the optional AI assessment (ADR 0008). Only the org
// baseline can approve where source code is sent: a repo can enable the AI,
// or choose a provider, model or endpoint, only where the org allows it
// (ADR 0025).
type AI struct {
	Enabled        *bool  `yaml:"enabled"`
	Required       *bool  `yaml:"required"`
	Provider       string `yaml:"provider"`
	Model          string `yaml:"model"`
	Endpoint       string `yaml:"endpoint"`
	MaxInputTokens int    `yaml:"max_input_tokens"`
	TimeoutSeconds int    `yaml:"timeout_seconds"`
	// Allowed lists, per provider, the models and endpoints a repo may choose
	// instead of the defaults above. Set it in the org baseline; a repo can
	// only narrow it.
	Allowed []Supplier `yaml:"allowed"`
}

// Supplier is one provider an org approves, with the models a repo may run
// there and the endpoints it may send code to. Endpoints match exactly.
type Supplier struct {
	Provider  string   `yaml:"provider"`
	Models    []string `yaml:"models"`
	Endpoints []string `yaml:"endpoints"`
}

// HasSupplier reports whether the policy approves somewhere to send source
// code: a default provider, or providers a repo may pick from. Without one, a
// repo cannot turn the AI on (ADR 0025).
func (a AI) HasSupplier() bool { return a.Provider != "" || len(a.Allowed) > 0 }

// IsEnabled reports whether the AI assessment is on. It is off unless enabled.
func (a AI) IsEnabled() bool { return a.Enabled != nil && *a.Enabled }

// IsRequired reports whether the AI assessment is mandatory, so a repo cannot
// turn it off.
func (a AI) IsRequired() bool { return a.Required != nil && *a.Required }

// Defaults returns a fresh copy of the built-in defaults (ADR 0010, layer 1).
// Tests guarantee the embedded defaults validate.
func Defaults() *Policy {
	p, err := Parse(defaultsYAML)
	if err != nil {
		panic("built-in policy defaults: " + err.Error())
	}
	return p
}
