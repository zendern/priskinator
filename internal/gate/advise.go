package gate

import (
	"context"
	"fmt"

	"github.com/zendern/priskinator/internal/forge/github"
	"github.com/zendern/priskinator/internal/report"
	"github.com/zendern/priskinator/internal/verdict"
)

// commentMarker starts the verdict comment, so the next run finds it.
const commentMarker = "<!-- priskinator:gate -->"

// advise shows the verdict on each pull request (ADR 0013, phase 2). The check
// is the result and this is only help for the people reading it, so a failure
// is returned as a warning and stops nothing. app is the App the check was
// posted as.
func advise(ctx context.Context, post *github.Client, repo github.Repo, app string, pulls []github.PullRequest, v verdict.Verdict) (warnings []string) {
	for _, p := range pulls {
		if err := post.PutComment(ctx, repo, p.Number, app, commentMarker, verdictComment(p.HeadSHA, v)); err != nil {
			warnings = append(warnings, err.Error())
		}
	}
	return warnings
}

// verdictComment is the verdict comment's Markdown. It ends with a request for the
// reactions ADR 0013 measures the advisory phase by.
func verdictComment(head string, v verdict.Verdict) string {
	return fmt.Sprintf("## priskinator\n\n%s\n<sub>Rated `%.12s`. Was this useful? React with 👍 yes, 👎 no or 😕 not sure.</sub>\n", report.MarkdownText(v), head)
}
