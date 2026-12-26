package evidence

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// scpRemote matches git's short form for SSH, such as git@github.com:o/r.git.
var scpRemote = regexp.MustCompile(`^(?:[^@/:]+@)?([^@/:]+):([^:]+)$`)

// Location returns the git host and repository path in the address of a
// clone's origin remote, for Evaluation's Host and Repo. The host is where the
// repository lives, not the machine that ran the evaluation. An address that
// doesn't say is an error, which leaves the address out because it may hold a
// password.
func Location(origin string) (host, repo string, err error) {
	if strings.Contains(origin, "://") {
		if u, err := url.Parse(origin); err == nil {
			host, repo = u.Hostname(), u.EscapedPath()
		}
	} else if m := scpRemote.FindStringSubmatch(origin); m != nil {
		host, repo = m[1], (&url.URL{Path: m[2]}).EscapedPath()
	}
	repo = strings.TrimSuffix(strings.Trim(repo, "/"), ".git")
	// A name without a dot is a local path, or an alias from someone's SSH or
	// git configuration, which means nothing to a reader of the record.
	if !strings.Contains(host, ".") || !strings.Contains(repo, "/") {
		return "", "", errors.New("the origin remote doesn't give a full host name and a repository path, such as github.com and owner/name")
	}
	return strings.ToLower(host), repo, nil
}
