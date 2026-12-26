package evidence

import (
	"bytes"
	_ "embed" // the merge record JSON Schema
	"fmt"
	"time"
)

// MergeSchema is the value of the "schema" field in every merge record.
const MergeSchema = "priskinator.evidence.merge/v1"

//go:embed merge.v1.schema.json
var mergeSchemaJSON []byte

var mergeSchema = compileSchema(mergeSchemaJSON)

// MergeSchemaJSON returns the JSON Schema that every merge record validates
// against.
func MergeSchemaJSON() []byte {
	return bytes.Clone(mergeSchemaJSON)
}

// AccountType says what kind of account did something.
type AccountType string

const (
	AccountUser AccountType = "user"
	AccountBot  AccountType = "bot"
	// AccountUnknown is a commit author the host can't match to an account, or
	// an author on a host that doesn't mark its bots.
	AccountUnknown AccountType = "unknown"
)

// Whether a pull request's responsible user is known (ADR 0015).
const (
	responsibleAuthor     = "author"
	responsibleUnverified = "unverified"
)

// Account is an account on the git host.
type Account struct {
	// ID is the host's permanent ID for the account. A login can be renamed and
	// reused, and some hosts don't have one.
	ID string `json:"id,omitempty"`
	// Name is what people call the account, such as its login, or empty.
	Name string      `json:"name,omitempty"`
	Type AccountType `json:"type"`
}

// Approval is one approval that counted.
type Approval struct {
	Approver Account
	At       time.Time
	// HeadSHA is the head commit that was approved.
	HeadSHA string
	// Teams are the required teams the approver belonged to at the time.
	Teams []string
}

// Merge is what a merge record is made from.
type Merge struct {
	// Host, Repo and ChangeID are as in Evaluation. ChangeID is required.
	Host, Repo, ChangeID string
	At                   time.Time
	// MergedSHA is the commit on the target branch, and HeadSHA the pull
	// request's head when it merged.
	MergedSHA, HeadSHA string
	// Method is how it was merged, in the host's own words, or empty when the
	// host doesn't say.
	Method string
	// EvaluationID is the ID of the final evaluation record, or empty when the
	// pull request merged without one.
	EvaluationID  string
	Author        Account
	CommitAuthors []Account
	Approvals     []Approval
}

// jsonMerge is the stored format, version 1. Keep it in step with
// merge.v1.schema.json, which every record is checked against.
type jsonMerge struct {
	Schema          string         `json:"schema"`
	Host            string         `json:"host"`
	Repo            string         `json:"repo"`
	ChangeID        string         `json:"change_id"`
	MergedAt        string         `json:"merged_at"`
	MergedSHA       string         `json:"merged_sha"`
	MergeMethod     string         `json:"merge_method,omitempty"`
	HeadSHA         string         `json:"head_sha"`
	EvaluationID    string         `json:"evaluation_id,omitempty"`
	Author          Account        `json:"author"`
	ResponsibleUser string         `json:"responsible_user"`
	CommitAuthors   []Account      `json:"commit_authors"`
	Approvals       []jsonApproval `json:"approvals"`
}

type jsonApproval struct {
	Approver   Account  `json:"approver"`
	ApprovedAt string   `json:"approved_at"`
	HeadSHA    string   `json:"head_sha"`
	Teams      []string `json:"teams"`
}

// NewMerge encodes m as a record ready to store. The same input always gives
// the same record. An input the schema rejects is an error. A pull request a
// bot, or an account of unknown type, opened is recorded with its responsible user unverified (ADR 0015).
func NewMerge(m Merge) (Record, error) {
	doc := jsonMerge{
		Schema:          MergeSchema,
		Host:            m.Host,
		Repo:            m.Repo,
		ChangeID:        m.ChangeID,
		MergedAt:        timestamp(m.At),
		MergedSHA:       m.MergedSHA,
		MergeMethod:     m.Method,
		HeadSHA:         m.HeadSHA,
		EvaluationID:    m.EvaluationID,
		Author:          m.Author,
		ResponsibleUser: responsibleUnverified,
		// Appending to an empty list writes [] rather than null.
		CommitAuthors: append([]Account{}, m.CommitAuthors...),
		Approvals:     make([]jsonApproval, 0, len(m.Approvals)),
	}
	if m.Author.Type == AccountUser {
		doc.ResponsibleUser = responsibleAuthor
	}
	for _, a := range m.Approvals {
		doc.Approvals = append(doc.Approvals, jsonApproval{
			Approver:   a.Approver,
			ApprovedAt: timestamp(a.At),
			HeadSHA:    a.HeadSHA,
			Teams:      append([]string{}, a.Teams...),
		})
	}
	rec, err := newRecord(mergeSchema, m.Host, m.Repo, "merges", m.At, doc)
	if err != nil {
		return Record{}, fmt.Errorf("merge record: %w", err)
	}
	return rec, nil
}
