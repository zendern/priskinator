// Package vertex is the adapter for Claude models on Google Vertex AI (ADR
// 0046).
package vertex

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
	sdkvertex "github.com/anthropics/anthropic-sdk-go/v2/vertex"
	"golang.org/x/oauth2/google"

	"github.com/zendern/priskinator/internal/ai/provider"
	"github.com/zendern/priskinator/internal/ai/provider/anthropic"
)

const name = "vertex"

// Config says which model to call and where.
type Config struct {
	// Model is the Vertex AI model ID, from the policy.
	Model string
	// Endpoint is the address up to the location, from the policy, such as
	// https://aiplatform.googleapis.com/v1/projects/my-project/locations/global.
	// It is required because it names the project and location the code goes to.
	Endpoint string
	// Credentials sign the requests; nil means Google's Application Default
	// Credentials.
	Credentials *google.Credentials
	// Transport sends the requests; nil means http.DefaultTransport.
	Transport http.RoundTripper
}

var (
	apiHost  = regexp.MustCompile(`^(?:[a-z0-9-]+-)?aiplatform\.(?:[a-z0-9-]+\.rep\.)?googleapis\.com$`)
	location = regexp.MustCompile(`^/v1/projects/([a-z0-9.:-]+)/locations/([a-z0-9-]+)/?$`)
)

// New returns the provider for cfg.
func New(ctx context.Context, cfg Config) (provider.Provider, error) {
	endpoint, err := provider.Endpoint(cfg.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	place := location.FindStringSubmatch(endpoint.Path)
	if place == nil || !apiHost.MatchString(endpoint.Host) {
		return nil, errors.New("vertex: endpoint: want https://<host>.googleapis.com/v1/projects/<project>/locations/<location>")
	}
	client, err := sdkvertex.NewClient(ctx,
		sdkvertex.ClientConfig{ProjectID: place[1], Region: place[2], Credentials: cfg.Credentials},
		option.WithHTTPClient(provider.HTTPClient(cfg.Transport)),
		option.WithBaseURL("https://"+endpoint.Host),
	)
	if err != nil {
		return nil, err
	}
	return anthropic.Wrap(name, cfg.Model, "", client.Messages)
}
