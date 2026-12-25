package gate

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// replies answers requests by path, and 404 for any other.
type replies map[string]string

func (m replies) RoundTrip(r *http.Request) (*http.Response, error) {
	body, ok := m[r.URL.Path]
	status := http.StatusOK
	if !ok {
		status, body = http.StatusNotFound, `{"message":"Not Found"}`
	}
	return &http.Response{
		StatusCode: status, Request: r, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(body)),
	}, nil
}

func comment(action, body, pullRequest string) string {
	return fmt.Sprintf(`{"action":%q,"issue":{"number":7%s},"comment":{"body":%q,"user":{"login":"dana"}}}`, action, pullRequest, body)
}

func TestHeads(t *testing.T) {
	const onPull = `,"pull_request":{"url":"x"}`
	const access = "/repos/o/r/collaborators/dana/permission"
	forge := func(edit func(replies)) replies {
		m := replies{
			"/repos/o/r":                `{"default_branch":"trunk"}`,
			"/repos/o/r/branches/trunk": `{"commit":{"sha":"tip"}}`,
			"/repos/o/r/pulls":          "[" + pull(7, "trunk", "aaa") + "," + pull(8, "trunk", "bbb") + "," + pull(9, "release", "ccc") + "]",
			"/repos/o/r/pulls/7":        pull(7, "trunk", "aaa"),
			access:                      `{"permission":"write"}`,
		}
		if edit != nil {
			edit(m)
		}
		return m
	}
	for name, tc := range map[string]struct {
		event, payload string
		edit           func(replies)
		want           []string
		note, err      string
	}{
		"signal":   {"workflow_run", `{"action":"completed","workflow_run":{"head_sha":"aaa"}}`, nil, []string{"aaa"}, "", ""},
		"rerun":    {"issue_comment", comment("created", "/priskinator rerun", onPull), nil, []string{"aaa"}, "", ""},
		"evaluate": {"issue_comment", comment("created", " /priskinator evaluate\r\n", onPull), nil, []string{"aaa"}, "", ""},
		"push":     {"push", `{"ref":"refs/heads/trunk"}`, nil, []string{"aaa", "bbb"}, "", ""},

		"other comment":     {"issue_comment", comment("created", "please run /priskinator rerun", onPull), nil, nil, "not a priskinator command", ""},
		"comment on issue":  {"issue_comment", comment("created", "/priskinator rerun", ""), nil, nil, "not a priskinator command", ""},
		"edited comment":    {"issue_comment", comment("edited", "/priskinator rerun", onPull), nil, nil, "not a priskinator command", ""},
		"reader's comment":  {"issue_comment", comment("created", "/priskinator rerun", onPull), func(m replies) { m[access] = `{"permission":"read"}` }, nil, "dana needs write access", ""},
		"push elsewhere":    {"push", `{"ref":"refs/heads/release"}`, nil, nil, "refs/heads/release is not the default branch", ""},
		"tag push":          {"push", `{"ref":"refs/tags/trunk"}`, nil, nil, "refs/tags/trunk is not the default branch", ""},
		"push with no pull": {"push", `{"ref":"refs/heads/trunk"}`, func(m replies) { m["/repos/o/r/pulls"] = `[]` }, nil, "no pull request", ""},

		"unknown access":  {"issue_comment", comment("created", "/priskinator rerun", onPull), func(m replies) { delete(m, access) }, nil, "", "access of dana"},
		"unknown pull":    {"issue_comment", comment("created", "/priskinator rerun", onPull), func(m replies) { delete(m, "/repos/o/r/pulls/7") }, nil, "", "404"},
		"unknown branch":  {"push", `{"ref":"refs/heads/trunk"}`, func(m replies) { delete(m, "/repos/o/r") }, nil, "", "default branch of o/r"},
		"unreadable list": {"push", `{"ref":"refs/heads/trunk"}`, func(m replies) { delete(m, "/repos/o/r/pulls") }, nil, "", "open pull requests in o/r"},
		"another event":   {"pull_request", `{}`, nil, nil, "", `does not run on "pull_request" events`},
		"bad payload":     {"push", `{`, nil, nil, "", "read the push event"},
	} {
		t.Run(name, func(t *testing.T) {
			req := Request{Repository: "o/r", Transport: forge(tc.edit), Getenv: func(string) string { return "" }}
			got, note, err := Heads(t.Context(), req, Event{Name: tc.event, Payload: []byte(tc.payload)})
			if !slices.Equal(got, tc.want) || !strings.Contains(note, tc.note) || (note == "") != (tc.note == "") {
				t.Errorf("Heads = %q, note %q, want %q, note with %q", got, note, tc.want, tc.note)
			}
			if (err == nil) != (tc.err == "") || err != nil && !strings.Contains(err.Error(), tc.err) {
				t.Errorf("error = %v, want one with %q", err, tc.err)
			}
		})
	}
	if _, _, err := Heads(t.Context(), Request{Repository: "nope"}, Event{Name: "push", Payload: []byte(`{}`)}); err == nil {
		t.Error("Heads accepted a bad repository")
	}
}

func TestPullHead(t *testing.T) {
	req := Request{Repository: "o/r", Getenv: func(string) string { return "" }, Transport: replies{"/repos/o/r/pulls/7": pull(7, "trunk", "aaa")}}
	if got, err := PullHead(t.Context(), req, 7); err != nil || got != "aaa" {
		t.Errorf("PullHead = %q, %v, want aaa", got, err)
	}
	if got, err := PullHead(t.Context(), req, 8); err == nil || got != "" || !strings.Contains(err.Error(), "pull request o/r#8") {
		t.Errorf("PullHead = %q, %v, want an error naming the pull request", got, err)
	}
	req.Repository = "nowhere"
	if _, err := PullHead(t.Context(), req, 7); err == nil {
		t.Error("no error for a bad repository name")
	}
}
