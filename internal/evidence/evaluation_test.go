package evidence

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/report"
	"github.com/zendern/priskinator/internal/scoring"
	"github.com/zendern/priskinator/internal/verdict"
)

var update = flag.Bool("update", false, "rewrite golden files")

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, got, 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s mismatch (run go test -update to accept)\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

// fullEvaluation sets every field, with a time outside UTC and below the
// second to show that both are normalized.
func fullEvaluation() Evaluation {
	return Evaluation{
		Host:         "github.com",
		Repo:         "acme/.github",
		ChangeID:     "7",
		At:           time.Date(2026, 12, 24, 23, 30, 5, 999, time.FixedZone("", -2*60*60)),
		Run:          DetectRun(func(k string) string { return githubActions[k] }),
		ImageDigest:  "sha256:" + strings.Repeat("1", 64),
		PolicySource: "acme/priskinator-policy@" + strings.Repeat("2", 40),
		Verdict: verdict.Verdict{
			Inputs: verdict.Inputs{
				ToolVersion:  "1.2.3",
				Base:         strings.Repeat("a", 40),
				Head:         strings.Repeat("b", 40),
				PolicySHA256: strings.Repeat("c", 64),
				DiffSHA256:   strings.Repeat("d", 64),
			},
			Risk:        policy.RiskLow,
			HumanReview: verdict.HumanReviewRequired,
			Evaluation:  verdict.EvaluationOK,
			Score:       &scoring.Result{Tier: policy.RiskLow, Risk: policy.RiskLow},
		},
	}
}

