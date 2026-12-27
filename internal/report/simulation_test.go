package report

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zendern/priskinator/internal/calibration"
	"github.com/zendern/priskinator/internal/scoring"
	"github.com/zendern/priskinator/internal/verdict"
)

// simulation has a scored low-risk change, a scored high one with triggers,
// and one that could not be evaluated.
func simulation() calibration.Simulation {
	at := func(day, hour int) time.Time {
		return time.Date(2026, time.March, day, hour, 0, 0, 0, time.FixedZone("CET", 3600))
	}
	scored := func(size, spread int, tier string, complexity bool) *scoring.Result {
		factors := []scoring.Factor{
			{Name: "size", Measured: true, Points: size},
			{Name: "diffusion", Measured: true, Points: spread},
			{Name: "complexity", Measured: complexity, Points: 7},
		}
		r := scoring.Result{Points: size + spread, Factors: factors}
		r.Tier = "low"
		if tier == "high" {
			r.Tier = "high"
		}
		return &r
	}
	return calibration.Simulation{
		// Two weeks and a half, from a Monday.
		Since:   time.Date(2026, time.March, 2, 0, 0, 0, 0, time.UTC),
		Until:   time.Date(2026, time.March, 19, 12, 0, 0, 0, time.UTC),
		Skipped: 3, Missing: 2, UntracedFixes: 4,
		PRs: []calibration.PR{
			{Number: 1, Title: "=HYPERLINK(\"x\") (#1)", Commit: "aaa", MergedAt: at(2, 1), RevertedBy: &calibration.Followup{Commit: "ddd", Number: 9, At: at(12, 12)}, Verdict: verdict.Verdict{
				Risk: "low", HumanReview: "optional", Evaluation: "ok", Score: scored(5, 0, "low", false),
			}},
			{Number: 2, Title: "feat: a <b>, \"c\" (#2)", Commit: "bbb", MergedAt: at(9, 12), FixedBy: &calibration.Followup{Commit: "fff", Number: 8, At: at(12, 14)}, Verdict: verdict.Verdict{
				Risk: "high", HumanReview: "required", Evaluation: "ok", Triggers: []string{"G1.ci", "G2.gate"}, Score: scored(40, 15, "high", true),
			}},
			{Number: 3, Title: "fix: b (#3)", Commit: "ccc", MergedAt: at(10, 12), RevertedBy: &calibration.Followup{Commit: "eee", At: at(12, 13)}, Verdict: verdict.Verdict{
				Risk: "high", HumanReview: "required", Evaluation: "error", Triggers: []string{"evaluation-error", "G1.ci"}, Error: "boom",
			}},
		},
	}
}

