package report

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zendern/priskinator/internal/calibration"
)

// CSV is a simulation's output format with one row per pull request.
const CSV Format = "csv"

// SimulationFormats lists every format WriteSimulation accepts.
var SimulationFormats = []Format{Human, JSON, CSV}

// ParseSimulationFormat returns the simulation format named s, and false when
// there is none.
func ParseSimulationFormat(s string) (Format, bool) {
	f := Format(s)
	return f, slices.Contains(SimulationFormats, f)
}

// WriteSimulation renders s in format f to w. An unknown format is an error.
func WriteSimulation(w io.Writer, f Format, s calibration.Simulation) error {
	switch f {
	case Human:
		_, err := io.WriteString(w, simulationText(s))
		return err
	case JSON:
		return writeSimulationJSON(w, s)
	case CSV:
		return writeSimulationCSV(w, s)
	default:
		return fmt.Errorf("unknown simulation format %q", f)
	}
}

const hoursPerWeek = 168

// simulationText is the summary for a person. It leaves out pull request
// titles, which are untrusted and could carry terminal control codes.
func simulationText(s calibration.Simulation) string {
	sum := calibration.Summarize(s)
	var b strings.Builder
	fmt.Fprintf(&b, "period: %s to %s\n", s.Since.UTC().Format(time.RFC3339), s.Until.UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "merged pull requests: %d\n", sum.PRs)
	fmt.Fprintf(&b, "commits skipped: %d (no known pull request)\n", s.Skipped)
	if s.Missing > 0 {
		fmt.Fprintf(&b, "pull requests left out: %d (merged to another branch, or their commits were not found)\n", s.Missing)
	}
	if sum.PRs == 0 {
		return b.String()
	}

	b.WriteString("\nrisk               PRs        later reverted  fixed in 30 days\n")
	for _, r := range sum.Risks {
		fmt.Fprintf(&b, "  %-14s %5d  %3.0f%%  %14d  %16d\n", r.Name, r.PRs, percent(r.PRs, sum.PRs), r.Reverted, r.Fixed)
	}
	if s.UntracedFixes > 0 {
		fmt.Fprintf(&b, "  Git could not trace %d fixes, so some may be missing from the last column.\n", s.UntracedFixes)
	}
	b.WriteString("\noutcome\n")
	share(&b, "human review", sum.Review, sum.PRs)
	share(&b, "any trigger", sum.Triggered, sum.PRs)
	share(&b, "incomplete", sum.Incomplete, sum.PRs)
	if sum.Incomplete > 0 {
		b.WriteString("  Incomplete verdicts fail closed, so they raise the counts above. The JSON output says why.\n")
	}

	if len(sum.Rules) > 0 {
		b.WriteString("\ntriggers                           PRs  per week\n")
	}
	perWeek := hoursPerWeek / s.Until.Sub(s.Since).Hours()
	for _, r := range sum.Rules {
		fmt.Fprintf(&b, "  %-30s %5d  %8.1f\n", r.Name, r.PRs, float64(r.PRs)*perWeek)
	}

	b.WriteString("\nweek of       PRs  triggered  high risk\n")
	for _, w := range sum.Weeks {
		fmt.Fprintf(&b, "  %s %4d  %9d  %9d\n", w.Start.Format(time.DateOnly), w.PRs, w.Triggered, w.High)
	}
	return b.String()
}

func share(b *strings.Builder, name string, n, of int) {
	fmt.Fprintf(b, "  %-14s %5d  %3.0f%%\n", name, n, percent(n, of))
}

func percent(n, of int) float64 { return 100 * float64(n) / float64(of) }

// SimulationSchema is the "schema" field of a JSON simulation. It is version 0
// because the format can still change without notice.
const SimulationSchema = "priskinator.simulation/v0"

type jsonSimulation struct {
	Schema        string      `json:"schema"`
	Since         time.Time   `json:"since"`
	Until         time.Time   `json:"until"`
	Skipped       int         `json:"skipped_commits"`
	Missing       int         `json:"missing_pull_requests"`
	UntracedFixes int         `json:"untraced_fixes"`
	Summary       jsonSummary `json:"summary"`
	PullRequests  []jsonPR    `json:"pull_requests"`
}

type jsonSummary struct {
	PullRequests int            `json:"pull_requests"`
	Risks        map[string]int `json:"risks"`
	Reverted     map[string]int `json:"reverted"`
	Fixed        map[string]int `json:"fixed"`
	HumanReview  int            `json:"human_review"`
	Triggered    int            `json:"triggered"`
	Incomplete   int            `json:"incomplete"`
	Triggers     map[string]int `json:"triggers"`
	Weeks        []jsonWeek     `json:"weeks"`
}

type jsonWeek struct {
	Start        string `json:"start"`
	PullRequests int    `json:"pull_requests"`
	Triggered    int    `json:"triggered"`
	High         int    `json:"high"`
}

