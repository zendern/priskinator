package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/go-github/v94/github"
)

// InTeam reports whether the account is a member of an organization's team, or
// of a team under it. An invitation that hasn't been accepted doesn't count.
//
// GitHub answers "not found" both for someone outside the team and for a team
// the token can't see, so after that answer the team itself is read: when that
// fails too, membership is unknown and InTeam returns the error.
func (c *Client) InTeam(ctx context.Context, org, team, login string) (bool, error) {
	var state string
	err := c.retry(ctx, func() error {
		m, _, err := c.api.Teams.GetTeamMembershipBySlug(ctx, org, team, login)
		state = m.GetState()
		return err
	})
	var refused *github.ErrorResponse
	if errors.As(err, &refused) && refused.Response.StatusCode == http.StatusNotFound {
		err = c.retry(ctx, func() error {
			_, _, err := c.api.Teams.GetTeamBySlug(ctx, org, team)
			return err
		})
	}
	if err != nil {
		return false, fmt.Errorf("members of team %s/%s: %w", org, team, err)
	}
	return state == "active", nil
}
