package github

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func openPulls(t *testing.T) *replay {
	return &replay{
		t: t, path: "/repos/zendern/priskinator/pulls",
		pages: []string{"pulls-open-page1.json", "pulls-open-page2.json"},
	}
}

func TestOpenPulls(t *testing.T) {
	for name, tc := range map[string]struct {
		head string
		want []int
	}{
		"on the first page": {"6156464d98f399dc2cfb9f521347bab1cfad7ea2", []int{174}},
		"on the last page":  {"b5e88b2c15d168ee6847f262fe1a54a196459855", []int{183}},
		"no such head":      {strings.Repeat("a", 40), nil},
	} {
		t.Run(name, func(t *testing.T) {
			list := openPulls(t)
			got, err := newClient(t, Options{}, list.serve).OpenPulls(t.Context(), repo, "main", tc.head)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(numbers(got), tc.want) {
				t.Errorf("got %v, want %v", numbers(got), tc.want)
			}
			if len(list.seen) != 2 {
				t.Errorf("read %d pages, want both", len(list.seen))
			}
			if got, want := list.seen[0].URL.Query().Encode(), "direction=asc&per_page=100&sort=created&state=open"; got != want {
				t.Errorf("query %q, want %q", got, want)
			}
		})
	}
}

// Two branches can point at one commit, a page shift can repeat a pull
// request, and a stacked pull request belongs to the base of its stack.
func TestOpenPullsEdges(t *testing.T) {
	const pulls = `[
		{"number": 1, "state": "open", "head": {"sha": "SHA"}, "base": {"ref": "main"}},
		{"number": 2, "state": "open", "head": {"sha": "SHA", "repo": null}, "base": {"ref": "main"}},
		{"number": 1, "state": "open", "head": {"sha": "SHA"}, "base": {"ref": "main"}},
		{"number": 3, "state": "open", "head": {"sha": "SHA"}, "base": {"ref": "release"}},
		{"number": 4, "state": "closed", "head": {"sha": "SHA"}, "base": {"ref": "main"}},
		{"number": 5, "state": "open", "head": {"sha": "OTHER"}, "base": {"ref": "main"}},
		{"number": 6, "state": "open", "head": {"sha": "SHA"}, "base": {"ref": "layer"}, "stack": {"base": {"ref": "main"}, "position": 2}},
		{"number": 7, "state": "open", "head": {"sha": "SHA"}, "base": {"ref": "layer"}, "stack": {"base": {"ref": "release"}, "position": 2}},
		{"number": 8, "state": "open", "head": {"sha": "SHA"}, "base": {"ref": "layer"}, "stack": null},
		{"number": 9, "state": "open", "head": {"sha": "SHA"}, "base": {"ref": "main"}, "stack": {}},
		{"number": 10, "state": "open", "head": {"sha": "SHA"}, "base": {"ref": "main"}, "stack": {"base": {}}}
	]`
	sha := strings.Repeat("b", 40)
	got, err := newClient(t, Options{}, func(*http.Request) *http.Response {
		return response(http.StatusOK, strings.ReplaceAll(pulls, "SHA", sha))
	}).OpenPulls(t.Context(), repo, "main", sha)
	heads, headsErr := newClient(t, Options{}, func(*http.Request) *http.Response {
		return response(http.StatusOK, strings.ReplaceAll(pulls, "SHA", sha))
	}).OpenHeads(t.Context(), repo, "main")
	if headsErr != nil || !slices.Equal(heads, []string{sha, "OTHER"}) {
		t.Errorf("OpenHeads = %v, %v, want each head once", heads, headsErr)
	}
	if err != nil || !slices.Equal(numbers(got), []int{1, 2, 6, 9, 10}) {
		t.Errorf("got %v, %v, want 1, 2, 6, 9 and 10, once each", numbers(got), err)
	}
}

