// Package broker gets the short-lived GitHub token the gate publishes with. No
// secret is stored in the repository: a provider proves which workflow is
// running and gets a token for one repository in return (ADR 0017).
//
// The configuration must come from the gate's caller on the default branch,
// never from the pull request, because it names who is trusted with the proof.
package broker

import (
	"context"
	"fmt"
	"io"
	"net/http"
)

// Provider returns a token for one repository.
type Provider interface {
	// Token returns a token for repository, written owner/name. Any failure is
	// an error; there is no fallback to another credential.
	Token(ctx context.Context, repository string) (Token, error)
}

// redacted is what every way of printing a Token gives.
const redacted = "[redacted]"

// Token is a GitHub token. Printing or encoding it gives a placeholder, so it
// can't reach a log or an output by accident. Only Reveal returns the value.
type Token struct{ value string }

// Reveal returns the token itself, to authenticate a request with.
func (t Token) Reveal() string { return t.value }

// Format prints the placeholder for every fmt verb.
func (t Token) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, redacted) }

// MarshalText makes encoders, such as encoding/json and log/slog, write the
// placeholder.
func (t Token) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// OctoSTS is the name of the octo-sts provider, the only one so far.
const OctoSTS = "octo-sts"

// Config selects and configures a provider.
type Config struct {
	// Provider is the provider's name. Empty means OctoSTS.
	Provider string
	// URL is the broker's https address. Empty means the public octo-sts.dev.
	URL string
	// Audience is the audience the broker expects in the proof. Empty means
	// the host in URL, which is octo-sts's own default.
	Audience string
	// Identity names the trust policy in the repository,
	// .github/chainguard/<identity>.sts.yaml. Empty means "priskinator".
	Identity string
	// Getenv reads the environment GitHub Actions gives a job. Callers pass
	// os.Getenv.
	Getenv func(string) string
	// Transport sends the requests; nil means http.DefaultTransport.
	Transport http.RoundTripper
}

// New returns the provider cfg selects.
func New(cfg Config) (Provider, error) {
	if cfg.Provider != "" && cfg.Provider != OctoSTS {
		return nil, fmt.Errorf("unknown token provider %q: want %s", cfg.Provider, OctoSTS)
	}
	return newOctoSTS(cfg)
}
