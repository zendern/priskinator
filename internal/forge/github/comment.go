package github

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/go-github/v94/github"
)

// maxComment is the most characters GitHub accepts in a comment. Counting
// bytes instead only cuts sooner.
const maxComment = 65536

// PutComment writes a comment on a pull request, or rewrites the one this
// App posted before, so there is never more than one. marker starts the
// comment and tells it apart from the App's others.
//
// Only a comment by app, the slug PostCheck returned, is rewritten. Anyone can
// post the marker, and an author can edit their own comment afterwards.
func (c *Client) PutComment(ctx context.Context, repo Repo, number int, app, marker, body string) error {
	var id int64
	err := c.everyPage(ctx, func(page github.ListOptions) (*github.Response, bool, error) {
		comments, resp, err := c.api.Issues.ListComments(ctx, repo.Owner, repo.Name, number, &github.IssueListCommentsOptions{ListOptions: page})
		for _, m := range comments {
			if account(m.GetUser()) == (Account{Login: app + "[bot]", Bot: true}) && strings.HasPrefix(m.GetBody(), marker) {
				id = m.GetID()
				return resp, false, err
			}
		}
		return resp, true, err
	})
	if err != nil {
		return fmt.Errorf("comments on %s#%d: %w", repo, number, err)
	}
	comment := github.IssueCommentRequest{Body: shorten(marker+"\n"+body, maxComment)}
	err = c.retry(ctx, func() error {
		if id == 0 {
			_, _, err := c.api.Issues.CreateComment(ctx, repo.Owner, repo.Name, number, comment)
			return err
		}
		_, _, err := c.api.Issues.UpdateComment(ctx, repo.Owner, repo.Name, id, comment)
		return err
	})
	if err != nil {
		return fmt.Errorf("comment on %s#%d: %w", repo, number, err)
	}
	return nil
}
