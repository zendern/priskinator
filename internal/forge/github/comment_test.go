package github

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// thread answers a pull request's comment list, one comment a page, and
// records the write.
type thread struct {
	t        *testing.T
	comments []string
	refuse   string // a method that answers 403
	wrote    string
	body     string
}

func (h *thread) serve(r *http.Request) *http.Response {
	if r.Method == h.refuse {
		return response(http.StatusForbidden, `{"message":"no"}`)
	}
	if r.Method != http.MethodGet {
		var sent struct{ Body string }
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			h.t.Error(err)
		}
		h.wrote, h.body = r.Method+" "+r.URL.Path, sent.Body
		return response(http.StatusOK, `{}`)
	}
	if r.URL.Path != "/repos/zendern/priskinator/issues/7/comments" {
		h.t.Errorf("read %s", r.URL.Path)
	}
	page := 1
	_, _ = fmt.Sscan(r.URL.Query().Get("page"), &page)
	if page >= len(h.comments) {
		return response(http.StatusOK, "["+strings.Join(h.comments[page-1:], "")+"]")
	}
	return response(http.StatusOK, "["+h.comments[page-1]+"]", "Link", fmt.Sprintf(`<https://api.github.com%s?page=%d>; rel="next"`, r.URL.Path, page+1))
}

func TestPutComment(t *testing.T) {
	const (
		ours   = `{"id":5,"body":"<!-- m -->\nold","user":{"login":"gate[bot]","type":"Bot"}}`
		later  = `{"id":6,"body":"<!-- m -->\nold","user":{"login":"gate[bot]","type":"Bot"}}`
		person = `{"id":1,"body":"<!-- m -->\nfake","user":{"login":"mallory","type":"User"}}`
		bot    = `{"id":2,"body":"<!-- m -->\nfake","user":{"login":"github-actions[bot]","type":"Bot"}}`
		other  = `{"id":3,"body":"see <!-- m -->","user":{"login":"gate[bot]","type":"Bot"}}`
		create = "POST /repos/zendern/priskinator/issues/7/comments"
	)
	for name, tc := range map[string]struct {
		comments []string
		want     string
	}{
		"first time":       {[]string{""}, create},
		"not ours":         {[]string{person, bot, other}, create},
		"ours is replaced": {[]string{person, ours, later}, "PATCH /repos/zendern/priskinator/issues/comments/5"},
	} {
		h := &thread{t: t, comments: tc.comments}
		if err := newClient(t, Options{}, h.serve).PutComment(t.Context(), repo, 7, "gate", "<!-- m -->", "new"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if h.wrote != tc.want || h.body != "<!-- m -->\nnew" {
			t.Errorf("%s: wrote %s %q, want %s", name, h.wrote, h.body, tc.want)
		}
	}

	h := &thread{t: t, comments: []string{""}}
	if err := newClient(t, Options{}, h.serve).PutComment(t.Context(), repo, 7, "gate", "m", strings.Repeat("x\n", maxComment)); err != nil {
		t.Fatal(err)
	}
	if len(h.body) > maxComment || !strings.HasSuffix(h.body, summaryCut) {
		t.Errorf("a long comment is %d bytes, want it cut to %d with a notice", len(h.body), maxComment)
	}
}

func TestPutCommentErrors(t *testing.T) {
	for method, want := range map[string]string{
		http.MethodGet:  "comments on zendern/priskinator#7",
		http.MethodPost: "comment on zendern/priskinator#7",
	} {
		h := &thread{t: t, comments: []string{""}, refuse: method}
		err := newClient(t, Options{}, h.serve).PutComment(t.Context(), repo, 7, "gate", "m", "new")
		if err == nil || !strings.Contains(err.Error(), want) || h.wrote != "" {
			t.Errorf("%s refused: error = %v, wrote %q, want %q", method, err, h.wrote, want)
		}
	}
}
