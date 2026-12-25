package broker

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	defaultURL      = "https://octo-sts.dev"
	defaultIdentity = "priskinator"

	requestTimeout = 30 * time.Second
	// attempts is how often a request is sent when the other side fails or
	// can't be reached. A refusal is final and is never retried.
	attempts = 3
	// maxResponse and maxMessage bound what is read from, and repeated of, a
	// response.
	maxResponse = 65536
	maxMessage  = 300
)

// octoSTS exchanges the workflow run's GitHub OIDC token at an octo-sts broker
// (https://github.com/octo-sts/app) for an installation token of the broker's
// App, limited by the repository's trust policy.
type octoSTS struct {
	broker   *url.URL
	audience string
	identity string
	getenv   func(string) string
	client   *http.Client
}

// identityName is a single path segment, because the broker puts the name into
// the trust policy's path. The first character can't be a dot.
var identityName = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]*$`)

func newOctoSTS(cfg Config) (Provider, error) {
	broker, err := secureURL(cmp.Or(cfg.URL, defaultURL))
	if err != nil {
		return nil, fmt.Errorf("token broker URL: %w", err)
	}
	if broker.RawQuery != "" {
		return nil, errors.New("token broker URL: must not have a query")
	}
	identity := cmp.Or(cfg.Identity, defaultIdentity)
	if !identityName.MatchString(identity) {
		return nil, fmt.Errorf("trust policy identity %q: want a file name without .sts.yaml", identity)
	}
	return &octoSTS{
		broker:   broker.JoinPath("sts", "exchange"),
		audience: cmp.Or(cfg.Audience, broker.Hostname()),
		identity: identity,
		getenv:   cfg.Getenv,
		client: &http.Client{
			Transport: cfg.Transport,
			Timeout:   requestTimeout,
			// A redirect would send the credential somewhere the
			// configuration doesn't name.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// secureURL parses an https URL. Both requests carry a credential, so plain
// http is refused. The error doesn't repeat the URL, which may hold a password.
func secureURL(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return nil, errors.New("want https://host without a user name")
	}
	return u, nil
}

// Token implements Provider.
func (o *octoSTS) Token(ctx context.Context, repository string) (Token, error) {
	proof, err := o.proof(ctx)
	if err != nil {
		return Token{}, fmt.Errorf("GitHub OIDC token: %w", err)
	}
	exchange := *o.broker
	exchange.RawQuery = url.Values{"scope": {repository}, "identity": {o.identity}}.Encode()
	value, err := o.fetch(ctx, exchange.String(), proof, "token")
	if err != nil {
		return Token{}, fmt.Errorf("exchange at %s for %s as %s: %w", o.broker.Host, repository, o.identity, err)
	}
	return Token{value: value}, nil
}

// proof asks the Actions runner for an OIDC token that says which workflow, on
// which ref and event, is running.
func (o *octoSTS) proof(ctx context.Context) (string, error) {
	address, credential := o.getenv("ACTIONS_ID_TOKEN_REQUEST_URL"), o.getenv("ACTIONS_ID_TOKEN_REQUEST_TOKEN")
	if address == "" || credential == "" {
		return "", errors.New("not available; the job needs the id-token: write permission in GitHub Actions")
	}
	u, err := secureURL(address)
	if err != nil {
		return "", fmt.Errorf("ACTIONS_ID_TOKEN_REQUEST_URL: %w", err)
	}
	q := u.Query()
	q.Set("audience", o.audience)
	u.RawQuery = q.Encode()
	return o.fetch(ctx, u.String(), credential, "value")
}

// errTemporary marks a failure worth another attempt.
var errTemporary = errors.New("temporary failure")

// fetch reads one string field from a JSON response, trying again after a
// temporary failure.
func (o *octoSTS) fetch(ctx context.Context, address, credential, field string) (string, error) {
	var value string
	var err error
	for attempt := range attempts {
		if waitErr := wait(ctx, time.Duration(attempt)*time.Second); waitErr != nil {
			return "", waitErr
		}
		value, err = o.fetchOnce(ctx, address, credential, field)
		if !errors.Is(err, errTemporary) {
			return value, err
		}
	}
	return "", err
}

func wait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (o *octoSTS) fetchOnce(ctx context.Context, address, credential, field string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+credential)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "priskinator")
	resp, err := o.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errTemporary, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return "", fmt.Errorf("%w: read response: %w", errTemporary, err)
	}
	if resp.StatusCode >= http.StatusInternalServerError || resp.StatusCode == http.StatusTooManyRequests {
		return "", fmt.Errorf("%w: %s%s", errTemporary, resp.Status, message(body, credential))
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s%s", resp.Status, message(body, credential))
	}
	// The errors below don't repeat the body, which may hold the token.
	var fields map[string]any
	if json.Unmarshal(body, &fields) != nil {
		return "", errors.New("the response is not a JSON object")
	}
	value, _ := fields[field].(string)
	if value == "" {
		return "", fmt.Errorf("the response has no %q", field)
	}
	return value, nil
}

// message returns the reason in an error response as ": <quoted text>", or ""
// when it gives none. Quoting keeps a line break in it from starting a GitHub
// Actions command in the log, and the credential is cut in case it is echoed.
func message(body []byte, credential string) string {
	var reason struct{ Message string }
	if json.Unmarshal(body, &reason) != nil || reason.Message == "" {
		return ""
	}
	text := strings.ReplaceAll(reason.Message, credential, redacted)
	return fmt.Sprintf(": %.*q", maxMessage, text)
}
