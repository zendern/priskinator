package github

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/go-github/v94/github"
)

// maxSummary is the most characters GitHub accepts in a check run's summary.
// Counting bytes instead only cuts sooner.
const maxSummary = 65535

const summaryCut = "\n\n_Cut short: the full verdict is too long to post here._\n"

// Conclusion is the result a check run shows.
type Conclusion string

const (
	// Pending is an unfinished check run. A required check blocks the merge
	// while it is pending.
	Pending Conclusion = "pending"
	Success Conclusion = "success"
	Failure Conclusion = "failure"
	// Neutral shows a result without judging it. GitHub counts it as passing.
	Neutral Conclusion = "neutral"
)

// Check is a check run to post on a commit.
type Check struct {
	Name       string
	HeadSHA    string
	Conclusion Conclusion
	Title      string
	// Summary is Markdown. It is cut when it is longer than GitHub accepts.
	Summary string
}

// PostCheck adds a check run to a commit. It replaces an earlier one of the
// same name from the same App: GitHub shows and requires the latest. It returns
// the slug of the App it was posted as, for PutComment.
func (c *Client) PostCheck(ctx context.Context, repo Repo, check Check) (app string, err error) {
	summary := shorten(check.Summary, maxSummary)
	body := github.CreateCheckRunRequest{
		Name: check.Name, HeadSHA: check.HeadSHA,
		Output: &github.CheckRunOutput{Title: &check.Title, Summary: &summary},
	}
	if check.Conclusion == Pending {
		body.Status = new("in_progress")
	} else {
		body.Status, body.Conclusion = new("completed"), new(string(check.Conclusion))
	}
	err = c.retry(ctx, func() error {
		run, _, err := c.api.Checks.CreateCheckRun(ctx, repo.Owner, repo.Name, body)
		app = run.GetApp().GetSlug()
		return err
	})
	if err != nil {
		return "", fmt.Errorf("post check %q on %s@%s: %w", check.Name, repo, check.HeadSHA, err)
	}
	return app, nil
}

// shorten cuts s to at most limit bytes, notice included, at the end of a line
// when there is one, and never inside a character.
func shorten(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	s = s[:limit-len(summaryCut)]
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + summaryCut
}

// RevokeToken ends the client's own installation token, so it can't be used
// after the work it was issued for.
func (c *Client) RevokeToken(ctx context.Context) error {
	if _, err := c.api.Apps.RevokeInstallationToken(ctx); err != nil {
		return fmt.Errorf("revoke the token: %w", err)
	}
	return nil
}
