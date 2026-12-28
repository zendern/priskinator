package broker

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
)

const (
	defaultURL      = "https://octo-sts.dev"
	defaultIdentity = "priskinator"
)

// octoSTS exchanges the workflow run's GitHub OIDC token at an octo-sts broker
// (https://github.com/octo-sts/app) for an installation token of the broker's
// App, limited by the repository's trust policy.
type octoSTS struct {
	broker   *url.URL
	audience string
	identity string
	getenv   func(string) string
	client   client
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
		client:   newClient(cfg.Transport),
	}, nil
}

// Token implements Provider.
func (o *octoSTS) Token(ctx context.Context, repository string) (Token, error) {
	proof, err := o.client.proof(ctx, o.getenv, o.audience)
	if err != nil {
		return Token{}, fmt.Errorf("GitHub OIDC token: %w", err)
	}
	exchange := *o.broker
	exchange.RawQuery = url.Values{"scope": {repository}, "identity": {o.identity}}.Encode()
	value, err := o.client.fetch(ctx, exchange.String(), proof, "token")
	if err != nil {
		return Token{}, fmt.Errorf("exchange at %s for %s as %s: %w", o.broker.Host, repository, o.identity, err)
	}
	return Token{value: value}, nil
}
