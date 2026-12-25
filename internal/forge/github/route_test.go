package github

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestRouting(t *testing.T) {
	const (
		issue = "/repos/zendern/priskinator/issues/7/labels"
		pull  = "/repos/zendern/priskinator/pulls/7/requested_reviewers"
	)
	for name, tc := range map[string]struct {
		do              func(*Client) error
		request, answer string
		body, err       string
	}{
		"add a label": {
			func(c *Client) error { return c.AddLabel(t.Context(), repo, 7, "risk/low") },
			"POST " + issue, `[]`, `["risk/low"]`, "add label risk/low to zendern/priskinator#7",
		},
		"remove a label": {
			func(c *Client) error { return c.RemoveLabel(t.Context(), repo, 7, "risk/low") },
			"DELETE " + issue + "/risk%2Flow", `[]`, "", "remove label risk/low from zendern/priskinator#7",
		},
		"request a team": {
			func(c *Client) error { return c.RequestTeam(t.Context(), repo, 7, "security") },
			"POST " + pull, `{}`, `{"team_reviewers":["security"]}`, "request a review from team security on zendern/priskinator#7",
		},
	} {
		t.Run(name, func(t *testing.T) {
			status := http.StatusOK
			c := newClient(t, Options{}, func(r *http.Request) *http.Response {
				var body []byte
				if r.Body != nil {
					var err error
					if body, err = io.ReadAll(r.Body); err != nil {
						t.Error(err)
					}
				}
				if got := r.Method + " " + r.URL.EscapedPath(); got != tc.request || strings.TrimSpace(string(body)) != tc.body {
					t.Errorf("sent %s %s, want %s %s", got, body, tc.request, tc.body)
				}
				return response(status, tc.answer)
			})
			if err := tc.do(c); err != nil {
				t.Error(err)
			}
			status = http.StatusUnprocessableEntity
			if err := tc.do(c); err == nil || !strings.Contains(err.Error(), tc.err) || !strings.Contains(err.Error(), "422") {
				t.Errorf("error = %v, want %q and the 422", err, tc.err)
			}
		})
	}
}
