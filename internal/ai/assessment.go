package ai

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/zendern/priskinator/internal/policy"
)

// Assessment is what the model said about a change, in the shape of ADR 0008.
// Its text is untrusted: a pull request can influence it.
type Assessment struct {
	Risk policy.Risk `json:"risk"`
	// Escalate asks for a human review, with or without a trigger that says why.
	Escalate bool      `json:"escalate"`
	Triggers []Trigger `json:"triggers"`
	Findings []Finding `json:"findings"`
	Summary  string    `json:"summary"`
}

// Trigger is one reason the model gives for a human review.
type Trigger struct {
	// ID starts with "ai.", so it can't be taken for a policy rule.
	ID        string `json:"id"`
	Rationale string `json:"rationale"`
	// File is empty when the reason is about the whole change.
	File string `json:"file"`
	// Line is 0 when there is none.
	Line int `json:"line"`
}

// Finding is something the model wants a reviewer to look at.
type Finding struct {
	Category   string      `json:"category"`
	Severity   policy.Risk `json:"severity"`
	Confidence float64     `json:"confidence"`
	Rationale  string      `json:"rationale"`
	File       string      `json:"file"`
	Line       int         `json:"line"`
}

// assessmentSchema is both sent to the provider and checked here. It keeps to
// the keywords providers accept in an output schema, which leaves out number
// ranges and text lengths, so parse checks those itself.
//
//go:embed assessment.v1.schema.json
var assessmentSchema []byte

// maxProblems is how many schema errors one message lists.
const maxProblems = 3

var compiledSchema = compileSchema(assessmentSchema)

// compileSchema panics on a broken schema, which the tests would catch before
// a release.
func compileSchema(data []byte) *jsonschema.Schema {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	c := jsonschema.NewCompiler()
	const url = "assessment.json"
	if err = errors.Join(err, c.AddResource(url, doc)); err != nil {
		panic("AI assessment schema: " + err.Error())
	}
	return c.MustCompile(url)
}

// parse reads the model's output, strictly. Its errors say where the output is
// wrong and never repeat it, because it is untrusted and the error reaches the
// verdict.
func parse(output []byte) (Assessment, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(output))
	if err != nil {
		return Assessment{}, errors.New("not a single JSON document")
	}
	if err := compiledSchema.Validate(doc); err != nil {
		return Assessment{}, describe(err)
	}
	var a Assessment
	if err := json.Unmarshal(output, &a); err != nil {
		return Assessment{}, errors.New("a line number is not a plain integer in range")
	}
	for i, t := range a.Triggers {
		if t.Line < 0 {
			return Assessment{}, fmt.Errorf("/triggers/%d/line is negative", i)
		}
		if t.Rationale == "" {
			return Assessment{}, fmt.Errorf("/triggers/%d/rationale is empty", i)
		}
	}
	for i, f := range a.Findings {
		if f.Line < 0 {
			return Assessment{}, fmt.Errorf("/findings/%d/line is negative", i)
		}
		if f.Confidence < 0 || f.Confidence > 1 {
			return Assessment{}, fmt.Errorf("/findings/%d/confidence is not between 0 and 1", i)
		}
		if f.Category == "" || f.Rationale == "" {
			return Assessment{}, fmt.Errorf("/findings/%d has an empty category or rationale", i)
		}
	}
	return a, nil
}

// describe names each place where the output breaks the schema and the keyword
// it breaks. The schema allows no other property names, so a path holds only
// names from the schema and positions.
func describe(err error) error {
	var invalid *jsonschema.ValidationError
	if !errors.As(err, &invalid) {
		return errors.New("could not be checked against the schema")
	}
	var problems []string
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) == 0 {
			problems = append(problems, fmt.Sprintf("/%s fails %s",
				strings.Join(e.InstanceLocation, "/"), strings.Join(e.ErrorKind.KeywordPath(), "/")))
		}
		for _, c := range e.Causes {
			walk(c)
		}
	}
	walk(invalid)
	slices.Sort(problems)
	if extra := len(problems) - maxProblems; extra > 0 {
		problems = append(problems[:maxProblems], fmt.Sprintf("and %d more", extra))
	}
	return errors.New(strings.Join(problems, "; "))
}
