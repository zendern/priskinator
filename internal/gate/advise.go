package gate

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/zendern/priskinator/internal/approval"
	"github.com/zendern/priskinator/internal/forge/github"
	"github.com/zendern/priskinator/internal/verdict"
)

// commentMarker starts the verdict comment, so the next run finds it.
const commentMarker = "<!-- priskinator:gate -->"

// labelPrefix starts the risk labels: priskinator/low and so on.
const labelPrefix = "priskinator/"

// advise shows the verdict on each pull request: a label with the risk, review
// requests to the teams it names, and a comment (ADR 0013, phase 2). The check
// is the result and this is only help for the people reading it, so a failure
// is returned as a warning and stops nothing. app is the App the check was
// posted as.
func advise(ctx context.Context, post *github.Client, repo github.Repo, app string, pulls []github.PullRequest, v verdict.Verdict, counted map[int]approval.Result) (warnings []string) {
	warn := func(err error) {
		if err != nil {
			warnings = append(warnings, err.Error())
		}
	}
	for _, p := range pulls {
		add, remove := relabel(p.Labels, string(v.Risk))
		if add != "" {
			warn(post.AddLabel(ctx, repo, p.Number, add))
		}
		for _, l := range remove {
			warn(post.RemoveLabel(ctx, repo, p.Number, l))
		}
		// A draft isn't ready for anyone; the gate runs again when it is.
		if !p.Draft && len(v.RequiredReviewers) > 0 {
			events, err := post.Timeline(ctx, repo, p.Number)
			warn(err)
			if err == nil {
				for _, team := range unasked(events, repo.Owner, v.RequiredReviewers) {
					warn(post.RequestTeam(ctx, repo, p.Number, team))
				}
			}
		}
		res, ok := counted[p.Number]
		warn(post.PutComment(ctx, repo, p.Number, app, commentMarker, verdictComment(p.HeadSHA, summary(v, res, ok))))
	}
	return warnings
}

// relabel says which label to add and which to remove so that a pull request
// carrying labels has only the one for risk. It touches no other label.
func relabel(labels []string, risk string) (add string, remove []string) {
	want := labelPrefix + risk
	for _, r := range []string{"low", "medium", "high"} {
		if l := labelPrefix + r; l != want && slices.Contains(labels, l) {
			remove = append(remove, l)
		}
	}
	if !slices.Contains(labels, want) {
		add = want
	}
	return add, remove
}

// unasked are the teams whose review was never requested. GitHub drops a
// request once the team reviews, so asking whenever it is missing would notify
// the team again on every push, and undo a person who removed it.
//
// A policy may write a team as org/team and GitHub wants the slug alone. A team
// of another organization can't be asked, so it keeps its prefix and GitHub's
// refusal becomes the warning.
func unasked(events []github.Event, owner string, teams []string) []string {
	var out []string
	for _, team := range teams {
		if org, slug, ok := strings.Cut(team, "/"); ok && strings.EqualFold(org, owner) {
			team = slug
		}
		asked := slices.ContainsFunc(events, func(e github.Event) bool { return e.Kind == "review_requested" && strings.EqualFold(e.Team, team) })
		if !asked {
			out = append(out, team)
		}
	}
	return out
}

// verdictComment is the comment with a verdict's summary. It ends with a request for the
// reactions ADR 0013 measures the advisory phase by.
func verdictComment(head, summary string) string {
	return fmt.Sprintf("## priskinator\n\n%s\n<sub>Rated `%.12s`. Was this useful? React with 👍 yes, 👎 no or 😕 not sure.</sub>\n", summary, head)
}
