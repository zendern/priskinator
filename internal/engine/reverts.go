package engine

import (
	"regexp"
	"strconv"

	"github.com/zendern/priskinator/internal/calibration"
	"github.com/zendern/priskinator/internal/changeset"
)

// The ways a revert names what it reverts: git's own message, GitHub's pull
// request body, its default title, and the branch its Revert button creates.
var (
	revertedCommit = regexp.MustCompile(`This reverts commit ([0-9a-f]{40})\b`)
	revertedPull   = regexp.MustCompile(`(?m)^Reverts (?:[\w.-]+/[\w.-]+)?#([0-9]{1,9})\b`)
	revertedTitle  = regexp.MustCompile(`^Revert ".*\(#([0-9]{1,9})\)"`)
	revertedBranch = regexp.MustCompile(`^Merge pull request #[0-9]+ from [^/ ]+/revert-([0-9]{1,9})-`)
)

// markReverted records on each pull request the first later commit that
// reverted it. history is the whole branch, newest first. A revert that names
// nothing recognisable is missed, and so is one done by hand.
func markReverted(prs []calibration.PR, history []changeset.MainlineCommit) {
	byCommit, byNumber := map[string]int{}, map[int]int{}
	for i, pr := range prs {
		byCommit[pr.Commit] = i
		byNumber[pr.Number] = i
	}
	merged := map[int]bool{}
	for h := len(history) - 1; h >= 0; h-- {
		c := history[h]
		number, _ := pullNumber(c)
		for _, i := range revertTargets(c, byCommit, byNumber) {
			// Only what is already on the branch can be reverted.
			if merged[i] && prs[i].RevertedBy == nil {
				prs[i].RevertedBy = &calibration.Followup{Commit: c.SHA, Number: number, At: c.Committed}
			}
		}
		if i, ok := byCommit[c.SHA]; ok {
			merged[i] = true
		}
	}
}

// revertTargets returns the indexes of the pull requests c says it reverts.
func revertTargets(c changeset.MainlineCommit, byCommit map[string]int, byNumber map[int]int) []int {
	var out []int
	for _, m := range revertedCommit.FindAllStringSubmatch(c.Body, -1) {
		if i, ok := byCommit[m[1]]; ok {
			out = append(out, i)
		}
	}
	named := revertedPull.FindAllStringSubmatch(c.Body, -1)
	named = append(named, revertedTitle.FindStringSubmatch(c.Subject))
	if c.Merge {
		named = append(named, revertedBranch.FindStringSubmatch(c.Subject))
	}
	for _, m := range named {
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1]) // at most nine digits, so it always fits
		if i, ok := byNumber[n]; ok {
			out = append(out, i)
		}
	}
	return out
}
