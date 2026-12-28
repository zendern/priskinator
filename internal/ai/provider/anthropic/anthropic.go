// Package anthropic is the adapter for the Claude API, through Anthropic's Go
// SDK (ADR 0046). The bedrock and vertex packages reuse it for Claude on those
// clouds.
package anthropic

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	sdk "github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/zendern/priskinator/internal/ai/provider"
)

const (
	name            = "anthropic"
	defaultEndpoint = "https://api.anthropic.com"
	// keyVariable is the environment variable that holds the API key.
	keyVariable = "ANTHROPIC_API_KEY"
	// maxMessage bounds what is repeated of an error response.
	maxMessage = 300
	redacted   = "[redacted]"
)

// Config says which model to call and where.
type Config struct {
	// Model is the model ID, from the policy.
	Model string
	// Endpoint is the API's https address, from the policy. Empty means
	// Anthropic's own.
	Endpoint string
	// Getenv reads the environment. Callers pass os.Getenv. Only the API key
	// comes from it.
	Getenv func(string) string
	// Transport sends the requests; nil means http.DefaultTransport.
	Transport http.RoundTripper
}

type claude struct {
	name     string
	model    string
	key      string
	messages sdk.MessageService
}

// Wrap returns the provider that calls one Claude model through messages.
// Errors start with name, and key is cut from them unless it is empty.
func Wrap(name, model, key string, messages sdk.MessageService) (provider.Provider, error) {
	if model == "" {
		return nil, fmt.Errorf("%s: no model configured", name)
	}
	return &claude{name: name, model: model, key: key, messages: messages}, nil
}

// New returns the provider for cfg.
func New(cfg Config) (provider.Provider, error) {
	endpoint, err := provider.Endpoint(cmp.Or(cfg.Endpoint, defaultEndpoint))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	key := strings.TrimSpace(cfg.Getenv(keyVariable))
	if key == "" {
		return nil, fmt.Errorf("%s: %s is not set", name, keyVariable)
	}
	client := sdk.NewClient(
		// The SDK would otherwise take an address, headers and credentials from
		// the environment, and the policy alone decides where code goes (ADR 0025).
		option.WithoutEnvironmentDefaults(),
		option.WithBaseURL(endpoint.String()),
		option.WithAPIKey(key),
		option.WithHTTPClient(provider.HTTPClient(cfg.Transport)),
	)
	return Wrap(name, cfg.Model, key, client.Messages)
}

// Complete implements provider.Provider. The SDK retries temporary failures
// until ctx is done.
func (c *claude) Complete(ctx context.Context, req provider.Request) (provider.Reply, error) {
	schema, err := outputSchema(req.Schema)
	if err != nil {
		return provider.Reply{}, fmt.Errorf("%s: output schema: %w", c.name, err)
	}
	msg, err := c.messages.New(ctx, sdk.MessageNewParams{
		Model:        c.model,
		MaxTokens:    int64(req.MaxOutputTokens),
		System:       []sdk.TextBlockParam{{Text: req.System}},
		Messages:     []sdk.MessageParam{sdk.NewUserMessage(sdk.NewTextBlock(req.Input))},
		OutputConfig: sdk.OutputConfigParam{Format: sdk.JSONOutputFormatParam{Schema: schema}},
	})
	if err != nil {
		return provider.Reply{}, c.explain(err)
	}
	if msg == nil {
		return provider.Reply{}, fmt.Errorf("%s: empty response", c.name)
	}
	if msg.StopReason != sdk.StopReasonEndTurn {
		return provider.Reply{}, fmt.Errorf("%s: %w", c.name, stopped(msg))
	}
	// The JSON is in the last text block.
	text := ""
	for _, block := range msg.Content {
		if block.Type == "text" {
			text = block.Text
		}
	}
	if text == "" {
		return provider.Reply{}, fmt.Errorf("%s: the response has no text", c.name)
	}
	return provider.Reply{
		Output:    []byte(text),
		Model:     msg.Model,
		RequestID: msg.ID,
		Usage: provider.Usage{
			InputTokens:  msg.Usage.InputTokens + msg.Usage.CacheCreationInputTokens + msg.Usage.CacheReadInputTokens,
			OutputTokens: msg.Usage.OutputTokens,
		},
	}, nil
}

// outputSchema returns the schema as the SDK takes it. The model writes an
// object's properties in the order the schema lists them, so nested values
// stay raw JSON: Go would sort their keys.
func outputSchema(schema []byte) (map[string]any, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(schema, &fields); err != nil {
		return nil, err
	}
	out := make(map[string]any, len(fields))
	for name, value := range fields {
		out[name] = value
	}
	return out, nil
}

// stopped says why an answer that isn't finished can't be used. Its text can
// break the schema, or match it by luck while cut short.
func stopped(msg *sdk.Message) error {
	switch msg.StopReason {
	case sdk.StopReasonMaxTokens:
		return errors.New("the answer reached the output token cap")
	case sdk.StopReasonRefusal:
		return fmt.Errorf("the model declined the request (category %.*q)", maxMessage, msg.StopDetails.Category)
	default:
		return fmt.Errorf("the answer stopped early (%.*q)", maxMessage, msg.StopReason)
	}
}

// explain describes a failed call without the request or the raw response.
// Quoting keeps a line break in the provider's message from starting a GitHub
// Actions command in the log, and the key is cut in case it is echoed.
func (c *claude) explain(err error) error {
	var refused *sdk.Error
	if !errors.As(err, &refused) {
		return fmt.Errorf("%s: request failed: %w", c.name, err)
	}
	text := refused.Message
	if text == "" {
		// Amazon Bedrock puts its message at the top.
		var body struct{ Message string }
		if json.Unmarshal([]byte(refused.RawJSON()), &body) == nil {
			text = body.Message
		}
	}
	if c.key != "" {
		text = strings.ReplaceAll(text, c.key, redacted)
	}
	return fmt.Errorf("%s: status %d %q: %.*q", c.name, refused.StatusCode, refused.Type(), maxMessage, text)
}
