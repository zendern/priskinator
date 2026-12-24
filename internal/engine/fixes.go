package engine

import (
	"context"
	"regexp"
	"strings"

	"github.com/zendern/priskinator/internal/calibration"
	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/scoring"
)

// fixWindowDays is how soon after a merge a fix counts against it. Over a
// longer time almost every busy line is touched by some fix.
const fixWindowDays = 30

// A fix says so in its title. A revert's title quotes the original's, so it is
// left to markReverted.
var (
	fixTitle    = regexp.MustCompile(`(?i)\b(fix|fixes|fixed|bugfix|hotfix|bug|regression)\b`)
	revertTitle = regexp.MustCompile(`(?i)^revert\b`)
)

func isFix(title string) bool { return fixTitle.MatchString(title) && !revertTitle.MatchString(title) }

// markFixed records on each pull request the first fix, merged within
// fixWindowDays, that changed or removed a line of code it had written. This is
// the SZZ approach from defect research (ADR 0013). It is a guess: a fix can
// touch a line that was not at fault, and a fix that only adds lines is missed.
// It counts in sim.UntracedFixes the fixes git could not trace.
func markFixed(ctx context.Context, repo string, sim *calibration.Simulation, history []changeset.MainlineCommit, gopts changeset.Options) {
	byCommit := map[string]int{}
	for i, pr := range sim.PRs {
		byCommit[pr.Commit] = i
	}
	var fixes []fix
	for i, c := range history {
		if c.Parent == "" || !isFix(title(c)) {
			continue
		}
		// Only fixes with a scored pull request in the window need the blame.
		start, scored := c.Committed.AddDate(0, 0, -fixWindowDays), false
		var since string
		for _, earlier := range history[i+1:] {
			// When the history starts inside the window, this ends on its first
			// commit, which is never a scored pull request.
			since = earlier.SHA
			if earlier.Committed.Before(start) {
				break
			}
			_, ok := byCommit[earlier.SHA]
			scored = scored || ok
		}
		if scored {
			fixes = append(fixes, fix{commit: c, since: since})
		}
	}
	parallel(len(fixes), func(i int) { fixes[i].trace(ctx, repo, gopts) })

	// fixes is newest first, so the earliest fix is written last and stays.
	for _, f := range fixes {
		if f.err != nil {
			sim.UntracedFixes++
			continue
		}
		number, _ := pullNumber(f.commit)
		for _, sha := range f.blamed {
			if i, ok := byCommit[sha]; ok && sha != f.since {
				sim.PRs[i].FixedBy = &calibration.Followup{Commit: f.commit.SHA, Number: number, At: f.commit.Committed}
			}
		}
	}
}

// fix is a commit that fixes something, and the mainline commits whose lines
// it changed.
type fix struct {
	commit changeset.MainlineCommit
	// since is the last commit before the window, or the first of the history.
	// Older lines are blamed on it.
	since  string
	blamed []string
	err    error
}

func (f *fix) trace(ctx context.Context, repo string, gopts changeset.Options) {
	cs, err := changeset.FromGit(ctx, repo, f.commit.Parent, f.commit.SHA, gopts)
	if err != nil {
		f.err = err
		return
	}
	for _, file := range cs.Files {
		// An added or copied file changes no earlier line.
		if file.Status == changeset.StatusAdded || file.Status == changeset.StatusCopied || !scoring.IsCode(file) {
			continue
		}
		path := file.Path
		if file.OldPath != "" {
			path = file.OldPath
		}
		found, err := changeset.Blame(ctx, repo, f.commit.Parent, f.since, path, removedLines(file), gopts)
		if err != nil {
			f.err = err
			return
		}
		f.blamed = append(f.blamed, found...)
	}
}

// removedLines returns the numbers of f's removed lines that aren't blank.
func removedLines(f changeset.File) []int {
	var out []int
	for _, h := range f.Hunks {
		for _, l := range h.Removed {
			if strings.TrimSpace(l.Text) != "" {
				out = append(out, l.Line)
			}
		}
	}
	return out
}