// Parent is read from the same list: open, same stack, the next lower position.
func TestOpenPullsParent(t *testing.T) {
	entry := func(number, stack, position int, state string) string {
		return fmt.Sprintf(`{"number":%d,"state":%q,"head":{"sha":"h%d"},"base":{"ref":"main"},"stack":{"number":%d,"position":%d,"base":{"ref":"main"}}}`,
			number, state, number, stack, position)
	}
	list := "[" + strings.Join([]string{
		entry(1, 5, 3, "open"), entry(2, 5, 2, "open"), entry(3, 5, 1, "closed"), entry(4, 5, 4, "open"),
		entry(5, 6, 1, "open"), entry(6, 5, 5, "open"), entry(7, 0, 0, "open"), entry(8, 0, 1, "open"), entry(9, 5, 0, "open"),
	}, ",") + "]"
	for head, want := range map[string]string{"h4": "h1", "h1": "h2", "h2": "", "h5": "", "h8": ""} {
		got, err := newClient(t, Options{}, func(*http.Request) *http.Response {
			return response(http.StatusOK, list)
		}).OpenPulls(t.Context(), repo, "main", head)
		if err != nil || len(got) != 1 || got[0].Parent != want {
			t.Errorf("%s: OpenPulls = %+v, %v, want it above %q", head, got, err, want)
		}
	}
}

func TestOpenPullsErrors(t *testing.T) {
	c := newClient(t, Options{}, func(*http.Request) *http.Response {
		return response(http.StatusNotFound, `{"message":"Not Found"}`)
	})
	if _, err := c.OpenPulls(t.Context(), repo, "main", "abc"); err == nil || !strings.Contains(err.Error(), "open pull requests in zendern/priskinator") || !strings.Contains(err.Error(), "404") {
		t.Errorf("error = %v, want what was read and the 404", err)
	}
	if _, err := c.OpenHeads(t.Context(), repo, "main"); err == nil {
		t.Error("OpenHeads returned no error for a 404")
	}
}

func TestCanWrite(t *testing.T) {
	const path = "/repos/zendern/priskinator/collaborators/dana/permission"
	for level, want := range map[string]bool{"admin": true, "write": true, "read": false, "none": false, "": false} {
		got, err := newClient(t, Options{}, branchReplies(map[string]string{path: `{"permission":"` + level + `"}`})).CanWrite(t.Context(), repo, "dana")
		if err != nil || got != want {
			t.Errorf("%q: CanWrite = %v, %v, want %v", level, got, err, want)
		}
	}
	if got, err := newClient(t, Options{}, branchReplies(nil)).CanWrite(t.Context(), repo, "dana"); err == nil || got || !strings.Contains(err.Error(), "access of dana to zendern/priskinator") {
		t.Errorf("CanWrite = %v, %v, want an error and no access", got, err)
	}
}

// branchReplies answers the repository and branch reads by path.
func branchReplies(replies map[string]string) transport {
	return func(r *http.Request) *http.Response {
		if body, ok := replies[r.URL.EscapedPath()]; ok {
			return response(http.StatusOK, body)
		}
		return response(http.StatusNotFound, `{"message":"Not Found"}`)
	}
}

func recorded(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDefaultBranch(t *testing.T) {
	got, err := newClient(t, Options{}, branchReplies(map[string]string{
		"/repos/zendern/priskinator":               recorded(t, "repo.json"),
		"/repos/zendern/priskinator/branches/main": recorded(t, "branch-main.json"),
	})).DefaultBranch(t.Context(), repo)
	if want := (Branch{Name: "main", SHA: "212b493cce0ce4390b6c855a57abcb3a38319986"}); err != nil || got != want {
		t.Errorf("DefaultBranch = %+v, %v, want %+v", got, err, want)
	}
}

func TestDefaultBranchErrors(t *testing.T) {
	const path = "/repos/zendern/priskinator"
	for name, tc := range map[string]struct {
		replies map[string]string
		want    string
	}{
		"no repository":     {nil, "default branch of zendern/priskinator"},
		"no default branch": {map[string]string{path: `{}`}, "GitHub named none"},
		"no branch":         {map[string]string{path: `{"default_branch":"main"}`}, "branch main of zendern/priskinator"},
		"no commit": {map[string]string{
			path: `{"default_branch":"main"}`, path + "/branches/main": `{"name":"main"}`,
		}, "GitHub gave no commit"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := newClient(t, Options{}, branchReplies(tc.replies)).DefaultBranch(t.Context(), repo)
			if err == nil || !strings.Contains(err.Error(), tc.want) || got != (Branch{}) {
				t.Errorf("DefaultBranch = %+v, %v, want an error with %q", got, err, tc.want)
			}
		})
	}
}