func mustEvaluation(t *testing.T, e Evaluation) Record {
	t.Helper()
	r, err := NewEvaluation(e)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func validate(t *testing.T, schema, doc []byte) {
	t.Helper()
	var inst any
	if err := json.Unmarshal(doc, &inst); err != nil {
		t.Fatal(err)
	}
	if err := compileSchema(schema).Validate(inst); err != nil {
		t.Errorf("does not match its schema: %v\n%s", err, doc)
	}
}

func TestNewEvaluation(t *testing.T) {
	failed := fullEvaluation()
	failed.ChangeID, failed.Run, failed.ImageDigest, failed.PolicySource = "", Run{}, "", ""
	failed.Verdict = verdict.Failed(errors.New("git failed"))

	for name, e := range map[string]Evaluation{"evaluation.json": fullEvaluation(), "evaluation-failed.json": failed} {
		t.Run(name, func(t *testing.T) {
			r := mustEvaluation(t, e)
			golden(t, name, r.Data)

			sum := sha256.Sum256(r.Data)
			if want := "20261225T013005Z-" + hex.EncodeToString(sum[:]); r.ID != want {
				t.Errorf("ID = %s, want %s", r.ID, want)
			}
			if want := "github.com/acme/.github/evaluations/" + r.ID + ".json"; r.Key != want {
				t.Errorf("Key = %s, want %s", r.Key, want)
			}

			validate(t, EvaluationSchemaJSON(), r.Data)
			var doc struct{ Verdict json.RawMessage }
			if err := json.Unmarshal(r.Data, &doc); err != nil {
				t.Fatal(err)
			}
			validate(t, report.SchemaJSON(), doc.Verdict)

			var printed, embedded bytes.Buffer
			if err := report.Write(&printed, report.JSON, e.Verdict); err != nil {
				t.Fatal(err)
			}
			if err := json.Indent(&embedded, doc.Verdict, "", "  "); err != nil {
				t.Fatal(err)
			}
			if got, want := embedded.String(), strings.TrimSpace(printed.String()); got != want {
				t.Errorf("embedded verdict differs from the printed one:\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func TestEvaluationIsReproducible(t *testing.T) {
	a, b := mustEvaluation(t, fullEvaluation()), mustEvaluation(t, fullEvaluation())
	if a.ID != b.ID || !bytes.Equal(a.Data, b.Data) {
		t.Errorf("same input gave %s and %s", a.ID, b.ID)
	}
	later := fullEvaluation()
	later.At = later.At.Add(time.Second)
	if c := mustEvaluation(t, later); c.ID <= a.ID {
		t.Errorf("a later record's ID %s does not sort after %s", c.ID, a.ID)
	}
}

// TestEvaluationKeepsHostsApart checks repositories from other hosts, and that
// the same repository path on two hosts gets two folders.
func TestEvaluationKeepsHostsApart(t *testing.T) {
	for _, tt := range []struct{ host, repo, change string }{
		{"github.com", "acme/app", "12"},
		{"gitlab.com", "acme/app", "12"},
		{"gitlab.example.com", "group/subgroup/app", "12"},
		{"git", "~ana/app", "12"},
		{"dev.azure.com", "acme/My%20Project/app", "12"},
		{"gerrit.example.com", "acme/app", "I8473b95934b5732ac55d26311a706c9c2bde9940"},
	} {
		e := fullEvaluation()
		e.Host, e.Repo, e.ChangeID = tt.host, tt.repo, tt.change
		r := mustEvaluation(t, e)
		if want := tt.host + "/" + tt.repo + "/evaluations/" + r.ID + ".json"; r.Key != want {
			t.Errorf("Key = %s, want %s", r.Key, want)
		}
	}
}

func TestNewEvaluationRejects(t *testing.T) {
	tests := map[string]func(*Evaluation){
		"no time":              func(e *Evaluation) { e.At = time.Time{} },
		"no repo":              func(e *Evaluation) { e.Repo = "" },
		"repo without owner":   func(e *Evaluation) { e.Repo = "repo" },
		"repo leaves store":    func(e *Evaluation) { e.Repo = "acme/.." },
		"repo starts outside":  func(e *Evaluation) { e.Repo = "../acme" },
		"absolute repo":        func(e *Evaluation) { e.Repo = "/acme/repo" },
		"backslash in repo":    func(e *Evaluation) { e.Repo = `acme/a\b` },
		"newline in repo":      func(e *Evaluation) { e.Repo = "acme/repo\n" },
		"no host":              func(e *Evaluation) { e.Host = "" },
		"host leaves store":    func(e *Evaluation) { e.Host = ".." },
		"host with a path":     func(e *Evaluation) { e.Host = "example.com/git" },
		"host with a port":     func(e *Evaluation) { e.Host = "example.com:8443" },
		"upper-case host":      func(e *Evaluation) { e.Host = "GitHub.com" },
		"space in repo":        func(e *Evaluation) { e.Repo = "acme/my app" },
		"newline in change id": func(e *Evaluation) { e.ChangeID = "7\n" },
		"bad image digest":     func(e *Evaluation) { e.ImageDigest = "latest" },
		"run without platform": func(e *Evaluation) { e.Run.Platform = "" },
		"bad run url":          func(e *Evaluation) { e.Run.URL = "/acme/app/actions/runs/" },
		"negative attempt":     func(e *Evaluation) { e.Run.Attempt = -1 },
		"bad workflow commit":  func(e *Evaluation) { e.Run.WorkflowSHA = "main" },
		"bad diff hash":        func(e *Evaluation) { e.Verdict.Inputs.DiffSHA256 = "abc" },
		"year past the format": func(e *Evaluation) { e.At = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			e := fullEvaluation()
			change(&e)
			r, err := NewEvaluation(e)
			if err == nil || !strings.HasPrefix(err.Error(), "evaluation record: ") || r.Key != "" {
				t.Errorf("NewEvaluation = %+v, %v; want an error and no record", r, err)
			}
		})
	}
}

func TestEvaluationSchemaRejects(t *testing.T) {
	valid := string(mustEvaluation(t, fullEvaluation()).Data)
	schema := compileSchema(EvaluationSchemaJSON())
	for name, edit := range map[string][2]string{
		"unknown key":     {`"change_id": "7"`, `"change_id": "7", "extra": 1`},
		"another version": {EvaluationSchema, "priskinator.evidence.evaluation/v2"},
		"other document":  {report.Schema, "something/v1"},
		"no host":         {`"host": "github.com",`, ``},
		"numeric change":  {`"change_id": "7"`, `"change_id": 7`},
		"empty change":    {`"change_id": "7"`, `"change_id": ""`},
		"unknown run key": {`"attempt": 3`, `"attempt": 3, "hostname": "x"`},
		"no repo":         {`"repo": "acme/.github",`, ``},
		"local time":      {"01:30:05Z", "01:30:05+02:00"},
	} {
		t.Run(name, func(t *testing.T) {
			doc := strings.Replace(valid, edit[0], edit[1], 1)
			if doc == valid {
				t.Fatalf("%q not found in the record", edit[0])
			}
			var inst any
			if err := json.Unmarshal([]byte(doc), &inst); err != nil {
				t.Fatal(err)
			}
			if err := schema.Validate(inst); err == nil {
				t.Errorf("schema accepted %s", doc)
			}
		})
	}
}

func TestEvaluationSchemaJSONIsACopy(t *testing.T) {
	EvaluationSchemaJSON()[0] = 'x'
	if EvaluationSchemaJSON()[0] != '{' {
		t.Error("a caller can change the embedded schema")
	}
}

func TestCompileSchemaPanicsOnABrokenSchema(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	compileSchema([]byte("{"))
}

func TestNewRecordReportsEncodingErrors(t *testing.T) {
	if _, err := newRecord(evaluationSchema, "h", "a/b", "evaluations", time.Unix(0, 0), func() {}); err == nil {
		t.Error("newRecord encoded a function")
	}
}
