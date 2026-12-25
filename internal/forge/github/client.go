package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/go-github/v94/github"
)

const (
	userAgent      = "priskinator"
	requestTimeout = 30 * time.Second
	pageSize       = 100

	// fallbackWait is how long to wait when GitHub reports a rate limit
	// without saying when it ends. GitHub asks for at least a minute.
	fallbackWait = time.Minute
	// waitMargin is added to the wait GitHub asks for, so that a small clock
	// difference doesn't send the retry too early.
	waitMargin = time.Second
)

// Options configures a Client. The zero value reads public repositories
// without a token and never waits for a rate limit.
type Options struct {
	// Token authenticates every request. Empty means unauthenticated, which
	// reads public repositories only, at a much lower rate limit.
	Token string
	// MaxWait is the most time one API request may spend waiting for rate
	// limits to end before the rate limit error is returned. A long offline
	// run can afford an hour; the gate can't.
	MaxWait time.Duration
	// Transport sends the requests. Nil means http.DefaultTransport.
	Transport http.RoundTripper
}

// Client reads pull requests from GitHub and posts check runs.
type Client struct {
	api     *github.Client
	maxWait time.Duration
}

// New returns a client for github.com.
func New(opts Options) (*Client, error) {
	transport := opts.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	settings := []github.ClientOptionsFunc{
		github.WithUserAgent(userAgent),
		github.WithTimeout(requestTimeout),
		github.WithTransport(transport),
	}
	if opts.Token != "" {
		settings = append(settings, github.WithAuthToken(opts.Token))
	}
	api, err := github.NewClient(settings...)
	if err != nil {
		return nil, fmt.Errorf("create GitHub client: %w", err)
	}
	return &Client{api: api, maxWait: opts.MaxWait}, nil
}

// TokenFromEnv returns the token in GH_TOKEN or, when that is empty,
// GITHUB_TOKEN: the same variables, in the same order, as the gh CLI. It
// returns "" when neither is set. Callers pass os.Getenv.
func TokenFromEnv(getenv func(string) string) string {
	if token := strings.TrimSpace(getenv("GH_TOKEN")); token != "" {
		return token
	}
	return strings.TrimSpace(getenv("GITHUB_TOKEN"))
}

// Repo names a GitHub repository.
type Repo struct {
	Owner string
	Name  string
}

// repoPattern allows only the characters GitHub allows in owner and
// repository names, so a name can't change the path of an API request.
var repoPattern = regexp.MustCompile(`^([A-Za-z0-9_-]+)/([A-Za-z0-9._-]+)$`)

// ParseRepo reads a repository written as owner/name.
func ParseRepo(s string) (Repo, error) {
	m := repoPattern.FindStringSubmatch(s)
	if m == nil || m[2] == "." || m[2] == ".." {
		return Repo{}, fmt.Errorf("repository %q: want owner/name", s)
	}
	return Repo{Owner: m[1], Name: m[2]}, nil
}

func (r Repo) String() string { return r.Owner + "/" + r.Name }

// retry calls request, and calls it again after each rate limit it hits for
// as long as the waits add up to no more than maxWait. After that it returns
// the rate limit error.
func (c *Client) retry(ctx context.Context, request func() error) error {
	var waited time.Duration
	for {
		err := request()
		wait := rateLimitWait(err)
		if wait == 0 || waited+wait > c.maxWait {
			return err
		}
		waited += wait
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// rateLimitWait returns how long to wait before repeating a request that
// failed with err, or 0 when err is not a rate limit.
func rateLimitWait(err error) time.Duration {
	var wait time.Duration
	var primary *github.RateLimitError
	var secondary *github.AbuseRateLimitError
	if errors.As(err, &primary) {
		wait = time.Until(primary.Rate.Reset.Time)
	} else if errors.As(err, &secondary) {
		wait = secondary.GetRetryAfter()
	} else {
		return 0
	}
	if wait <= 0 {
		return fallbackWait
	}
	return wait + waitMargin
}

// everyPage calls fetch for each page of a list, in order, until the last page
// or until fetch returns more == false.
func (c *Client) everyPage(ctx context.Context, fetch func(page github.ListOptions) (resp *github.Response, more bool, err error)) error {
	page := github.ListOptions{PerPage: pageSize}
	for {
		var resp *github.Response
		var more bool
		err := c.retry(ctx, func() error {
			var err error
			resp, more, err = fetch(page)
			return err
		})
		if err != nil {
			return err
		}
		if !more || resp.NextPage == 0 {
			return nil
		}
		page.Page = resp.NextPage
	}
}
