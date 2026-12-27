package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/zendern/priskinator/internal/engine"
	"github.com/zendern/priskinator/internal/gate"
)

// changeUsage explains how evaluate and explain are told what to look at.
const changeUsage = `With no flags, in a clone, the change is what HEAD's branch adds: its commits
since it left the origin remote's default branch, evaluated against that
branch's policy as the clone last fetched it. Uncommitted work is not included.
--head picks another revision. --base compares two revisions directly instead,
by the base's own policy.

--pr takes an open GitHub pull request, evaluated as gate would now: from the
merge base, against the default branch's current policy. The repository comes
from the origin remote, or from --repository. This reads GitHub with the token
in GH_TOKEN or GITHUB_TOKEN, and git from a full clone in --repo that has the
commits, or with --fetch from commits it downloads itself.

Unless both --base and --head are given, the commits used go to standard error.
`

// change holds the flags evaluate and explain share, so the two commands always
// take the same change and evaluate it the same way.
type change struct {
	engine.Request
	// repository and pr name a pull request instead of Base and Head.
	repository string
	pr         int
	fetch      bool
	// label describes a change the flags didn't spell out. resolve sets it.
	label string
}

// register adds the flags to fs.
func (c *change) register(fs *flag.FlagSet) {
	fs.StringVar(&c.Base, "base", "", "base revision (default: where the head left the origin remote's default branch)")
	fs.StringVar(&c.Head, "head", "", "head revision (default: HEAD)")
	fs.IntVar(&c.pr, "pr", 0, "number of the open pull request to use, instead of --base and --head")
	fs.StringVar(&c.repository, "repository", "", "GitHub repository of --pr, as owner/name (default: the origin remote's)")
	fs.BoolVar(&c.fetch, "fetch", false, "download the commits of --pr from GitHub into a temporary repository instead of reading --repo")
	fs.StringVar(&c.Repo, "repo", ".", "path to the git repository")
	fs.StringVar(&c.OrgPolicyPath, "org-policy", "", "org baseline policy file")
	fs.StringVar(&c.AstGrep, "ast-grep", "", "ast-grep binary for the content rules (default: ast-grep on PATH)")
	fs.StringVar(&c.Gitleaks, "gitleaks", "", "gitleaks binary that looks for secrets (default: gitleaks on PATH)")
}

// valid reports whether the flags name one change, in one way.
func (c *change) valid() bool {
	if c.pr != 0 {
		return c.pr > 0 && c.Base == "" && c.Head == ""
	}
	return c.repository == "" && !c.fetch
}

// resolve returns the engine request for the change, working out what the flags
// leave out. The caller runs cleanup after the evaluation.
func (c *change) resolve(ctx context.Context) (req engine.Request, cleanup func(), err error) {
	if c.pr != 0 {
		return c.pull(ctx)
	}
	req = c.Request
	if req.Base != "" && req.Head != "" {
		return req, func() {}, nil
	}
	req.Head = cmp.Or(req.Head, "HEAD")
	if req.Base != "" {
		c.label = "from " + req.Base + " to " + req.Head
		return req, func() {}, nil
	}
	branch, err := engine.DefaultBranch(ctx, req.Repo)
	if err != nil {
		return engine.Request{}, nil, fmt.Errorf("name the base with --base, or run \"git remote set-head origin --auto\" first: %w", err)
	}
	req.Base, req.FromMergeBase = branch, true
	c.label = req.Head + " since it left " + strings.TrimPrefix(branch, "refs/remotes/")
	return req, func() {}, nil
}

// pull is resolve for a pull request.
func (c *change) pull(ctx context.Context) (engine.Request, func(), error) {
	if c.repository == "" {
		var err error
		if c.repository, err = originRepository(ctx, c.Repo); err != nil {
			return engine.Request{}, nil, err
		}
	}
	c.label = fmt.Sprintf("%s#%d", c.repository, c.pr)
	return gate.Pull(ctx, gate.Request{
		Repository: c.repository, Dir: c.Repo, Fetch: c.fetch, OrgPolicyPath: c.OrgPolicyPath,
		AstGrep: c.AstGrep, Gitleaks: c.Gitleaks, ToolVersion: c.ToolVersion, Getenv: os.Getenv,
	}, c.pr)
}

// originRepository returns the GitHub repository that the clone in dir came from.
func originRepository(ctx context.Context, dir string) (string, error) {
	url, err := engine.Origin(ctx, dir)
	if err != nil {
		return "", fmt.Errorf("name the repository with --repository: %w", err)
	}
	repository, err := gate.RepositoryAt(url)
	if err != nil {
		return "", fmt.Errorf("name the repository with --repository: %w", err)
	}
	return repository, nil
}

// announce says which commits were compared, when the flags didn't. A failed
// evaluation may not know them; its verdict says why.
func (c *change) announce(w io.Writer, base, mergeBase, head string) {
	if from := cmp.Or(mergeBase, base); c.label != "" && from != "" && head != "" {
		_, _ = fmt.Fprintf(w, "%s: %s..%s\n", c.label, from, head)
	}
}
