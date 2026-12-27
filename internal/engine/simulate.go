package engine

import (
	"context"
	"fmt"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zendern/priskinator/internal/calibration"
	"github.com/zendern/priskinator/internal/changeset"
	"github.com/zendern/priskinator/internal/policy"
)

// SimulateRequest names the past pull requests to score and the policy to
// score them with.
type SimulateRequest struct {
	// Repo is the path to a clone with the history of the period. The clone
	// must have the file contents too, so not a partial one.
	Repo string
	// Branch is the branch the pull requests were merged to; empty means HEAD.
	Branch string
	// Since is included and Until is not.
	Since, Until time.Time
	// Merged is the pull requests to score, as the forge lists them. Nil means
	// those the commit subjects on the branch name.
	Merged *MergedPulls
	// PolicyPath is a repo policy file to score every pull request with. Empty
	// means the policy each one's base commit had.
	PolicyPath string
	// OrgPolicyPath, Git, ToolVersion, AstGrep and Gitleaks are as in
	// Request.
	OrgPolicyPath string
	Git           string
	ToolVersion   string
	AstGrep       string
	Gitleaks      string
}

// Simulate scores the pull requests merged to a branch in a period, as if
// priskinator had rated each one when it merged (ADR 0032). It reads only the
// clone. A pull request is a mainline commit whose subject names one, and its
// change is that commit against its first parent. With req.Merged, the pull
// requests come from there instead, and only their commits from the clone.
//
// A pull request that can't be evaluated gets a failed verdict, like any
// other. Simulate itself fails only when nothing could be scored properly: an
// unreadable repository, an empty period, or an invalid policy file.
func Simulate(ctx context.Context, req SimulateRequest) (calibration.Simulation, error) {
	sim := calibration.Simulation{Since: req.Since, Until: req.Until}
	if !req.Since.Before(req.Until) {
		return sim, fmt.Errorf("the period starts at %s, which is not before its end, %s",
			req.Since.Format(time.RFC3339), req.Until.Format(time.RFC3339))
	}
	repoPolicy, err := simulatedPolicy(req)
	if err != nil {
		return sim, err
	}
	branch := req.Branch
	if branch == "" {
		branch = "HEAD"
	}
	gopts := changeset.Options{Git: req.Git}
	head, err := changeset.ResolveCommit(ctx, req.Repo, branch, gopts)
	if err != nil {
		return sim, err
	}
	history, err := changeset.Mainline(ctx, req.Repo, head, gopts)
	if err != nil {
		return sim, err
	}
	var requests []Request
	var owner owners
	if req.Merged == nil {
		requests, owner = selectPRs(&sim, history)
	} else if requests, owner, err = selectMerged(ctx, &sim, history, *req.Merged); err != nil {
		return sim, err
	}
	markReverted(sim.PRs, history, owner)
	for i := range requests {
		requests[i].Repo = req.Repo
		requests[i].OrgPolicyPath = req.OrgPolicyPath
		requests[i].RepoPolicy = repoPolicy
		requests[i].Git = req.Git
		requests[i].ToolVersion = req.ToolVersion
		requests[i].AstGrep = req.AstGrep
		requests[i].Gitleaks = req.Gitleaks
	}
	parallel(len(requests), func(i int) { sim.PRs[i].Verdict = Evaluate(ctx, requests[i]) })
	markFixed(ctx, req.Repo, &sim, history, owner, gopts)
	if err := ctx.Err(); err != nil {
		return sim, err
	}
	return sim, nil
}

// simulatedPolicy reads and checks the policy files once, so that a mistake in
// one is an error rather than a failed verdict on every pull request. It
// returns nil when no repo policy file is given.
func simulatedPolicy(req SimulateRequest) ([]byte, error) {
	org, err := readOrgPolicy(req.OrgPolicyPath)
	if err != nil {
		return nil, err
	}
	var repo []byte
	if req.PolicyPath != "" {
		if repo, err = readPolicyFile(req.PolicyPath); err != nil {
			return nil, fmt.Errorf("policy: %w", err)
		}
	}
	res, err := policy.Resolve(org, repo)
	if err != nil {
		return nil, err
	}
	if res.ConfigErr != nil {
		return nil, fmt.Errorf("policy %s: %w", req.PolicyPath, res.ConfigErr)
	}
	return repo, nil
}

// selectPRs adds the pull requests merged in sim's period to it, oldest
// first, and returns the change to evaluate for each and the commits they put on
// the branch. history is newest first.
func selectPRs(sim *calibration.Simulation, history []changeset.MainlineCommit) ([]Request, owners) {
	var requests []Request
	owner := owners{}
	for i := len(history) - 1; i >= 0; i-- {
		c := history[i]
		if c.Committed.Before(sim.Since) || !c.Committed.Before(sim.Until) {
			continue
		}
		number, ok := pullNumber(c)
		// Without a parent there is nothing to compare with.
		if !ok || c.Parent == "" {
			sim.Skipped++
			continue
		}
		owner[c.SHA] = len(sim.PRs)
		sim.PRs = append(sim.PRs, calibration.PR{Number: number, Title: title(c), Commit: c.SHA, MergedAt: c.Committed})
		requests = append(requests, Request{Base: c.Parent, Head: c.SHA})
	}
	return requests, owner
}

// GitHub ends a squashed commit's subject with the pull request's number, and
// names it at the start of a merge commit's.
var (
	squashSubject = regexp.MustCompile(`\(#([0-9]{1,9})\)$`)
	mergeSubject  = regexp.MustCompile(`^Merge pull request #([0-9]{1,9}) `)
)

// pullNumber returns the pull request a mainline commit merged, if its subject
// names one.
func pullNumber(c changeset.MainlineCommit) (int, bool) {
	m := squashSubject.FindStringSubmatch(c.Subject)
	if m == nil && c.Merge {
		m = mergeSubject.FindStringSubmatch(c.Subject)
	}
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[1]) // at most nine digits, so it always fits
	return n, true
}

// title returns the pull request's title. A merge commit's subject holds only
// the branch name, and its title comes next.
func title(c changeset.MainlineCommit) string {
	first, _, _ := strings.Cut(strings.TrimSpace(c.Body), "\n")
	if c.Merge && first != "" && mergeSubject.MatchString(c.Subject) {
		return first
	}
	return c.Subject
}

// parallel calls work(0) to work(n-1), several at once, and waits for them.
func parallel(n int, work func(i int)) {
	next := make(chan int)
	var workers sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		workers.Go(func() {
			for i := range next {
				work(i)
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	workers.Wait()
}
