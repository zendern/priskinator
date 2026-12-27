package engine

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/zendern/priskinator/internal/calibration"
	"github.com/zendern/priskinator/internal/changeset"
)

// MergedPulls is a forge's own list of merged pull requests. It finds the ones
// merged by rebasing, whose commits on the branch don't name them.
type MergedPulls struct {
	// List is the pull requests merged in the period, to any branch, oldest
	// merge first.
	List []MergedPull
	// Commits returns a pull request's own commits, in any order, or none when
	// the forge can't list them all. It is called only for a pull request that
	// may have been rebased.
	Commits func(ctx context.Context, number int) ([]PullCommit, error)
}

// MergedPull is one merged pull request.
type MergedPull struct {
	Number int
	// Title is untrusted text.
	Title string
	// Commit is the last commit the merge put on the branch.
	Commit   string
	MergedAt time.Time
}

// PullCommit is what a commit keeps when it is rebased.
type PullCommit struct {
	Authored time.Time
	Message  string
}

// owners maps each commit that a scored pull request put on the branch to the
// pull request's index in the simulation.
type owners map[string]int

// number returns the pull request that put c on the branch, or 0 when that is
// not known.
func (o owners) number(prs []calibration.PR, c changeset.MainlineCommit) int {
	if i, ok := o[c.SHA]; ok {
		return prs[i].Number
	}
	n, _ := pullNumber(c)
	return n
}

// selectMerged is selectPRs for the forge's own list. It counts in sim.Missing
// the pull requests whose commits it can't find on the branch.
func selectMerged(ctx context.Context, sim *calibration.Simulation, history []changeset.MainlineCommit, merged MergedPulls) ([]Request, owners, error) {
	position := map[string]int{}
	for i, c := range history {
		position[c.SHA] = i
	}
	last := map[string]bool{}
	for _, p := range merged.List {
		last[p.Commit] = true
	}
	var requests []Request
	owner := owners{}
	for _, p := range merged.List {
		i, ok := position[p.Commit]
		if !ok {
			sim.Missing++
			continue
		}
		commits, err := landed(ctx, p, history[i:], last, merged.Commits)
		if err != nil {
			return nil, nil, fmt.Errorf("commits of pull request #%d: %w", p.Number, err)
		}
		// Without a parent there is nothing to compare with.
		if len(commits) == 0 || commits[len(commits)-1].Parent == "" {
			sim.Missing++
			continue
		}
		for _, c := range commits {
			owner[c.SHA] = len(sim.PRs)
		}
		sim.PRs = append(sim.PRs, calibration.PR{Number: p.Number, Title: p.Title, Commit: p.Commit, MergedAt: p.MergedAt})
		requests = append(requests, Request{Base: commits[len(commits)-1].Parent, Head: p.Commit})
	}
	for _, c := range history {
		if _, ok := owner[c.SHA]; !ok && !c.Committed.Before(sim.Since) && c.Committed.Before(sim.Until) {
			sim.Skipped++
		}
	}
	return requests, owner, nil
}

// landed returns the commits p put on the branch, newest first, or none when
// that can't be told. history starts at p's last commit, and last holds the
// last commit of every pull request.
//
// The forge doesn't say how a pull request was merged. A merge commit, or a
// squashed one that names p, is all there is. Otherwise p may have been
// rebased, which keeps each commit's author date and message, so its commits
// are the ones that match. When not even the last one does, it was squashed
// under another title.
func landed(ctx context.Context, p MergedPull, history []changeset.MainlineCommit, last map[string]bool, list func(context.Context, int) ([]PullCommit, error)) ([]changeset.MainlineCommit, error) {
	if n, _ := pullNumber(history[0]); history[0].Merge || n == p.Number {
		return history[:1], nil
	}
	own, err := list(ctx, p.Number)
	if err != nil || len(own) == 0 {
		return nil, err
	}
	ours := map[string]bool{}
	for _, c := range own {
		ours[rebaseKey(c.Authored, c.Message)] = true
	}
	n := 1
	if ours[rebaseKey(history[0].Authored, history[0].Subject)] {
		// A branch started from another pull request's can hold that one's
		// commits too, so stop where another one ends.
		for _, c := range history[1:] {
			if last[c.SHA] || !ours[rebaseKey(c.Authored, c.Subject)] {
				break
			}
			n++
		}
	}
	return history[:n], nil
}

// rebaseKey identifies a commit by what a rebase keeps: when it was authored
// and its subject. Like git, it takes a message's first paragraph as the
// subject, on one line.
func rebaseKey(authored time.Time, message string) string {
	message = strings.TrimSpace(strings.ReplaceAll(message, "\r\n", "\n"))
	subject, _, _ := strings.Cut(message, "\n\n")
	return authored.UTC().Format(time.RFC3339) + " " + strings.Join(strings.Fields(subject), " ")
}