type jsonPR struct {
	Number     int           `json:"number"`
	Title      string        `json:"title"`
	MergedAt   time.Time     `json:"merged_at"`
	RevertedBy *jsonFollowup `json:"reverted_by,omitempty"`
	FixedBy    *jsonFollowup `json:"fixed_by,omitempty"`
	Verdict    jsonVerdict   `json:"verdict"`
}

type jsonFollowup struct {
	Commit string    `json:"commit"`
	Number int       `json:"number,omitempty"`
	At     time.Time `json:"at"`
}

func toFollowup(f *calibration.Followup) *jsonFollowup {
	if f == nil {
		return nil
	}
	return &jsonFollowup{Commit: f.Commit, Number: f.Number, At: f.At.UTC()}
}

func writeSimulationJSON(w io.Writer, s calibration.Simulation) error {
	sum := calibration.Summarize(s)
	out := jsonSimulation{
		Schema: SimulationSchema, Since: s.Since.UTC(), Until: s.Until.UTC(), Skipped: s.Skipped, Missing: s.Missing, UntracedFixes: s.UntracedFixes,
		Summary: jsonSummary{
			PullRequests: sum.PRs, Risks: map[string]int{}, Reverted: map[string]int{}, Fixed: map[string]int{}, HumanReview: sum.Review,
			Triggered: sum.Triggered, Incomplete: sum.Incomplete, Triggers: counts(sum.Rules),
		},
		PullRequests: []jsonPR{},
	}
	for _, r := range sum.Risks {
		out.Summary.Risks[r.Name] = r.PRs
		out.Summary.Reverted[r.Name] = r.Reverted
		out.Summary.Fixed[r.Name] = r.Fixed
	}
	for _, week := range sum.Weeks {
		out.Summary.Weeks = append(out.Summary.Weeks, jsonWeek{
			Start: week.Start.Format(time.DateOnly), PullRequests: week.PRs, Triggered: week.Triggered, High: week.High,
		})
	}
	for _, pr := range s.PRs {
		out.PullRequests = append(out.PullRequests, jsonPR{
			Number: pr.Number, Title: pr.Title, MergedAt: pr.MergedAt.UTC(), RevertedBy: toFollowup(pr.RevertedBy), FixedBy: toFollowup(pr.FixedBy), Verdict: toJSON(withEmptyLists(pr.Verdict)),
		})
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func counts(list []calibration.Count) map[string]int {
	out := map[string]int{}
	for _, c := range list {
		out[c.Name] = c.PRs
	}
	return out
}

// writeSimulationCSV writes one row per pull request, with a column for each
// scoring factor's points, to choose thresholds from in a spreadsheet.
func writeSimulationCSV(w io.Writer, s calibration.Simulation) error {
	factors := factorNames(s)
	out := csv.NewWriter(w)
	header := []string{"number", "merged_at", "commit", "risk", "human_review", "evaluation", "points", "tier"}
	header = append(header, factors...)
	// Write's errors are kept and returned by Error below.
	_ = out.Write(append(header, "triggers", "reverted_by", "fixed_by", "title"))
	for _, pr := range s.PRs {
		v := pr.Verdict
		row := []string{
			strconv.Itoa(pr.Number), pr.MergedAt.UTC().Format(time.RFC3339), pr.Commit,
			string(v.Risk), v.HumanReview, string(v.Evaluation),
		}
		points := map[string]string{}
		total, tier := "", ""
		if v.Score != nil {
			total, tier = strconv.Itoa(v.Score.Points), string(v.Score.Tier)
			for _, f := range v.Score.Factors {
				if f.Measured {
					points[f.Name] = strconv.Itoa(f.Points)
				}
			}
		}
		row = append(row, total, tier)
		for _, name := range factors {
			row = append(row, points[name])
		}
		_ = out.Write(append(row, strings.Join(v.Triggers, " "), followupCell(pr.RevertedBy), followupCell(pr.FixedBy), plainCell(pr.Title)))
	}
	out.Flush()
	return out.Error()
}

// factorNames returns every scoring factor in s, in the order the score lists
// them.
func factorNames(s calibration.Simulation) []string {
	var names []string
	for _, pr := range s.PRs {
		if pr.Verdict.Score == nil {
			continue
		}
		for _, f := range pr.Verdict.Score.Factors {
			if !slices.Contains(names, f.Name) {
				names = append(names, f.Name)
			}
		}
	}
	return names
}

// followupCell names a follow-up by its pull request, or its commit when it has
// none.
func followupCell(f *calibration.Followup) string {
	if f == nil {
		return ""
	}
	if f.Number != 0 {
		return "#" + strconv.Itoa(f.Number)
	}
	return f.Commit
}

// plainCell keeps a spreadsheet from running untrusted text as a formula, by
// putting a quote in front of the characters that start one.
func plainCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
