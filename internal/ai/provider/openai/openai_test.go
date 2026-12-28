package openai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zendern/priskinator/internal/ai/provider"
	"github.com/zendern/priskinator/internal/ai/provider/providertest"
)

const (
	key      = "sk-test"
	endpoint = "https://api.openai.com/v1"
)

var responses = providertest.Responses{
	Finished: `{"id":"c1","model":"gpt","choices":[{"finish_reason":"stop","message":{"content":"{\"risk\":\"low\"}","refusal":null}}],` +
		`"usage":{"prompt_tokens":1200,"completion_tokens":250}}`,
	CutOff:   `{"id":"c1","model":"gpt","choices":[{"finish_reason":"length","message":{"content":"{\"risk\":\"low\"}"}}]}`,
	Declined: `{"id":"c1","model":"gpt","choices":[{"finish_reason":"stop","message":{"content":null,"refusal":"I can't rate the risk."}}]}`,
	Empty:    `{"id":"c1","model":"gpt","choices":[{"finish_reason":"stop","message":{"content":""}}]}`,
	Invalid:  `{"error":{"message":"bad\n::error::","type":"invalid_request_error"}}`,
}

func getenv(name string) string { return map[string]string{keyVariable: key + "\n"}[name] }

func TestContract(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		if err := providertest.Check(t.Context(), func(rt http.RoundTripper) (provider.Provider, error) {
			return New(Config{Model: "gpt", Endpoint: endpoint, Getenv: getenv, Transport: rt})
		}, responses); err != nil {
			t.Error(err)
		}
	})
}

// answer is one response; server gives its answers in turn and repeats the
// last one.
type answer struct {
	status     int
	body       string
	retryAfter string
	err        error
	broken     bool
}

type server struct {
	answers []answer
	seen    []*http.Request
	bodies  []string
}

func (s *server) RoundTrip(r *http.Request) (*http.Response, error) {
	next := s.answers[min(len(s.seen), len(s.answers)-1)]
	body, _ := io.ReadAll(r.Body)
	s.seen, s.bodies = append(s.seen, r), append(s.bodies, string(body))
	if next.err != nil {
		return nil, next.err
	}
	content := io.Reader(strings.NewReader(next.body))
	if next.broken {
		content = brokenBody{}
	}
	return &http.Response{StatusCode: next.status, Header: http.Header{"Retry-After": {next.retryAfter}}, Body: io.NopCloser(content), Request: r}, nil
}

type brokenBody struct{}

func (brokenBody) Read([]byte) (int, error) { return 0, errors.New("connection reset") }

func complete(ctx context.Context, t *testing.T, s *server, cfg Config) (provider.Reply, error) {
	t.Helper()
	cfg.Model, cfg.Transport = "gpt", s
	if cfg.Endpoint == "" {
		cfg.Endpoint = endpoint
	}
	if cfg.Getenv == nil {
		cfg.Getenv = getenv
	}
	p, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return p.Complete(ctx, provider.Request{System: "s", Input: "i", Schema: []byte(`{"type":"object"}`), MaxOutputTokens: 9})
}

func TestCompleteRequest(t *testing.T) {
	for address, want := range map[string]struct{ sentTo, capField string }{
		endpoint:                       {"https://api.openai.com/v1/chat/completions", "max_completion_tokens"},
		"https://eu.api.openai.com/v1": {"https://eu.api.openai.com/v1/chat/completions", "max_completion_tokens"},
		"https://corp.openai.azure.com/openai/v1/": {"https://corp.openai.azure.com/openai/v1/chat/completions", "max_completion_tokens"},
		"https://api.mistral.ai/v1":                {"https://api.mistral.ai/v1/chat/completions", "max_tokens"},
	} {
		s := &server{answers: []answer{{status: http.StatusOK, body: responses.Finished}}}
		if _, err := complete(t.Context(), t, s, Config{Endpoint: address}); err != nil {
			t.Fatal(err)
		}
		r := s.seen[0]
		if r.Method != http.MethodPost || r.URL.String() != want.sentTo || r.Header.Get("Authorization") != "Bearer "+key {
			t.Errorf("sent %s %s with %v", r.Method, r.URL, r.Header)
		}
		var sent any
		if err := json.Unmarshal([]byte(s.bodies[0]), &sent); err != nil {
			t.Fatal(err)
		}
		got, _ := json.Marshal(sent)
		body := `{"` + want.capField + `":9,"messages":[{"content":"s","role":"system"},{"content":"i","role":"user"}],"model":"gpt",` +
			`"response_format":{"json_schema":{"name":"assessment","schema":{"type":"object"},"strict":true},"type":"json_schema"}}`
		if string(got) != body {
			t.Errorf("sent %s\nwant %s", got, body)
		}
	}
}

