package report

import (
	_ "embed" // the verdict JSON Schema
	"encoding/json"
	"io"

	"github.com/zendern/priskinator/internal/verdict"
)

// Schema is the value of the "schema" field in every JSON verdict. The schema
// rejects unknown fields, so once v1 is released any change to its fields,
// even a new optional one, needs a new version (ADR 0024).
const Schema = "priskinator.verdict/v1"

//go:embed verdict.v1.schema.json
var schemaJSON []byte

// SchemaJSON returns the JSON Schema that every JSON verdict validates
// against.
func SchemaJSON() []byte {
	return append([]byte(nil), schemaJSON...)
}

// The types below are the published JSON format, version 1. They are mapped
// from verdict.Verdict field by field in toJSON, so renaming or reshaping an
// internal type cannot change the output. Keep them in step with
// verdict.v1.schema.json; the tests check every output against it.

type jsonVerdict struct {
	Schema            string            `json:"schema"`
	Tool              jsonTool          `json:"tool"`
	BaseSHA           string            `json:"base_sha,omitempty"`
	MergeBaseSHA      string            `json:"merge_base_sha,omitempty"`
	HeadSHA           string            `json:"head_sha,omitempty"`
	Policy            *jsonPolicy       `json:"policy,omitempty"`
	Risk              string            `json:"risk"`
	HumanReview       string            `json:"human_review"`
	BotEligible       bool              `json:"bot_eligible"`
	ChangeClass       string            `json:"change_class,omitempty"`
	Triggers          []string          `json:"triggers"`
	TriggerRisks      map[string]string `json:"trigger_risks,omitempty"`
	RequiredReviewers []string          `json:"required_reviewers"`
	Descriptions      map[string]string `json:"descriptions,omitempty"`
	Reasons           []jsonReason      `json:"reasons"`
	NotEvaluated      []string          `json:"not_evaluated"`
	Evaluation        string            `json:"evaluation"`
	Score             *jsonScore        `json:"score,omitempty"`
	Error             string            `json:"error,omitempty"`
}

type jsonTool struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type jsonPolicy struct {
	SHA256     string `json:"sha256,omitempty"`
	OrgSHA256  string `json:"org_sha256,omitempty"`
	RepoSHA256 string `json:"repo_sha256,omitempty"`
}

type jsonReason struct {
	Rule   string `json:"rule"`
	File   string `json:"file,omitempty"`
	Detail string `json:"detail"`
}

type jsonScore struct {
	Points     int             `json:"points"`
	Tier       string          `json:"tier"`
	Risk       string          `json:"risk"`
	Thresholds *jsonThresholds `json:"thresholds,omitempty"`
	Factors    []jsonFactor    `json:"factors"`
	Floors     []jsonFloor     `json:"floors"`
	Excluded   []string        `json:"excluded"`
	Notes      []string        `json:"notes"`
}

type jsonThresholds struct {
	Medium int `json:"medium"`
	High   int `json:"high"`
}

type jsonFactor struct {
	Name     string `json:"name"`
	Measured bool   `json:"measured"`
	Value    int    `json:"value"`
	Points   int    `json:"points"`
	Band     string `json:"band,omitempty"`
	Detail   string `json:"detail"`
}

type jsonFloor struct {
	Description string   `json:"description"`
	Risk        string   `json:"risk"`
	Paths       []string `json:"paths"`
}

// writeJSON writes v as an indented v1 JSON verdict. Lists are never null and
// map keys are sorted, so the same verdict always gives the same bytes.
func writeJSON(w io.Writer, v verdict.Verdict) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(toJSON(withEmptyLists(v)))
}

// toJSON maps a verdict, whose lists are already non-nil, to the v1 format.
func toJSON(v verdict.Verdict) jsonVerdict {
	out := jsonVerdict{
		Schema:            Schema,
		Tool:              jsonTool{Name: "priskinator", Version: v.Inputs.ToolVersion},
		BaseSHA:           v.Inputs.Base,
		MergeBaseSHA:      v.Inputs.MergeBase,
		HeadSHA:           v.Inputs.Head,
		Risk:              string(v.Risk),
		HumanReview:       v.HumanReview,
		BotEligible:       v.BotEligible,
		ChangeClass:       v.ChangeClass,
		Triggers:          v.Triggers,
		RequiredReviewers: v.RequiredReviewers,
		Descriptions:      v.Descriptions,
		Reasons:           make([]jsonReason, 0, len(v.Reasons)),
		NotEvaluated:      v.NotEvaluated,
		Evaluation:        string(v.Evaluation),
		Error:             v.Error,
	}
	for _, id := range v.Triggers {
		if risk, ok := v.RuleRisks[id]; ok {
			if out.TriggerRisks == nil {
				out.TriggerRisks = map[string]string{}
			}
			out.TriggerRisks[id] = string(risk)
		}
	}
	if p := (jsonPolicy{SHA256: v.Inputs.PolicySHA256, OrgSHA256: v.Inputs.OrgPolicySHA256, RepoSHA256: v.Inputs.RepoPolicySHA256}); p != (jsonPolicy{}) {
		out.Policy = &p
	}
	for _, r := range v.Reasons {
		out.Reasons = append(out.Reasons, jsonReason(r))
	}
	if s := v.Score; s != nil {
		out.Score = &jsonScore{
			Points:   s.Points,
			Tier:     string(s.Tier),
			Risk:     string(s.Risk),
			Factors:  make([]jsonFactor, 0, len(s.Factors)),
			Floors:   make([]jsonFloor, 0, len(s.Floors)),
			Excluded: s.Excluded,
			Notes:    s.Notes,
		}
		if t := s.Thresholds; t != nil {
			out.Score.Thresholds = &jsonThresholds{Medium: t.Medium, High: t.High}
		}
		for _, f := range s.Factors {
			out.Score.Factors = append(out.Score.Factors, jsonFactor(f))
		}
		for _, fl := range s.Floors {
			out.Score.Floors = append(out.Score.Floors, jsonFloor{Description: fl.Description, Risk: string(fl.Risk), Paths: orEmpty(fl.Paths)})
		}
	}
	return out
}
