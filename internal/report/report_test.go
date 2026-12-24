package report

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/scoring"
	"github.com/zendern/priskinator/internal/verdict"
)

var update = flag.Bool("update", false, "rewrite golden files")

// golden compares got with testdata/<name>, or rewrites it with -update.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s mismatch (run go test -update to accept)\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

func TestParseFormat(t *testing.T) {
	for _, f := range Formats {
		if got, ok := ParseFormat(string(f)); !ok || got != f {
			t.Errorf("ParseFormat(%q) = %q, %v", f, got, ok)
		}
	}
	for _, s := range []string{"", "yaml", "JSON", " human"} {
		if got, ok := ParseFormat(s); ok || got != "" {
			t.Errorf("ParseFormat(%q) = %q, %v; want none", s, got, ok)
		}
	}
	if len(Formats) != 3 {
		t.Errorf("Formats = %v", Formats)
	}
}

func TestWrite(t *testing.T) {
	v := verdict.Failed(errors.New("git failed"))
	for _, tc := range []struct {
		f    Format
		want string
	}{
		{Human, HumanText(v)},
		{Markdown, MarkdownText(withEmptyLists(v))},
		{JSON, "{\n  \"schema\": \"priskinator.verdict/v1\",\n"},
	} {
		var b bytes.Buffer
		if err := Write(&b, tc.f, v); err != nil {
			t.Fatalf("%s: %v", tc.f, err)
		}
		if !strings.HasPrefix(b.String(), tc.want) {
			t.Errorf("%s: got %q, want prefix %q", tc.f, b.String(), tc.want)
		}
	}
	var b bytes.Buffer
	if err := Write(&b, JSON, verdict.Verdict{}); err != nil || !strings.Contains(b.String(), `"triggers": []`) {
		t.Errorf("JSON lists = %q, %v; want [] not null", b.String(), err)
	}
}

func TestWriteUnknownFormat(t *testing.T) {
	var b bytes.Buffer
	if err := Write(&b, "yaml", verdict.Verdict{}); err == nil || !strings.Contains(err.Error(), `unknown format "yaml"`) || b.Len() != 0 {
		t.Errorf("Write(yaml) = %v, wrote %q", err, b.String())
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestWriteFailure(t *testing.T) {
	for _, f := range Formats {
		if err := Write(failingWriter{}, f, verdict.Verdict{}); err == nil || !strings.Contains(err.Error(), "disk full") {
			t.Errorf("%s: error = %v, want disk full", f, err)
		}
	}
}

func TestHumanShowsNotes(t *testing.T) {
	v := verdict.Verdict{Score: &scoring.Result{Notes: []string{"policy sets no scoring thresholds"}}}
	if got := HumanText(v); !strings.Contains(got, "  note: policy sets no scoring thresholds\n") {
		t.Errorf("HumanText() = %q, want the note", got)
	}
}

func TestHumanCoversEverySection(t *testing.T) {
	golden(t, "human-all.txt", HumanText(fullVerdict()))
}

func TestWithEmptyListsFillsScoreLists(t *testing.T) {
	got := withEmptyLists(verdict.Verdict{Score: &scoring.Result{Points: 3}})
	s := got.Score
	if s.Points != 3 || s.Factors == nil || s.Floors == nil || s.Excluded == nil || s.Notes == nil || got.Triggers == nil || got.RequiredReviewers == nil {
		t.Errorf("withEmptyLists = %+v, score %+v", got, s)
	}
	in := &scoring.Result{}
	withEmptyLists(verdict.Verdict{Score: in})
	if in.Factors != nil {
		t.Error("withEmptyLists changed the caller's score")
	}
	full := withEmptyLists(fullVerdict())
	if len(full.Score.Factors) != 2 || len(full.Score.Floors) != 1 || len(full.Score.Excluded) != 1 || len(full.Score.Notes) != 1 {
		t.Errorf("withEmptyLists dropped score values: %+v", full.Score)
	}
}

func TestWithEmptyListsKeepsValues(t *testing.T) {
	v := verdict.Verdict{Triggers: []string{"a"}}
	if got := withEmptyLists(v); len(got.Triggers) != 1 || got.Score != nil || got.Reasons == nil {
		t.Errorf("withEmptyLists = %+v", got)
	}
}

func TestHumanOrderAndEmptySections(t *testing.T) {
	v := verdict.Verdict{
		Score: &scoring.Result{Factors: []scoring.Factor{
			{Name: "complexity_delta", Detail: "not measured"},
			{Name: "size", Measured: true, Value: 3, Points: 1, Band: "0-50", Detail: "3 lines"},
		}},
		Reasons: []verdict.Reason{
			{Rule: "score.size", Detail: "3 lines"},
			{Rule: "G1.ci", File: ".github/x.yml", Detail: "ci"},
		},
	}
	got := HumanText(v)
	for _, want := range []string{
		"  complexity_delta -  not measured\n  size             +1 (3, band 0-50)  3 lines\n",
		"  score.size: 3 lines\n  G1.ci: .github/x.yml: ci\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("HumanText() = %q, want %q", got, want)
		}
	}
	if strings.Contains(got, "excluded:") {
		t.Errorf("HumanText() = %q, want no excluded line without exclusions", got)
	}
	if bare := HumanText(verdict.Verdict{}); strings.Contains(bare, "not checked yet") {
		t.Errorf("HumanText() = %q, want no not-checked line when every rule ran", bare)
	}
	if bare := HumanText(verdict.Verdict{}); strings.Contains(bare, "reasons:") {
		t.Errorf("HumanText() = %q, want no reasons header without reasons", bare)
	}
}
