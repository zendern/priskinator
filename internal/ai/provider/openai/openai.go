// Package openai is the adapter for any endpoint that speaks OpenAI's chat
// completions API, such as OpenAI, Mistral or a self-hosted model server (ADR
// 0046). It uses plain HTTP: OpenAI's SDK follows OpenAI, and the adapter
// needs only the few fields that every such server knows.
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zendern/priskinator/internal/ai/provider"
)

const (
	name = "openai-compatible"
	// keyVariable is the environment variable that holds the API key.
	keyVariable = "OPENAI_API_KEY"
	// attempts is how often a request is sent when the endpoint fails or can't
	// be reached. A refused request is never retried.
	attempts = 3
	// maxResponse and maxMessage bound what is read of a response, and what is
	// repeated of an error.
	maxResponse = 4_194_304 // 4 MiB
	maxMessage  = 300
	redacted    = "[redacted]"
)

// Config says which model to call and where.
type Config struct {
	// Model is the model name, from the policy.
	Model string
	// Endpoint is the API's https address, from the policy, up to the version,
	// such as https://api.openai.com/v1. It is required: no server is the
	// default.
	Endpoint string
	// Getenv reads the environment. Callers pass os.Getenv. Only the API key
	// comes from it. Without one the request has none, which some self-hosted
	// servers allow.
	Getenv func(string) string
	// Transport sends the requests; nil means http.DefaultTransport.
	Transport http.RoundTripper
}

type compatible struct {
	address  string
	model    string
	key      string
	capField string
	client   *http.Client
}

// New returns the provider for cfg.
func New(cfg Config) (provider.Provider, error) {
	if cfg.Model == "" {
		return nil, fmt.Errorf("%s: no model configured", name)
	}
	endpoint, err := provider.Endpoint(cfg.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return &compatible{
		address:  endpoint.JoinPath("chat", "completions").String(),
		model:    cfg.Model,
		key:      strings.TrimSpace(cfg.Getenv(keyVariable)),
		capField: capField(endpoint.Hostname()),
		client:   provider.HTTPClient(cfg.Transport),
	}, nil
}

// capField is the name of the output token cap at host. OpenAI replaced
// max_tokens, and its reasoning models refuse the old name. Other servers
// often know only the old one.
func capField(host string) string {
	if host == "api.openai.com" || strings.HasSuffix(host, ".api.openai.com") || strings.HasSuffix(host, ".openai.azure.com") {
		return "max_completion_tokens"
	}
	return "max_tokens"
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// completion is the part of the response that is read.
type completion struct {
	ID      string
	Model   string
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct{ Content, Refusal string }
	}
	Usage struct {
		PromptTokens     int64 `json:"prompt_tokens"`
		CompletionTokens int64 `json:"completion_tokens"`
	}
}

// Complete implements provider.Provider.
func (c *compatible) Complete(ctx context.Context, req provider.Request) (provider.Reply, error) {
	body, err := json.Marshal(map[string]any{
		"model":    c.model,
		"messages": []message{{Role: "system", Content: req.System}, {Role: "user", Content: req.Input}},
		c.capField: req.MaxOutputTokens,
		"response_format": map[string]any{
			"type":        "json_schema",
			"json_schema": map[string]any{"name": "assessment", "strict": true, "schema": json.RawMessage(req.Schema)},
		},
	})
	if err != nil {
		return provider.Reply{}, fmt.Errorf("%s: output schema: %w", name, err)
	}
	data, err := c.send(ctx, body)
	if err != nil {
		return provider.Reply{}, fmt.Errorf("%s: %w", name, err)
	}
	reply, err := read(data)
	if err != nil {
		return provider.Reply{}, fmt.Errorf("%s: %w", name, err)
	}
	return reply, nil
}

// read returns the answer in a response, or why there is none that can be used.
// Its errors never repeat the model's text.
func read(data []byte) (provider.Reply, error) {
	var got completion
	if json.Unmarshal(data, &got) != nil {
		return provider.Reply{}, errors.New("the response is not a chat completion")
	}
	if len(got.Choices) == 0 {
		return provider.Reply{}, errors.New("empty response")
	}
	choice := got.Choices[0]
	if choice.Message.Refusal != "" || choice.FinishReason == "content_filter" {
		return provider.Reply{}, errors.New("the model declined the request")
	}
	if choice.FinishReason == "length" {
		return provider.Reply{}, errors.New("the answer reached the output token cap")
	}
	if choice.FinishReason != "stop" {
		return provider.Reply{}, fmt.Errorf("the answer stopped early (%.*q)", maxMessage, choice.FinishReason)
	}
	if choice.Message.Content == "" {
		return provider.Reply{}, errors.New("the response has no text")
	}
	return provider.Reply{
		Output:    []byte(choice.Message.Content),
		Model:     got.Model,
		RequestID: got.ID,
		Usage:     provider.Usage{InputTokens: got.Usage.PromptTokens, OutputTokens: got.Usage.CompletionTokens},
	}, nil
}

// temporary is a failure worth another attempt, after a wait when the endpoint
// asked for one.
type temporary struct {
	error
	wait time.Duration
}

func (t temporary) Unwrap() error { return t.error }

// send posts body, trying again after a temporary failure until ctx is done.
func (c *compatible) send(ctx context.Context, body []byte) ([]byte, error) {
	for failed := range attempts - 1 {
		data, err := c.sendOnce(ctx, body)
		var again temporary
		if !errors.As(err, &again) {
			return data, err
		}
		timer := time.NewTimer(max(again.wait, time.Duration(failed+1)*time.Second))
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, err
		case <-timer.C:
		}
	}
	return c.sendOnce(ctx, body)
}

func (c *compatible) sendOnce(ctx context.Context, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "priskinator")
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, temporary{error: fmt.Errorf("request failed: %w", err)}
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, temporary{error: fmt.Errorf("read response: %w", err)}
	}
	if len(data) > maxResponse {
		return nil, fmt.Errorf("the response is larger than %d bytes", maxResponse)
	}
	if resp.StatusCode == http.StatusOK {
		return data, nil
	}
	refused := fmt.Errorf("status %d%s", resp.StatusCode, c.reason(data))
	if resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusTooManyRequests ||
		resp.StatusCode >= http.StatusInternalServerError {
		seconds, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		return nil, temporary{error: refused, wait: time.Duration(seconds) * time.Second}
	}
	return nil, refused
}

// reason returns the message in an error response as ": <quoted text>", or ""
// when it gives none. Quoting keeps a line break in it from starting a GitHub
// Actions command in the log, and the key is cut in case it is echoed.
func (c *compatible) reason(data []byte) string {
	var body struct {
		Message string
		Error   struct{ Message string }
	}
	if json.Unmarshal(data, &body) != nil {
		return ""
	}
	text := body.Error.Message
	if text == "" {
		text = body.Message
	}
	if text == "" {
		return ""
	}
	if c.key != "" {
		text = strings.ReplaceAll(text, c.key, redacted)
	}
	return fmt.Sprintf(": %.*q", maxMessage, text)
}