func render(t *testing.T, f Format, s calibration.Simulation) string {
	t.Helper()
	var b bytes.Buffer
	if err := WriteSimulation(&b, f, s); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestSimulationText(t *testing.T) {
	const want = `period: 2026-03-02T00:00:00Z to 2026-03-19T12:00:00Z
merged pull requests: 3
commits skipped: 3 (no known pull request)
pull requests left out: 2 (merged to another branch, or their commits were not found)

risk               PRs        later reverted  fixed in 30 days
  low                1   33%               1                 0
  medium             0    0%               0                 0
  high               2   67%               1                 1
  Git could not trace 4 fixes, so some may be missing from the last column.

outcome
  human review       2   67%
  any trigger        2   67%
  incomplete         1   33%
  Incomplete verdicts fail closed, so they raise the counts above. The JSON output says why.

triggers                           PRs  per week
  G1.ci                              2       0.8
  G2.gate                            1       0.4
  evaluation-error                   1       0.4

week of       PRs  triggered  high risk
  2026-03-02    1          0          0
  2026-03-09    2          2          2
  2026-03-16    0          0          0
`
	if got := render(t, Human, simulation()); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestSimulationTextLeavesOutEmptySections(t *testing.T) {
	s := simulation()
	s.PRs = s.PRs[:1]
	s.UntracedFixes, s.Missing = 0, 0
	got := render(t, Human, s)
	if strings.Contains(got, "\ntriggers ") || strings.Contains(got, "fail closed") || strings.Contains(got, "could not trace") || strings.Contains(got, "left out") {
		t.Errorf("no trigger fired and every verdict is complete, but got\n%s", got)
	}
	s.PRs = nil
	if got := render(t, Human, s); !strings.HasSuffix(got, "merged pull requests: 0\ncommits skipped: 3 (no known pull request)\n") {
		t.Errorf("with no pull requests, got\n%s", got)
	}
}

func TestSimulationJSON(t *testing.T) {
	raw := render(t, JSON, simulation())
	if !strings.Contains(raw, `a <b>, \"c\"`) || !strings.HasPrefix(raw, "{\n  \"schema\"") {
		t.Errorf("want indented JSON with text left readable, got\n%s", raw)
	}
	var got struct {
		Schema       string
		Since, Until string
		Skipped      int             `json:"skipped_commits"`
		Missing      int             `json:"missing_pull_requests"`
		Summary      json.RawMessage `json:"summary"`
		PullRequests []struct {
			Number     int
			MergedAt   string          `json:"merged_at"`
			RevertedBy json.RawMessage `json:"reverted_by"`
			Verdict    json.RawMessage
		} `json:"pull_requests"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.Schema != "priskinator.simulation/v0" || got.Since != "2026-03-02T00:00:00Z" || got.Until != "2026-03-19T12:00:00Z" || got.Skipped != 3 || got.Missing != 2 {
		t.Errorf("header = %+v", got)
	}
	var summary bytes.Buffer
	if err := json.Compact(&summary, got.Summary); err != nil {
		t.Fatal(err)
	}
	const want = `{"pull_requests":3,"risks":{"high":2,"low":1,"medium":0},"reverted":{"high":1,"low":1,"medium":0},"fixed":{"high":1,"low":0,"medium":0},"human_review":2,"triggered":2,"incomplete":1,` +
		`"triggers":{"G1.ci":2,"G2.gate":1,"evaluation-error":1},"weeks":[` +
		`{"start":"2026-03-02","pull_requests":1,"triggered":0,"high":0},` +
		`{"start":"2026-03-09","pull_requests":2,"triggered":2,"high":2},` +
		`{"start":"2026-03-16","pull_requests":0,"triggered":0,"high":0}]}`
	if summary.String() != want {
		t.Errorf("summary\ngot  %s\nwant %s", summary.String(), want)
	}
	if len(got.PullRequests) != 3 || got.PullRequests[1].Number != 2 || got.PullRequests[1].MergedAt != "2026-03-09T11:00:00Z" {
		t.Errorf("pull requests = %+v", got.PullRequests)
	}
	for i, want := range []string{`{"commit":"ddd","number":9,"at":"2026-03-12T11:00:00Z"}`, "", `{"commit":"eee","at":"2026-03-12T12:00:00Z"}`} {
		var by bytes.Buffer
		if raw := got.PullRequests[i].RevertedBy; raw != nil {
			if err := json.Compact(&by, raw); err != nil {
				t.Fatal(err)
			}
		}
		if by.String() != want {
			t.Errorf("pull request %d reverted_by = %s, want %s", i, by.String(), want)
		}
	}
	if !strings.Contains(raw, `"untraced_fixes": 4`) || strings.Count(raw, `"fixed_by": {`) != 1 {
		t.Errorf("want the fix and the untraced count in\n%s", raw)
	}
	// The same verdict format evaluate prints, with [] rather than null.
	if v := string(got.PullRequests[0].Verdict); !strings.Contains(v, Schema) || !strings.Contains(v, `"triggers": []`) {
		t.Errorf("verdict = %s", v)
	}
}

func TestSimulationJSONWithNoPullRequests(t *testing.T) {
	s := simulation()
	s.PRs = nil
	if got := render(t, JSON, s); !strings.Contains(got, `"pull_requests": []`) || !strings.Contains(got, `"triggers": {}`) {
		t.Errorf("want empty lists, not null, got\n%s", got)
	}
}

func TestSimulationCSV(t *testing.T) {
	got, err := csv.NewReader(strings.NewReader(render(t, CSV, simulation()))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"number", "merged_at", "commit", "risk", "human_review", "evaluation", "points", "tier", "size", "diffusion", "complexity", "triggers", "reverted_by", "fixed_by", "title"},
		// The title can't run as a formula, and an unmeasured factor is blank.
		{"1", "2026-03-02T00:00:00Z", "aaa", "low", "optional", "ok", "5", "low", "5", "0", "", "", "#9", "", `'=HYPERLINK("x") (#1)`},
		{"2", "2026-03-09T11:00:00Z", "bbb", "high", "required", "ok", "55", "high", "40", "15", "7", "G1.ci G2.gate", "", "#8", `feat: a <b>, "c" (#2)`},
		{"3", "2026-03-10T11:00:00Z", "ccc", "high", "required", "error", "", "", "", "", "", "evaluation-error G1.ci", "eee", "", "fix: b (#3)"},
	}
	if !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}

func TestSimulationCSVFindsFactorsPastAFailedVerdict(t *testing.T) {
	s := simulation()
	slices.Reverse(s.PRs)
	if got := render(t, CSV, s); !strings.HasPrefix(got, "number,merged_at,commit,risk,human_review,evaluation,points,tier,size,diffusion,complexity,triggers,reverted_by,fixed_by,title\n") {
		t.Errorf("header is missing the factors:\n%s", got)
	}
}

func TestPlainCell(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "plain": "plain", "a=b": "a=b", "=1": "'=1", "+1": "'+1", "-1": "'-1", "@x": "'@x", "\tx": "'\tx", "\rx": "'\rx",
	} {
		if got := plainCell(in); got != want {
			t.Errorf("plainCell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseSimulationFormat(t *testing.T) {
	for in, want := range map[string]bool{"human": true, "json": true, "csv": true, "markdown": false, "": false} {
		if f, ok := ParseSimulationFormat(in); ok != want || string(f) != in {
			t.Errorf("ParseSimulationFormat(%q) = %q, %v, want ok %v", in, f, ok, want)
		}
	}
}

func TestWriteSimulationErrors(t *testing.T) {
	for _, f := range SimulationFormats {
		if err := WriteSimulation(brokenWriter{}, f, simulation()); !errors.Is(err, errBroken) {
			t.Errorf("%s: error = %v, want the writer's", f, err)
		}
	}
	if err := WriteSimulation(&bytes.Buffer{}, Markdown, simulation()); err == nil || !strings.Contains(err.Error(), "markdown") {
		t.Errorf("markdown: error = %v", err)
	}
}

var errBroken = errors.New("broken")

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errBroken }
