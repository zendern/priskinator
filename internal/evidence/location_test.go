package evidence

import (
	"strings"
	"testing"
)

func TestLocation(t *testing.T) {
	for origin, want := range map[string]string{
		"https://github.com/o/r.git":                     "github.com o/r",
		"https://github.com/o/r/":                        "github.com o/r",
		"https://user:s3cret@GitLab.com/group/sub/r.git": "gitlab.com group/sub/r",
		"https://git.example.com:8443/o/r":               "git.example.com o/r",
		"https://dev.azure.com/acme/My%20Project/_git/r": "dev.azure.com acme/My%20Project/_git/r",
		"git@github.com:o/r.git":                         "github.com o/r",
		"bitbucket.org:o/r.git":                          "bitbucket.org o/r",
		"git@git.example.com:/o/my r.git":                "git.example.com o/my%20r",
		"ssh://git@git.example.com:2222/o/r.git":         "git.example.com o/r",
	} {
		if host, repo, err := Location(origin); err != nil || host+" "+repo != want {
			t.Errorf("Location(%q) = %q, %q, %v, want %q", origin, host, repo, err, want)
		}
	}
	for _, origin := range []string{
		"", "../o/r", "/srv/git.example.com/o/r.git", "file:///srv/o/r.git", "git@work:o/r.git",
		"https://github.com/r", "https://user:s3cret@exa mple.com/o/r", "user:s3cret@git.example.com:o/r",
	} {
		host, repo, err := Location(origin)
		if err == nil || host != "" || repo != "" || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("Location(%q) = %q, %q, %v, want an error without the password", origin, host, repo, err)
		}
	}
}
