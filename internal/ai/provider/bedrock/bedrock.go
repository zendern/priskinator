// Package bedrock is the adapter for Claude models on Amazon Bedrock (ADR
// 0046).
package bedrock

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	sdk "github.com/anthropics/anthropic-sdk-go/v2"
	sdkbedrock "github.com/anthropics/anthropic-sdk-go/v2/bedrock"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/aws/aws-sdk-go-v2/config"

	"github.com/zendern/priskinator/internal/ai/provider"
	"github.com/zendern/priskinator/internal/ai/provider/anthropic"
)

const name = "bedrock"

// Config says which model to call and where.
type Config struct {
	// Model is the Bedrock model or inference profile ID, from the policy.
	Model string
	// Endpoint is the bedrock-runtime address, from the policy. It is required
	// because it names the region the code goes to.
	Endpoint string
	// Transport sends the requests; nil means http.DefaultTransport.
	Transport http.RoundTripper
}

// runtimeHost matches a bedrock-runtime host, VPC endpoints included, and
// takes the region from it.
var runtimeHost = regexp.MustCompile(`(?:^|\.)bedrock-runtime(?:-fips)?\.([a-z0-9-]+)\.(?:vpce\.)?amazonaws\.com(?:\.cn)?$`)

// New returns the provider for cfg. Credentials come from the AWS default
// chain, such as the role a GitHub Actions job assumed. The region doesn't:
// AWS_REGION is ignored.
func New(ctx context.Context, cfg Config) (provider.Provider, error) {
	endpoint, err := provider.Endpoint(cfg.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	host := runtimeHost.FindStringSubmatch(endpoint.Hostname())
	if host == nil {
		return nil, errors.New("bedrock: endpoint: want a bedrock-runtime address, such as https://bedrock-runtime.us-east-1.amazonaws.com")
	}
	account, err := config.LoadDefaultConfig(ctx, config.WithRegion(host[1]))
	if err != nil {
		return nil, fmt.Errorf("%s: AWS configuration: %w", name, err)
	}
	client := sdk.NewClient(
		option.WithHTTPClient(provider.HTTPClient(cfg.Transport)),
		sdkbedrock.WithConfig(account),
		// Last, so that it wins over ANTHROPIC_BEDROCK_BASE_URL.
		option.WithBaseURL(endpoint.String()),
	)
	return anthropic.Wrap(name, cfg.Model, "", client.Messages)
}
