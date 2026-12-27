package gate

import (
	"context"
	"fmt"
	"regexp"
	"slices"

	"github.com/zendern/priskinator/internal/engine"
	"github.com/zendern/priskinator/internal/forge/github"
)

// remote matches the ways git writes the address of a repository on Host.
var remote = regexp.MustCompile(`^(?:https://(?:[^/@]*@)?|ssh://git@|git@)` + regexp.QuoteMeta(Host) + `[/:]([^/]+/[^/]+?)(?:\.git)?/?$`)

// RepositoryAt returns the owner/name of the repository a git remote's address
// is for. The address may hold a password, so the error leaves it out.
func RepositoryAt(url string) (string, error) {
	m := remote.FindStringSubmatch(url)
	if m == nil {
		return "", fmt.Errorf("the origin remote is not a repository on %s", Host)
	}
	repo, err := github.ParseRepo(m[1])
	return repo.String(), err
}

// Pull returns the engine request that rates an open pull request in req's
// repository exactly as Run would now, for commands that show a verdict without
// gating anything. It ignores req.HeadSHA, Format and Publish. The caller runs
// cleanup once it is done with the repository the request names.
//
// Like Run, it covers only pull requests into the default branch, on their own
// or through a stack; any other one is an error.
func Pull(ctx context.Context, req Request, number int) (change engine.Request, cleanup func(), err error) {
	repo, client, err := reader(req, maxWait)
	if err != nil {
		return engine.Request{}, nil, err
	}
	pull, err := client.Pull(ctx, repo, number)
	if err != nil {
		return engine.Request{}, nil, err
	}
	base, err := client.DefaultBranch(ctx, repo)
	if err != nil {
		return engine.Request{}, nil, err
	}
	pulls, err := client.OpenPulls(ctx, repo, base.Name, pull.HeadSHA)
	if err != nil {
		return engine.Request{}, nil, err
	}
	if !slices.ContainsFunc(pulls, func(p github.PullRequest) bool { return p.Number == number }) {
		return engine.Request{}, nil, fmt.Errorf("pull request %s#%d is not open into %s, the default branch", repo, number, base.Name)
	}
	req.HeadSHA = pull.HeadSHA
	return prepare(ctx, req, base.SHA, parent(pulls))
}
