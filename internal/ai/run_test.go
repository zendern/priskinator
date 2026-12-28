package ai

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zendern/priskinator/internal/ai/provider"
)

// model answers after a delay, or when the context ends.
type model struct {
	reply provider.Reply
	err   error
	delay time.Duration
	seen  provider.Request
}

func (m *model) Complete(ctx context.Context, req provider.Request) (provider.Reply, error) {
	m.seen = req
	select {
	case <-ctx.Done():
		return provider.Reply{}, ctx.Err()
	case <-time.After(m.delay):
		return m.reply, m.err
	}
}

func request() Request {
	return Request{Prompt: Prompt{system: "instructions", input: "diff"}, MaxOutputTokens: 1, Timeout: time.Minute}
}

func TestRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &model{reply: provider.Reply{Output: []byte(valid), Model: "m"}, delay: 3 * time.Second}
		got, err := Run(t.Context(), m, request())
		if err != nil {
			t.Fatal(err)
		}
		if got.Assessment.Risk != "high" || got.Reply.Model != "m" || got.Latency != 3*time.Second {
			t.Errorf("result = %+v", got)
		}
		if m.seen.System != "instructions" || m.seen.Input != "diff" || m.seen.MaxOutputTokens != 1 || !bytes.Equal(m.seen.Schema, assessmentSchema) {
			t.Errorf("request = %+v", m.seen)
		}
	})
}

func TestRunKeepsAnInvalidReply(t *testing.T) {
	got, err := Run(t.Context(), &model{reply: provider.Reply{Output: []byte(`{"risk":"low"}`)}}, request())
	if err == nil || err.Error() != "AI assessment: invalid output: / fails required" {
		t.Fatalf("error = %v", err)
	}
	if string(got.Reply.Output) != `{"risk":"low"}` || got.Assessment.Risk != "" {
		t.Errorf("result = %+v, want the reply and no assessment", got)
	}
}

func TestRunProviderError(t *testing.T) {
	cause := errors.New("overloaded")
	if _, err := Run(t.Context(), &model{err: cause}, request()); !errors.Is(err, cause) || err.Error() != "AI assessment: overloaded" {
		t.Errorf("error = %v", err)
	}
}

func TestRunTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		got, err := Run(t.Context(), &model{delay: time.Hour}, request())
		if !errors.Is(err, context.DeadlineExceeded) || err.Error() != "AI assessment: no answer within 1m0s: context deadline exceeded" {
			t.Errorf("error = %v", err)
		}
		if got.Latency != time.Minute {
			t.Errorf("latency = %s", got.Latency)
		}
	})
}

func TestRunCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Run(ctx, &model{delay: time.Hour}, request()); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v", err)
	}
}

func TestRunRefusesAnUnlimitedRequest(t *testing.T) {
	for name, change := range map[string]func(*Request){
		"no instructions": func(r *Request) { r.Prompt.system = "" },
		"no input":        func(r *Request) { r.Prompt.input = "" },
		"no token cap":    func(r *Request) { r.MaxOutputTokens = 0 },
		"no timeout":      func(r *Request) { r.Timeout = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			req := request()
			change(&req)
			m := &model{reply: provider.Reply{Output: []byte(valid)}}
			if _, err := Run(t.Context(), m, req); err == nil || m.seen.System+m.seen.Input != "" {
				t.Errorf("error = %v, sent %+v; want an error and nothing sent", err, m.seen)
			}
		})
	}
}
