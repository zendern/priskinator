// Package providertest checks that a provider adapter keeps the contract of
// provider.Provider. Every adapter's tests run Check, so all of them behave the
// same (ADR 0046). Import it only from _test.go files.
package providertest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/zendern/priskinator/internal/ai/provider"
)

// Answer is the model's text in Responses.Finished and Responses.CutOff.
const Answer = `{"risk":"low"}`

// Usage is what Responses.Finished reports.
var Usage = provider.Usage{InputTokens: 1200, OutputTokens: 250}

// Responses are an endpoint's response bodies, in its own format.
type Responses struct {
	// Finished is a complete answer: Answer, with Usage.
	Finished string
	// CutOff is Answer stopped at the output token cap.
	CutOff string
	// Declined is a refusal.
	Declined string
	// Empty is a finished answer with no text.
	Empty string
	// Invalid is the body of a 400, with a line break in its message.
	Invalid string
}

// response is one HTTP response.
type response struct {
	status int
	body   string
}

// endpoint answers with its responses in turn and repeats the last one.
type endpoint struct {
	responses []response
	hosts     []string
	bodies    []string
}

func (e *endpoint) RoundTrip(r *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	next := e.responses[min(len(e.hosts), len(e.responses)-1)]
	e.hosts, e.bodies = append(e.hosts, r.URL.Host), append(e.bodies, string(body))
	return &http.Response{
		StatusCode: next.status,
		Header:     http.Header{"Content-Type": {"application/json"}, "Location": {"https://elsewhere.example/"}},
		Body:       io.NopCloser(strings.NewReader(next.body)),
		Request:    r,
	}, nil
}

// Check runs the contract against the adapter that build returns and joins
// what it breaks. Run it in a synctest bubble: adapters wait before they retry.
func Check(ctx context.Context, build func(http.RoundTripper) (provider.Provider, error), r Responses) error {
	var broken []error
	fail := func(name, format string, args ...any) {
		broken = append(broken, fmt.Errorf(name+": "+format, args...))
	}
	ask := func(responses ...response) (provider.Reply, *endpoint, error) {
		e := &endpoint{responses: responses}
		p, err := build(e)
		if err != nil {
			return provider.Reply{}, e, err
		}
		reply, err := p.Complete(ctx, provider.Request{
			System: "the instructions", Input: "the diff", MaxOutputTokens: 4321,
			Schema: []byte(`{"type":"object","properties":{"risk":{"type":"string"},"escalate":{"type":"boolean"}}}`),
		})
		return reply, e, err
	}

	reply, e, err := ask(response{http.StatusOK, r.Finished})
	if err != nil || string(reply.Output) != Answer || reply.Usage != Usage || reply.Model == "" || reply.RequestID == "" {
		fail("finished", "reply %+v, error %v", reply, err)
	}
	sent := strings.Join(e.bodies, "\n")
	for _, want := range []string{"the instructions", "the diff", "4321", `"properties":{"risk":{"type":"string"},"escalate":{"type":"boolean"}}`} {
		if strings.Count(sent, want) != 1 {
			fail("finished", "sent %s, want %s once", sent, want)
		}
	}
	if strings.Contains(sent, `"tools"`) {
		fail("finished", "gave the model tools")
	}

	for name, resp := range map[string]response{
		"cut off":  {http.StatusOK, r.CutOff},
		"declined": {http.StatusOK, r.Declined},
		"empty":    {http.StatusOK, r.Empty},
		"null":     {http.StatusOK, "null"},
		"not JSON": {http.StatusOK, "<html>"},
		"invalid":  {http.StatusBadRequest, r.Invalid},
		"redirect": {http.StatusTemporaryRedirect, ""},
		"outage":   {http.StatusServiceUnavailable, "{}"},
	} {
		reply, e, err := ask(resp)
		if err == nil || reply.Output != nil {
			fail(name, "reply %+v, want an error and no output", reply)
			continue
		}
		if strings.Contains(err.Error(), "\n") || strings.Contains(err.Error(), "risk") {
			fail(name, "error %q repeats untrusted text", err)
		}
		if slices.Contains(e.hosts, "elsewhere.example") {
			fail(name, "followed a redirect")
		}
		if name == "invalid" && len(e.hosts) != 1 {
			fail(name, "sent %d times, want once", len(e.hosts))
		}
	}

	if _, e, err := ask(response{http.StatusServiceUnavailable, "{}"}, response{http.StatusOK, r.Finished}); err != nil || len(e.hosts) != 2 {
		fail("retry", "error %v after %d requests, want an answer on the second", err, len(e.hosts))
	}
	return errors.Join(broken...)
}
