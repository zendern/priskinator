package evidence

import (
	"bytes"
	_ "embed" // the evaluation record JSON Schema
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/zendern/priskinator/internal/report"
	"github.com/zendern/priskinator/internal/verdict"
)

// EvaluationSchema is the value of the "schema" field in every evaluation
// record.
const EvaluationSchema = "priskinator.evidence.evaluation/v1"

//go:embed evaluation.v1.schema.json
var evaluationSchemaJSON []byte

var evaluationSchema = compileSchema(evaluationSchemaJSON)

// EvaluationSchemaJSON returns the JSON Schema that every evaluation record
// validates against. The verdict inside follows report.SchemaJSON.
func EvaluationSchemaJSON() []byte {
	return bytes.Clone(evaluationSchemaJSON)
}

// Evaluation is what an evaluation record is made from.
type Evaluation struct {
	// Host is the git host's name, such as github.com. With Repo it says which
	// repository this is: two hosts can both have an acme/app.
	Host string
	// Repo is the repository's path on the host, such as owner/name.
	Repo string
	// ChangeID is the host's own ID for the pull request, merge request or
	// change, or empty for none.
	ChangeID string
	// At is when the evaluation ran. It is recorded in UTC to the second.
	At time.Time
	// Run says where the evaluation ran. The zero value leaves it out.
	Run Run
	// ImageDigest is the digest of the container image that ran the
	// evaluation, or empty.
	ImageDigest string
	// PolicySource says where the org baseline came from, or is empty.
	PolicySource string
	// Verdict is the result, computed or failed.
	Verdict verdict.Verdict
}

// jsonEvaluation is the stored format, version 1. Keep it in step with
// evaluation.v1.schema.json, which every record is checked against.
type jsonEvaluation struct {
	Schema       string          `json:"schema"`
	Host         string          `json:"host"`
	Repo         string          `json:"repo"`
	ChangeID     string          `json:"change_id,omitempty"`
	EvaluatedAt  string          `json:"evaluated_at"`
	Run          Run             `json:"run,omitzero"`
	ImageDigest  string          `json:"image_digest,omitempty"`
	PolicySource string          `json:"policy_source,omitempty"`
	DiffSHA256   string          `json:"diff_sha256,omitempty"`
	Verdict      json.RawMessage `json:"verdict"`
}

// NewEvaluation encodes e as a record ready to store. The same input always
// gives the same record. An input the schema rejects is an error.
func NewEvaluation(e Evaluation) (Record, error) {
	var v bytes.Buffer
	writeErr := report.Write(&v, report.JSON, e.Verdict)
	rec, err := newRecord(evaluationSchema, e.Host, e.Repo, "evaluations", e.At, jsonEvaluation{
		Schema:       EvaluationSchema,
		Host:         e.Host,
		Repo:         e.Repo,
		ChangeID:     e.ChangeID,
		EvaluatedAt:  timestamp(e.At),
		Run:          e.Run,
		ImageDigest:  e.ImageDigest,
		PolicySource: e.PolicySource,
		DiffSHA256:   e.Verdict.Inputs.DiffSHA256,
		Verdict:      v.Bytes(),
	})
	if err := errors.Join(writeErr, err); err != nil {
		return Record{}, fmt.Errorf("evaluation record: %w", err)
	}
	return rec, nil
}
