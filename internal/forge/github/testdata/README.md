# Recorded GitHub API responses

Real responses from the public repository `zendern/priskinator`, recorded 2026-12-24. The tests replay them, so they need no network or token.

Each file is one page of a list, with the fields this package reads and the first line of each body. To record a page again:

```sh
gh api "repos/zendern/priskinator/pulls?state=closed&sort=updated&direction=desc&per_page=10&page=1" | jq "$(cat trim-pulls.jq)"
```
