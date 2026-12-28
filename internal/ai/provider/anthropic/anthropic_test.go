package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zendern/priskinator/internal/ai/provider"
)

const key = "sk-ant-test"

// answer is one response from the API.
type answer struct {
	status int
	body   string
	err    error
}

// api answers with its replies in turn and repeats the last one.
type api struct {
	answers []answer
	seen    []*http.Request
	bodies  []string
}

func (a *api) RoundTrip(r *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	a.seen, a.bodies = append(a.seen, r), append(a.bodies, string(body))
	next := a.answers[0]
	if len(a.answers) > 1 {
		a.answers = a.answers[1:]
	}
	if next.err != nil {
		return nil, next.err
	}
	return &http.Response{
		StatusCode: next.status,
		Header:     http.Header{"Content-Type": {"application/json"}, "Location": {"https://elsewhere.example/"}},
		Body:       io.NopCloser(strings.NewReader(next.body)),
		Request:    r,
	}, nil
}

func recorded(t *testing.T, name string) answer {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return answer{status: http.StatusOK, body: string(data)}
}

func getenv(name string) string {
	return map[string]string{keyVariable: key + "\n"}[name]
}

func complete(t *testing.T, a *api, cfg Config) (provider.Reply, error) {
	t.Helper()
	cfg.Transport, cfg.Getenv, cfg.Model = a, getenv, "claude-haiku-5-5"
	p, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	return p.Complete(ctx, provider.Request{
		System: "instructions", Input: "diff", MaxOutputTokens: 4000,
		Schema: []byte(`{"type":"object","properties":{"risk":{"type":"string"},"escalate":{"type":"boolean"}}}`),
	})
}

func TestComplete(t *testing.T) {
	// None of these may change where the request goes or what it carries.
	t.Setenv("ANTHROPIC_BASE_URL", "https://elsewhere.example")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "other-credential")
	t.Setenv("ANTHROPIC_CUSTOM_HEADERS", "X-Injected: yes")
	a := &api{answers: []answer{recorded(t, "assessed.json")}}
	got, err := complete(t, a, Config{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(got.Output), `{"risk":"high"`) || got.Model != "claude-haiku-5-5" || got.RequestID != "msg_01Assessed" {
		t.Errorf("reply = %+v", got)
	}
	if got.Usage != (provider.Usage{InputTokens: 1234, OutputTokens: 250}) {
		t.Errorf("usage = %+v", got.Usage)
	}

	r := a.seen[0]
	if r.Method != http.MethodPost || r.URL.String() != "https://api.anthropic.com/v1/messages" {
		t.Errorf("sent %s %s", r.Method, r.URL)
	}
	if r.Header.Get("Authorization") != "Bearer "+key || r.Header.Get("X-Injected") != "" {
		t.Errorf("headers = %v", r.Header)
	}
	var sent map[string]json.RawMessage
	if err := json.Unmarshal([]byte(a.bodies[0]), &sent); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"model":      `"claude-haiku-5-5"`,
		"max_tokens": `4000`,
		"system":     `[{"text":"instructions","type":"text"}]`,
		"messages":   `[{"content":[{"text":"diff","type":"text"}],"role":"user"}]`,
	} {
		if string(sent[name]) != want {
			t.Errorf("%s = %s, want %s", name, sent[name], want)
		}
		delete(sent, name)
	}
	// The properties keep the schema's order: risk before escalate.
	const properties = `"properties":{"risk":{"type":"string"},"escalate":{"type":"boolean"}}`
	if format := string(sent["output_config"]); !strings.Contains(format, properties) || !strings.Contains(format, `"type":"json_schema"`) {
		t.Errorf("output_config = %s", format)
	}
	delete(sent, "output_config")
	// No tools, no fallback model, nothing else.
	if len(sent) != 0 {
		t.Errorf("also sent %s", sent)
	}
}

func TestCompleteUsesTheConfiguredEndpoint(t *testing.T) {
	a := &api{answers: []answer{recorded(t, "assessed.json")}}
	if _, err := complete(t, a, Config{Endpoint: "https://llm.corp.example/claude"}); err != nil {
		t.Fatal(err)
	}
	if got := a.seen[0].URL.String(); got != "https://llm.corp.example/claude/v1/messages" {
		t.Errorf("sent to %s", got)
	}
}

func TestCompleteUnusableAnswer(t *testing.T) {
	for name, tc := range map[string]struct {
		answer answer
		want   string
	}{
		"cut off":           {recorded(t, "max-tokens.json"), "anthropic: the answer reached the output token cap"},
		"declined":          {recorded(t, "refusal.json"), `anthropic: the model declined the request (category "cyber")`},
		"schema not kept":   {recorded(t, "schema-failed.json"), `anthropic: the answer stopped early ("schema_enforcement_failed")`},
		"no text":           {recorded(t, "no-text.json"), "anthropic: the response has no text"},
		"null":              {answer{status: http.StatusOK, body: "null"}, "anthropic: empty response"},
		"no stop reason":    {answer{status: http.StatusOK, body: "{}"}, `anthropic: the answer stopped early ("")`},
		"injected new line": {answer{status: http.StatusOK, body: `{"stop_reason":"x\n::error::"}`}, `anthropic: the answer stopped early ("x\n::error::")`},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := complete(t, &api{answers: []answer{tc.answer}}, Config{})
			if err == nil || err.Error() != tc.want || got.Output != nil {
				t.Errorf("Complete = %+v, %v, want %q", got, err, tc.want)
			}
		})
	}
}

