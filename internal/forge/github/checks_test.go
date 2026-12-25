package github

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestPostCheck(t *testing.T) {
	for conclusion, want := range map[Conclusion]map[string]any{
		Pending: {"status": "in_progress"},
		Success: {"status": "completed", "conclusion": "success"},
		Failure: {"status": "completed", "conclusion": "failure"},
		Neutral: {"status": "completed", "conclusion": "neutral"},
	} {
		t.Run(string(conclusion), func(t *testing.T) {
			var got map[string]any
			c := newClient(t, Options{}, func(r *http.Request) *http.Response {
				if r.Method != http.MethodPost || r.URL.Path != "/repos/zendern/priskinator/check-runs" {
					t.Errorf("request %s %s", r.Method, r.URL.Path)
				}
				data, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				if err := json.Unmarshal(data, &got); err != nil {
					t.Error(err)
				}
				return response(http.StatusCreated, `{"id":1,"app":{"slug":"gate"}}`)
			})
			app, err := c.PostCheck(t.Context(), repo, Check{Name: "gate", HeadSHA: "abc", Conclusion: conclusion, Title: "low risk", Summary: "why"})
			if err != nil || app != "gate" {
				t.Fatalf("PostCheck = %q, %v, want the App's slug", app, err)
			}
			want["name"], want["head_sha"] = "gate", "abc"
			want["output"] = map[string]any{"title": "low risk", "summary": "why"}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("posted %v, want %v", got, want)
			}
		})
	}
}

func TestPostCheckError(t *testing.T) {
	c := newClient(t, Options{}, func(*http.Request) *http.Response {
		return response(http.StatusForbidden, `{"message":"Resource not accessible by integration"}`)
	})
	_, err := c.PostCheck(t.Context(), repo, Check{Name: "gate", HeadSHA: "abc", Conclusion: Success})
	if err == nil || !strings.Contains(err.Error(), `post check "gate" on zendern/priskinator@abc`) || !strings.Contains(err.Error(), "403") {
		t.Errorf("error = %v, want the check and the 403", err)
	}
}

func TestShorten(t *testing.T) {
	n := len(summaryCut)
	for name, tc := range map[string]struct {
		in    string
		limit int
		want  string
	}{
		"fits exactly":    {"abc", 3, "abc"},
		"cut at a line":   {"one\ntwo" + strings.Repeat("x", n), n + 6, "one" + summaryCut},
		"cut at line one": {"\n" + strings.Repeat("x", n+9), n + 6, summaryCut},
		"no line":         {"onetwo" + strings.Repeat("x", n), n + 4, "onet" + summaryCut},
		"in a character":  {"ab€" + strings.Repeat("x", n), n + 4, "ab" + summaryCut},
	} {
		got := shorten(tc.in, tc.limit)
		if got != tc.want || len(got) > tc.limit {
			t.Errorf("%s: shorten = %q (%d bytes, limit %d), want %q", name, got, len(got), tc.limit, tc.want)
		}
	}
}

func TestRevokeToken(t *testing.T) {
	status := http.StatusNoContent
	c := newClient(t, Options{Token: "s3cret"}, func(r *http.Request) *http.Response {
		if r.Method != http.MethodDelete || r.URL.Path != "/installation/token" || r.Header.Get("Authorization") != "Bearer s3cret" {
			t.Errorf("request %s %s, Authorization %q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		return response(status, ``)
	})
	if err := c.RevokeToken(t.Context()); err != nil {
		t.Error(err)
	}
	status = http.StatusUnauthorized
	if err := c.RevokeToken(t.Context()); err == nil || !strings.Contains(err.Error(), "revoke the token") {
		t.Errorf("error = %v, want the failure", err)
	}
}
