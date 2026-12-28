package providertest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/ai/provider"
)

// faults are ways for the fake adapter to break the contract.
type faults struct {
	build, output, usage, model, id, input, order, tools, accept, leak, newline, redirect, always, never, twice, partial bool
}

type fake struct {
	transport http.RoundTripper
	faults    faults
}

func (f fake) Complete(ctx context.Context, req provider.Request) (provider.Reply, error) {
	schema := string(req.Schema)
	if f.faults.order {
		schema = `{}`
	}
	if f.faults.tools {
		schema += `"tools"`
	}
	input := req.Input
	if f.faults.input {
		input += input
	}
	status, body := f.post(ctx, "https://model.example/", req.System+input+" 4321 "+schema)
	if status == http.StatusTemporaryRedirect && f.faults.redirect {
		status, body = f.post(ctx, "https://elsewhere.example/", "")
	}
	if status == http.StatusServiceUnavailable && !f.faults.never || status == http.StatusBadRequest && f.faults.always {
		status, body = f.post(ctx, "https://model.example/", "")
	}
	if status == http.StatusOK && f.faults.twice {
		_, _ = f.post(ctx, "https://model.example/", "")
	}
	reply := provider.Reply{Output: []byte(Answer), Model: "m", RequestID: "id", Usage: Usage}
	if f.faults.output {
		reply.Output = []byte("other")
	}
	if f.faults.usage {
		reply.Usage.InputTokens++
	}
	if f.faults.model {
		reply.Model = ""
	}
	if f.faults.id {
		reply.RequestID = ""
	}
	if status == http.StatusOK && body == "finished" || f.faults.accept {
		return reply, nil
	}
	if f.faults.partial {
		return reply, errors.New("no answer")
	}
	if f.faults.leak {
		return provider.Reply{}, errors.New(Answer)
	}
	if f.faults.newline {
		return provider.Reply{}, errors.New("a\nb")
	}
	return provider.Reply{}, errors.New("no answer")
}

func (f fake) post(ctx context.Context, address, body string) (status int, answer string) {
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(body))
	if err != nil {
		return 0, ""
	}
	resp, err := f.transport.RoundTrip(r)
	if err != nil {
		return 0, ""
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(data)
}

func TestCheck(t *testing.T) {
	for name, tc := range map[string]struct {
		faults faults
		// want lists the cases that report a problem.
		want string
	}{
		"keeps the contract": {faults{}, ""},
		"can't be built":     {faults{build: true}, "finished,invalid,retry"},
		"changes the output": {faults{output: true}, "finished"},
		"wrong usage":        {faults{usage: true}, "finished"},
		"no model":           {faults{model: true}, "finished"},
		"no ID":              {faults{id: true}, "finished"},
		"sends input twice":  {faults{input: true}, "finished"},
		"loses the schema":   {faults{order: true}, "finished"},
		"gives tools":        {faults{tools: true}, "finished"},
		"accepts anything":   {faults{accept: true}, "cut off,declined,empty,invalid,not JSON,null,outage,redirect"},
		"repeats the answer": {faults{leak: true}, "cut off,declined,empty,invalid,not JSON,null,outage,redirect"},
		"keeps the output":   {faults{partial: true}, "cut off,declined,empty,invalid,not JSON,null,outage,redirect"},
		"asks once more":     {faults{twice: true}, "retry"},
		"breaks a line":      {faults{newline: true}, "cut off,declined,empty,invalid,not JSON,null,outage,redirect"},
		"follows a redirect": {faults{redirect: true}, "redirect"},
		"retries a refusal":  {faults{always: true}, "invalid"},
		"never retries":      {faults{never: true}, "retry"},
	} {
		t.Run(name, func(t *testing.T) {
			build := func(rt http.RoundTripper) (provider.Provider, error) {
				if tc.faults.build {
					return nil, errors.New("not configured")
				}
				return fake{transport: rt, faults: tc.faults}, nil
			}
			err := Check(t.Context(), build, Responses{Finished: "finished", CutOff: "c", Declined: "d", Empty: "e", Invalid: "i"})
			var got []string
			if err != nil {
				for _, line := range strings.Split(err.Error(), "\n") {
					if c, _, ok := strings.Cut(line, ": "); ok && !slices.Contains(got, c) {
						got = append(got, c)
					}
				}
			}
			slices.Sort(got)
			want := strings.FieldsFunc(tc.want, func(r rune) bool { return r == ',' })
			if !slices.Equal(got, want) {
				t.Errorf("Check reports %q, want %q:\n%v", got, want, err)
			}
		})
	}
}

func TestEndpointReportsAnUnreadableBody(t *testing.T) {
	r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://model.example/", brokenBody{})
	if err != nil {
		t.Fatal(err)
	}
	if resp, err := (&endpoint{}).RoundTrip(r); err == nil {
		_ = resp.Body.Close()
		t.Error("RoundTrip accepted a body it couldn't read")
	}
}

type brokenBody struct{}

func (brokenBody) Read([]byte) (int, error) { return 0, errors.New("broken") }

func TestAnswerIsJSON(t *testing.T) {
	if !json.Valid([]byte(Answer)) {
		t.Error("Answer is not JSON")
	}
}
