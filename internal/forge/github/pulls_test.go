package github

import (
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func at(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func numbers(pulls []PullRequest) []int {
	var out []int
	for _, p := range pulls {
		out = append(out, p.Number)
	}
	return out
}

func closedPulls(t *testing.T) *replay {
	return &replay{
		t: t, path: "/repos/zendern/priskinator/pulls",
		pages: []string{"pulls-closed-page1.json", "pulls-closed-page2.json", "pulls-closed-page3.json"},
	}
}

func TestMergedBetween(t *testing.T) {
	for name, tc := range map[string]struct {
		from, to  string
		want      []int
		wantPages int
	}{
		// 137 was updated in this range but never merged.
		"oldest merge first, across pages": {
			"2026-12-24T14:18:17Z", "2026-12-24T16:14:02Z", []int{108, 109, 140, 95, 96}, 3,
		},
		"start is included": {"2026-12-24T18:41:40Z", "2026-12-24T19:00:00Z", []int{158}, 1},
		"end is excluded":   {"2026-12-24T18:41:41Z", "2026-12-24T19:04:46Z", nil, 1},
		// 130 was updated three minutes after it merged, so it sorts above
		// pull requests closed after it.
		"reads to the last page": {"2026-12-24T13:00:00Z", "2026-12-24T14:03:00Z", []int{130, 115}, 3},
		"stops at the first page": {
			"2026-12-24T18:00:00Z", "2026-12-25T00:00:00Z", []int{103, 156, 158, 159, 161, 163, 164}, 1,
		},
	} {
		t.Run(name, func(t *testing.T) {
			list := closedPulls(t)
			got, err := newClient(t, Options{}, list.serve).MergedBetween(t.Context(), repo, at(t, tc.from), at(t, tc.to))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(numbers(got), tc.want) {
				t.Errorf("got %v, want %v", numbers(got), tc.want)
			}
			if len(list.seen) != tc.wantPages {
				t.Errorf("read %d pages, want %d", len(list.seen), tc.wantPages)
			}
		})
	}
}

func TestMergedBetweenQuery(t *testing.T) {
	list := closedPulls(t)
	if _, err := newClient(t, Options{}, list.serve).MergedBetween(t.Context(), repo, time.Unix(0, 0), time.Now()); err != nil {
		t.Fatal(err)
	}
	for i, r := range list.seen {
		want := "direction=desc&per_page=100&sort=updated&state=closed"
		if i > 0 {
			want = "direction=desc&page=" + string(rune('1'+i)) + "&per_page=100&sort=updated&state=closed"
		}
		if got := r.URL.Query().Encode(); got != want {
			t.Errorf("request %d: query %q, want %q", i, got, want)
		}
	}
}

func TestMergedBetweenReadsEveryField(t *testing.T) {
	got, err := newClient(t, Options{}, closedPulls(t).serve).
		MergedBetween(t.Context(), repo, at(t, "2026-12-24T18:41:40Z"), at(t, "2026-12-24T18:41:41Z"))
	if err != nil {
		t.Fatal(err)
	}
	want := []PullRequest{{
		Number: 158, Title: "test: share one scratch git repository helper across tests", Body: "## Link to Issue or Message thread",
		Author: Account{Login: "zendern"}, Labels: []string{},
		BaseRef: "main", Target: "main", BaseSHA: "8350c0af528332a5b2642e78b8e91dbb23fd3ca1", BaseRepo: "zendern/priskinator",
		HeadRef: "claude/group1-engine-hardening-v4q3un", HeadSHA: "d9bc522099e6feb5cff9e82e18d3bda11c310505", HeadRepo: "zendern/priskinator",
		CreatedAt: at(t, "2026-12-24T18:33:04Z"), MergedAt: at(t, "2026-12-24T18:41:40Z"),
		MergeCommitSHA: "8cb887cff914fb63d1b764b7a218a65a4d36bfab",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// Same-second merges, repeats from a page shift, labels, bots, deleted
// accounts and deleted forks don't occur together in the recorded pages.
func TestMergedBetweenEdges(t *testing.T) {
	const pulls = `[
		{"number": 9, "updated_at": "2026-01-02T00:00:00Z", "merged_at": "2026-01-02T00:00:00Z", "draft": true,
		 "user": {"login": "renovate[bot]", "type": "Bot"}, "labels": [{"name": "deps"}, {"name": "go"}],
		 "head": {"ref": "x", "repo": {"full_name": "zendern/priskinator"}}, "base": {"repo": {"full_name": "zendern/priskinator"}}},
		{"number": 7, "updated_at": "2026-01-02T00:00:00Z", "merged_at": "2026-01-02T00:00:00Z",
		 "user": null, "head": {"ref": "main", "repo": null}, "base": {"repo": {"full_name": "zendern/priskinator"}}},
		{"number": 9, "updated_at": "2026-01-02T00:00:00Z", "merged_at": "2026-01-02T00:00:00Z", "draft": true,
		 "user": {"login": "renovate[bot]", "type": "Bot"}, "labels": [{"name": "deps"}, {"name": "go"}],
		 "head": {"ref": "x", "repo": {"full_name": "zendern/priskinator"}}, "base": {"repo": {"full_name": "zendern/priskinator"}}}
	]`
	got, err := newClient(t, Options{}, func(*http.Request) *http.Response { return response(http.StatusOK, pulls) }).
		MergedBetween(t.Context(), repo, at(t, "2026-01-01T00:00:00Z"), at(t, "2026-02-01T00:00:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(numbers(got), []int{7, 9}) {
		t.Fatalf("got %v, want 7 then 9, once each", numbers(got))
	}
	fork, bot := got[0], got[1]
	if fork.Draft || !bot.Draft {
		t.Errorf("draft: got %v and %v, want false and true", fork.Draft, bot.Draft)
	}
	if fork.Author != (Account{}) || !fork.FromFork() {
		t.Errorf("deleted account and fork: %+v", fork)
	}
	if bot.Author != (Account{Login: "renovate[bot]", Bot: true}) || bot.FromFork() || !slices.Equal(bot.Labels, []string{"deps", "go"}) {
		t.Errorf("bot pull request: %+v", bot)
	}
}

func TestMergedBetweenRejectsAnEmptyRange(t *testing.T) {
	c := newClient(t, Options{}, func(r *http.Request) *http.Response {
		t.Errorf("unexpected request to %s", r.URL)
		return response(http.StatusOK, `[]`)
	})
	now := at(t, "2026-01-01T00:00:00Z")
	for _, to := range []time.Time{now, now.Add(-time.Second)} {
		if _, err := c.MergedBetween(t.Context(), repo, now, to); err == nil || !strings.Contains(err.Error(), "not before") {
			t.Errorf("range ending %s: error = %v", to, err)
		}
	}
}

func TestPullCommits(t *testing.T) {
	const commit = `{"commit":{"message":"x\n\nWhy","author":{"date":"2026-05-02T00:00:00Z"},"committer":{"date":"2026-05-03T00:00:00Z"}}}`
	list := func(pages ...int) transport {
		return func(r *http.Request) *http.Response {
			if r.URL.Path != "/repos/zendern/priskinator/pulls/7/commits" || r.URL.Query().Get("per_page") != "100" {
				t.Errorf("request %s", r.URL)
			}
			page := 1
			if s := r.URL.Query().Get("page"); s != "" {
				page = int(s[0] - '0')
			}
			body := "[" + strings.TrimSuffix(strings.Repeat(commit+",", pages[page-1]), ",") + "]"
			if page == len(pages) {
				return response(http.StatusOK, body)
			}
			return response(http.StatusOK, body, "Link", `<https://api.github.com/x?page=`+string(rune('1'+page))+`>; rel="next"`)
		}
	}
	got, err := newClient(t, Options{}, list(100, 100, 49)).PullCommits(t.Context(), repo, 7)
	if want := (Commit{Authored: at(t, "2026-05-02T00:00:00Z"), Message: "x\n\nWhy"}); err != nil || len(got) != 249 || got[248] != want {
		t.Errorf("got %d commits, %v, want 249 like %+v", len(got), err, want)
	}
	// GitHub stops at 250, so there may be more.
	if got, err = newClient(t, Options{}, list(100, 100, 50)).PullCommits(t.Context(), repo, 7); err != nil || got != nil {
		t.Errorf("got %d commits, %v, want none", len(got), err)
	}
	broken := func(*http.Request) *http.Response { return response(http.StatusNotFound, `{"message":"Not Found"}`) }
	if _, err := newClient(t, Options{}, broken).PullCommits(t.Context(), repo, 7); err == nil || !strings.Contains(err.Error(), "commits of pull request zendern/priskinator#7") {
		t.Errorf("error = %v", err)
	}
}