func TestCompleteWithoutAKey(t *testing.T) {
	s := &server{answers: []answer{{status: http.StatusOK, body: responses.Finished}}}
	if _, err := complete(t.Context(), t, s, Config{Getenv: func(string) string { return "" }}); err != nil {
		t.Fatal(err)
	}
	if _, set := s.seen[0].Header["Authorization"]; set {
		t.Error("sent an Authorization header without a key")
	}
	s = &server{answers: []answer{{status: http.StatusUnauthorized, body: `{"message":"no key"}`}}}
	if _, err := complete(t.Context(), t, s, Config{Getenv: func(string) string { return "" }}); err == nil || err.Error() != `openai-compatible: status 401: "no key"` {
		t.Errorf("error = %v", err)
	}
}

func TestCompleteErrors(t *testing.T) {
	big := strings.Repeat(" ", maxResponse-2) + "{}"
	for name, tc := range map[string]struct {
		answer answer
		want   string
		sent   int
	}{
		"filtered":          {answer{status: 200, body: `{"choices":[{"finish_reason":"content_filter"}]}`}, "the model declined the request", 1},
		"unknown reason":    {answer{status: 200, body: `{"choices":[{"finish_reason":"x\n"}]}`}, `the answer stopped early ("x\n")`, 1},
		"no choices":        {answer{status: 200, body: `{}`}, "empty response", 1},
		"not JSON":          {answer{status: 200, body: `<html>`}, "the response is not a chat completion", 1},
		"at the size limit": {answer{status: 200, body: big}, "empty response", 1},
		"too large":         {answer{status: 200, body: big + " "}, "the response is larger than 4194304 bytes", 1},
		"key echoed":        {answer{status: 401, body: `{"error":{"message":"bad key ` + key + `"}}`}, `status 401: "bad key [redacted]"`, 1},
		"no message":        {answer{status: 400, body: `{}`}, "status 400", 1},
		"error page":        {answer{status: 404, body: `<html>`}, "status 404", 1},
		"timed out":         {answer{status: 408}, "status 408", 3},
		"rate limited":      {answer{status: 429}, "status 429", 3},
		"server error":      {answer{status: 500}, "status 500", 3},
		"not quite":         {answer{status: 499}, "status 499", 1},
		"cut connection":    {answer{status: 200, broken: true}, "read response: connection reset", 3},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &server{answers: []answer{tc.answer}}
				reply, err := complete(t.Context(), t, s, Config{})
				if err == nil || err.Error() != prefixed(tc.want) || reply.Output != nil {
					t.Errorf("Complete = %+v, %v, want %q", reply, err, tc.want)
				}
				if len(s.seen) != tc.sent {
					t.Errorf("sent %d times, want %d", len(s.seen), tc.sent)
				}
			})
		})
	}
}

func prefixed(message string) string { return name + ": " + message }

func TestCompleteCutsALongMessage(t *testing.T) {
	s := &server{answers: []answer{{status: 400, body: `{"message":"` + strings.Repeat("z", 1000) + `"}`}}}
	if _, err := complete(t.Context(), t, s, Config{}); err == nil || strings.Count(err.Error(), "z") != maxMessage {
		t.Errorf("error = %v", err)
	}
}

func TestCompleteWaitsBetweenAttempts(t *testing.T) {
	finished := answer{status: http.StatusOK, body: responses.Finished}
	for name, tc := range map[string]struct {
		answers []answer
		want    time.Duration
	}{
		"longer each time": {[]answer{{status: 503}, {err: errors.New("reset")}, finished}, 3 * time.Second},
		"as asked":         {[]answer{{status: 429, retryAfter: "20"}, finished}, 20 * time.Second},
		"never less":       {[]answer{{status: 429, retryAfter: "-5"}, finished}, time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				if _, err := complete(t.Context(), t, &server{answers: tc.answers}, Config{}); err != nil {
					t.Fatal(err)
				}
				if got := time.Since(start); got != tc.want {
					t.Errorf("waited %s, want %s", got, tc.want)
				}
			})
		})
	}
}

func TestCompleteStopsWaitingAtTheDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		start := time.Now()
		s := &server{answers: []answer{{status: 429, retryAfter: "3600"}}}
		if _, err := complete(ctx, t, s, Config{}); err == nil || err.Error() != "openai-compatible: status 429" {
			t.Errorf("error = %v", err)
		}
		if got := time.Since(start); got != 5*time.Second || len(s.seen) != 1 {
			t.Errorf("stopped after %s and %d requests", got, len(s.seen))
		}
	})
}

func TestCompleteBrokenSchema(t *testing.T) {
	s := &server{answers: []answer{{status: 200}}}
	p, err := New(Config{Model: "m", Endpoint: endpoint, Getenv: getenv, Transport: s})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Complete(t.Context(), provider.Request{Schema: []byte("[")}); err == nil || len(s.seen) != 0 {
		t.Errorf("error = %v after %d requests", err, len(s.seen))
	}
}

func TestNewRefuses(t *testing.T) {
	if p, err := New(Config{Endpoint: endpoint, Getenv: getenv}); p != nil || err == nil || err.Error() != "openai-compatible: no model configured" {
		t.Errorf("New = %v, %v", p, err)
	}
	if p, err := New(Config{Model: "m", Getenv: getenv}); p != nil || err == nil || !strings.HasPrefix(err.Error(), "openai-compatible: endpoint: ") {
		t.Errorf("New = %v, %v", p, err)
	}
}
