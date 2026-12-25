# Recorded GitHub API responses

Real responses from the public repository `zendern/priskinator`, recorded 2026-12-24. The tests replay them, so they need no network or token.

Each file is one page of a list, or one pull request, repository or branch, cut down to the fields this package reads. Bodies keep their first line only, and commit author names and emails are dropped. To record one again:

```sh
R=repos/zendern/priskinator
gh api "$R/pulls?state=closed&sort=updated&direction=desc&per_page=10&page=1" | jq -f trim-pulls.jq > pulls-closed-page1.json
gh api "$R/pulls?state=open&base=main&sort=created&direction=asc&per_page=2&page=1" | jq -f trim-pulls.jq > pulls-open-page1.json
gh api "$R" | jq '{full_name, default_branch}' > repo.json
gh api "$R/branches/main" | jq '{name, commit: {sha: .commit.sha}}' > branch-main.json
gh api "$R/pulls/98" | jq -f trim-pulls.jq > pull-98.json
gh api "$R/pulls/153/files?per_page=100" | jq -f trim-files.jq > files-153.json
gh api "$R/pulls/98/reviews" | jq -f trim-reviews.jq > reviews-98.json
gh api "$R/issues/98/timeline?per_page=20&page=1" | jq -f trim-timeline.jq > timeline-98-page1.json
```
