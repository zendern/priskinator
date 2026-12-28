package gate

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/forge/github"
	"github.com/zendern/priskinator/internal/verdict"
)

// writes answers advise's reads, records its writes and refuses those whose
// request contains refuse.
type writes struct {
	timeline, refuse string
	sent             []string
}

func (w *writes) RoundTrip(r *http.Request) (*http.Response, error) {
	path := strings.TrimPrefix(r.URL.Path, "/repos/o/r/")
	if r.Method == http.MethodGet {
		switch {
		case w.refuse == path:
			return answer(r, http.StatusForbidden, `{}`), nil
		case strings.HasSuffix(path, "/timeline"):
			return answer(r, http.StatusOK, w.timeline), nil
		}
		return answer(r, http.StatusOK, `[]`), nil
	}
	line := r.Method + " " + path
	if r.Body != nil && !strings.HasSuffix(path, "/comments") {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		line = strings.TrimSpace(line + " " + string(body))
	}
	w.sent = append(w.sent, line)
	if w.refuse != "" && strings.Contains(line, w.refuse) {
		return answer(r, http.StatusUnprocessableEntity, `{}`), nil
	}
	body := `{}`
	if strings.HasSuffix(path, "/labels") {
		body = `[]`
	}
	return answer(r, http.StatusOK, body), nil
}

func TestAdvise(t *testing.T) {
	const (
		label    = `POST issues/7/labels ["priskinator/high"]`
		unlabel  = "DELETE issues/7/labels/priskinator/low"
		platform = `POST pulls/7/requested_reviewers {"team_reviewers":["platform"]}`
		security = `POST pulls/7/requested_reviewers {"team_reviewers":["security"]}`
		foreign  = `POST pulls/7/requested_reviewers {"team_reviewers":["other/ops"]}`
		note     = "POST issues/7/comments"
		asked    = `[{"event":"review_requested","requested_team":{"slug":"platform"}},` +
			`{"event":"review_request_removed","requested_team":{"slug":"security"}},{"event":"review_requested"}]`
	)
	teams := []string{"platform", "security"}
	settled := []string{"priskinator/high"}
	for name, tc := range map[string]struct {
		labels, teams    []string
		draft            bool
		timeline, refuse string
		want             []string
		warnings         int
	}{
		"first run":                 {labels: []string{"bug"}, teams: teams, want: []string{label, platform, security, note}},
		"the risk changed":          {labels: []string{"priskinator/low", "bug"}, want: []string{label, unlabel, note}},
		"nothing changed":           {labels: settled, teams: teams[:1], timeline: asked, want: []string{note}},
		"one team is new":           {labels: settled, teams: teams, timeline: asked, want: []string{security, note}},
		"a draft":                   {labels: settled, teams: teams, draft: true, want: []string{note}},
		"org/team":                  {labels: settled, teams: []string{"O/Platform", "O/security", "other/ops"}, timeline: asked, want: []string{security, foreign, note}},
		"a team that doesn't exist": {labels: settled, teams: teams, refuse: `"platform"`, want: []string{platform, security, note}, warnings: 1},
		"labels are refused":        {labels: []string{"priskinator/low"}, refuse: "/labels", want: []string{label, unlabel, note}, warnings: 2},
		"no timeline":               {labels: settled, teams: teams, refuse: "issues/7/timeline", want: []string{note}, warnings: 1},
	} {
		t.Run(name, func(t *testing.T) {
			w := &writes{timeline: tc.timeline, refuse: tc.refuse}
			if w.timeline == "" {
				w.timeline = `[]`
			}
			client, err := github.New(github.Options{Transport: w})
			if err != nil {
				t.Fatal(err)
			}
			pulls := []github.PullRequest{{Number: 7, Labels: tc.labels, Draft: tc.draft}}
			v := verdict.Verdict{Risk: "high", RequiredReviewers: tc.teams}
			warnings := advise(t.Context(), client, github.Repo{Owner: "o", Name: "r"}, "gate", pulls, v, nil)
			if !slices.Equal(w.sent, tc.want) || len(warnings) != tc.warnings {
				t.Errorf("sent %q, warnings %q\nwant %q and %d warnings", w.sent, warnings, tc.want, tc.warnings)
			}
		})
	}
}

func TestRelabel(t *testing.T) {
	all := []string{"priskinator/low", "priskinator/medium", "priskinator/high", "priskinator/custom"}
	for _, risk := range []string{"low", "medium", "high"} {
		add, remove := relabel(all, risk)
		want := slices.DeleteFunc(slices.Clone(all[:3]), func(l string) bool { return l == "priskinator/"+risk })
		if add != "" || !slices.Equal(remove, want) {
			t.Errorf("%s: add %q, remove %q, want only %q removed", risk, add, remove, want)
		}
	}
}