func TestCompleteRefusedRequest(t *testing.T) {
	body := `{"type":"error","error":{"type":"invalid_request_error","message":"bad\n::error::` + key + `"}}`
	a := &api{answers: []answer{{status: http.StatusBadRequest, body: body}}}
	_, err := complete(t, a, Config{})
	if want := `anthropic: status 400 "invalid_request_error": "bad\n::error::[redacted]"`; err == nil || err.Error() != want {
		t.Errorf("error = %v, want %s", err, want)
	}
	if len(a.seen) != 1 {
		t.Errorf("sent %d requests, want no retry", len(a.seen))
	}
}

func TestCompleteReadsAMessageAtTheTop(t *testing.T) {
	a := &api{answers: []answer{{status: http.StatusForbidden, body: `{"message":"no access"}`}}}
	if _, err := complete(t, a, Config{}); err == nil || err.Error() != `anthropic: status 403 "": "no access"` {
		t.Errorf("error = %v", err)
	}
}

func TestCompleteCutsALongMessage(t *testing.T) {
	body := `{"type":"error","error":{"type":"invalid_request_error","message":"` + strings.Repeat("a", 1000) + `"}}`
	_, err := complete(t, &api{answers: []answer{{status: http.StatusBadRequest, body: body}}}, Config{})
	if err == nil || strings.Count(err.Error(), "a") > maxMessage+20 {
		t.Errorf("error = %v", err)
	}
}

func TestCompleteRetriesATemporaryFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		overloaded := answer{status: 529, body: `{"type":"error","error":{"type":"overloaded_error","message":"busy"}}`}
		a := &api{answers: []answer{overloaded, recorded(t, "assessed.json")}}
		if _, err := complete(t, a, Config{}); err != nil || len(a.seen) != 2 {
			t.Errorf("error = %v after %d requests, want an answer on the second", err, len(a.seen))
		}

		a = &api{answers: []answer{overloaded}}
		if _, err := complete(t, a, Config{}); err == nil || err.Error() != `anthropic: status 529 "overloaded_error": "busy"` {
			t.Errorf("error = %v", err)
		}
	})
}

func TestCompleteConnectionFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cause := errors.New("connection reset")
		_, err := complete(t, &api{answers: []answer{{err: cause}}}, Config{})
		if !errors.Is(err, cause) || !strings.HasPrefix(err.Error(), "anthropic: request failed: ") {
			t.Errorf("error = %v", err)
		}
	})
}

func TestCompleteFollowsNoRedirect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := &api{answers: []answer{{status: http.StatusTemporaryRedirect}}}
		_, err := complete(t, a, Config{})
		if err == nil || !strings.Contains(err.Error(), "answered with a redirect") {
			t.Errorf("error = %v", err)
		}
		for _, r := range a.seen {
			if r.URL.Host != "api.anthropic.com" {
				t.Errorf("sent the request on to %s", r.URL)
			}
		}
	})
}

func TestCompleteBrokenSchema(t *testing.T) {
	a := &api{}
	p, err := New(Config{Model: "m", Getenv: getenv, Transport: a})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Complete(t.Context(), provider.Request{Schema: []byte("[")}); err == nil || len(a.seen) != 0 {
		t.Errorf("error = %v after %d requests", err, len(a.seen))
	}
}

func TestNewRefuses(t *testing.T) {
	const endpoint = "anthropic: endpoint: want https://host without a user name or a query"
	for name, tc := range map[string]struct {
		cfg  Config
		want string
	}{
		"no model":       {Config{Getenv: getenv}, "anthropic: no model configured"},
		"no key":         {Config{Model: "m", Getenv: func(string) string { return " \n" }}, "anthropic: ANTHROPIC_API_KEY is not set"},
		"plain http":     {Config{Model: "m", Getenv: getenv, Endpoint: "http://llm.example"}, endpoint},
		"no host":        {Config{Model: "m", Getenv: getenv, Endpoint: "https://"}, endpoint},
		"password":       {Config{Model: "m", Getenv: getenv, Endpoint: "https://u:secret@llm.example"}, endpoint},
		"not an address": {Config{Model: "m", Getenv: getenv, Endpoint: "https://%zz"}, endpoint},
	} {
		t.Run(name, func(t *testing.T) {
			if p, err := New(tc.cfg); p != nil || err == nil || err.Error() != tc.want {
				t.Errorf("New = %v, %v, want %q", p, err, tc.want)
			}
		})
	}
}
