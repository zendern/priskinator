package github

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
)

var (
	nathan     = Account{Login: "zendern"}
	coderabbit = Account{Login: "coderabbitai[bot]", Bot: true}
)

func TestPull(t *testing.T) {
	one := &replay{t: t, path: "/repos/zendern/priskinator/pulls/98", pages: []string{"pull-98.json"}}
	got, err := newClient(t, Options{}, one.serve).Pull(t.Context(), repo, 98)
	if err != nil {
		t.Fatal(err)
	}
	want := PullRequest{
		Number: 98, Title: "feat(policy): let repos loosen the defaults, keep the org baseline as a floor",
		Body:   `<!-- claude-projects-attribution: {"github_login":"zendern"} -->`,
		Author: nathan, Labels: []string{}, ChangedFiles: 6,
		BaseRef: "main", Target: "main", BaseSHA: "ece62549651e06982808f4d6cc1e6811876bcc22", BaseRepo: "zendern/priskinator",
		HeadRef: "claude/project-thread-8lylhd-override", HeadSHA: "53ac77372047cbd418406702b8c1204d096d662c", HeadRepo: "zendern/priskinator",
		CreatedAt: at(t, "2026-10-15T16:34:17Z"), MergedAt: at(t, "2026-12-24T16:46:40Z"),
		MergeCommitSHA: "7769503a74ce32fcc1aac6dc5a42e9c776b59dd8",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestFiles(t *testing.T) {
	list := &replay{t: t, path: "/repos/zendern/priskinator/pulls/153/files", pages: []string{"files-153.json"}}
	got, err := newClient(t, Options{}, list.serve).Files(t.Context(), repo, 153)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []File{
		{Path: "docs/adr/0022-package-layers.md", Status: "added", Additions: 81, Deletions: 0},
		{Path: ".golangci.yml", Status: "modified", Additions: 75, Deletions: 0},
		{Path: "internal/report/markdown.go", PreviousPath: "cmd/priskinator/markdown.go", Status: "renamed", Additions: 3, Deletions: 3},
	} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %+v", want)
		}
	}
	if len(got) != 24 {
		t.Errorf("%d files, want 24", len(got))
	}
}

func TestFilesRefusesAListGitHubMayHaveCut(t *testing.T) {
	for n, wantErr := range map[int]bool{2999: false, 3000: true, 3001: true} {
		body := "[" + strings.TrimSuffix(strings.Repeat(`{"filename":"f"},`, n), ",") + "]"
		c := newClient(t, Options{}, func(*http.Request) *http.Response { return response(http.StatusOK, body) })
		got, err := c.Files(t.Context(), repo, 1)
		if errors.Is(err, ErrTooManyFiles) != wantErr {
			t.Errorf("%d files: error = %v, want ErrTooManyFiles: %v", n, err, wantErr)
		}
		if wantErr != (got == nil) {
			t.Errorf("%d files: returned %d", n, len(got))
		}
	}
}

func TestReviews(t *testing.T) {
	list := &replay{t: t, path: "/repos/zendern/priskinator/pulls/98/reviews", pages: []string{"reviews-98.json"}}
	got, err := newClient(t, Options{}, list.serve).Reviews(t.Context(), repo, 98)
	if err != nil {
		t.Fatal(err)
	}
	const first, second = "65761ce22589bc8819f15d33f857490ce1fcfaef", "e044e7f25fe2c064fba22951d67a2d6c4eb2fed5"
	want := []Review{
		{ID: 5594458559, Author: coderabbit, State: "COMMENTED", CommitSHA: first, SubmittedAt: at(t, "2026-10-21T03:02:06Z")},
		{ID: 5594519174, Author: nathan, State: "COMMENTED", CommitSHA: first, SubmittedAt: at(t, "2026-10-21T03:11:57Z")},
		{ID: 5594521569, Author: coderabbit, State: "COMMENTED", CommitSHA: second, SubmittedAt: at(t, "2026-10-21T03:12:18Z")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestTimeline(t *testing.T) {
	list := &replay{
		t: t, path: "/repos/zendern/priskinator/issues/98/timeline",
		pages: []string{"timeline-98-page1.json", "timeline-98-page2.json"},
	}
	got, err := newClient(t, Options{}, list.serve).Timeline(t.Context(), repo, 98)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 33 || len(list.seen) != 2 {
		t.Fatalf("%d events over %d pages, want 33 over 2", len(got), len(list.seen))
	}
	for i, want := range map[int]Event{
		0: {Kind: "assigned", Actor: nathan, Assignee: nathan, At: at(t, "2026-10-15T16:34:26Z")},
		// Nathan's account, but through an app.
		4: {Kind: "commented", Actor: nathan, App: "claude", At: at(t, "2026-10-15T17:07:57Z")},
		5: {Kind: "committed", CommitSHA: "0152cd291b8f8364ee23d24a36d57ab7cfbfef76", At: at(t, "2026-10-21T02:38:41Z")},
		7: {
			Kind: "head_ref_force_pushed", Actor: nathan,
			CommitSHA: "65761ce22589bc8819f15d33f857490ce1fcfaef", At: at(t, "2026-10-21T02:57:28Z"),
		},
		9: {
			Kind: "reviewed", Actor: coderabbit,
			CommitSHA: "65761ce22589bc8819f15d33f857490ce1fcfaef", At: at(t, "2026-10-21T03:02:06Z"),
		},
		23: {Kind: "merged", Actor: nathan, CommitSHA: "7769503a74ce32fcc1aac6dc5a42e9c776b59dd8", At: at(t, "2026-12-24T16:46:40Z")},
	} {
		if got[i] != want {
			t.Errorf("event %d:\ngot  %+v\nwant %+v", i, got[i], want)
		}
	}
}

func TestTimelineLabels(t *testing.T) {
	list := &replay{t: t, path: "/repos/zendern/priskinator/issues/120/timeline", pages: []string{"timeline-120.json"}}
	got, err := newClient(t, Options{}, list.serve).Timeline(t.Context(), repo, 120)
	if err != nil {
		t.Fatal(err)
	}
	want := Event{Kind: "labeled", Actor: nathan, Label: "area: policy", At: at(t, "2026-11-08T03:14:14Z")}
	if !slices.Contains(got, want) {
		t.Errorf("no %+v in %+v", want, got)
	}
}

func TestTimelineTeamRequest(t *testing.T) {
	c := newClient(t, Options{}, func(*http.Request) *http.Response {
		return response(http.StatusOK, `[{"event":"review_requested","requested_team":{"slug":"security"}}]`)
	})
	got, err := c.Timeline(t.Context(), repo, 7)
	if want := []Event{{Kind: "review_requested", Team: "security"}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("Timeline = %+v, %v, want %+v", got, err, want)
	}
}

func TestReadErrorsNameThePullRequest(t *testing.T) {
	c := newClient(t, Options{}, func(*http.Request) *http.Response {
		return response(http.StatusNotFound, `{"message":"Not Found"}`)
	})
	for name, read := range map[string]func() error{
		"pull request": func() error { _, err := c.Pull(t.Context(), repo, 7); return err },
		"files of":     func() error { _, err := c.Files(t.Context(), repo, 7); return err },
		"reviews of":   func() error { _, err := c.Reviews(t.Context(), repo, 7); return err },
		"timeline of":  func() error { _, err := c.Timeline(t.Context(), repo, 7); return err },
	} {
		err := read()
		if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%s zendern/priskinator#7", name)) || !strings.Contains(err.Error(), "404") {
			t.Errorf("%s: error = %v", name, err)
		}
	}
}
