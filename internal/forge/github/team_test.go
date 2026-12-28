package github

import (
	"net/http"
	"strings"
	"testing"
)

func TestInTeam(t *testing.T) {
	const team = "/orgs/o/teams/core"
	for name, tc := range map[string]struct {
		replies map[string]string
		want    bool
		fails   bool
	}{
		"member":             {replies: map[string]string{team + "/memberships/ana": `{"state":"active","role":"member"}`}, want: true},
		"invited":            {replies: map[string]string{team + "/memberships/ana": `{"state":"pending"}`}},
		"not a member":       {replies: map[string]string{team: `{"slug":"core"}`}},
		"team can't be seen": {fails: true},
	} {
		got, err := newClient(t, Options{}, branchReplies(tc.replies)).InTeam(t.Context(), "o", "core", "ana")
		if got != tc.want || (err != nil) != tc.fails {
			t.Errorf("%s: InTeam = %v, %v, want %v", name, got, err, tc.want)
		}
		if err != nil && !strings.HasPrefix(err.Error(), "members of team o/core: ") {
			t.Errorf("%s: error %q doesn't name the team", name, err)
		}
	}
	// Any other refusal is an error at once, even when the team can be read.
	refuse := func(r *http.Request) *http.Response {
		if r.URL.Path == team {
			return response(http.StatusOK, `{"slug":"core"}`)
		}
		return response(http.StatusForbidden, `{}`)
	}
	if got, err := newClient(t, Options{}, refuse).InTeam(t.Context(), "o", "core", "ana"); got || err == nil {
		t.Errorf("refused: InTeam = %v, %v, want an error", got, err)
	}
}
