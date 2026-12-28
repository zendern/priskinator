package broker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const (
	runnerURL   = "https://runner.example/token?api-version=2.0"
	runnerToken = "runner-credential"
	proof       = "oidc-proof"
	minted      = "ghs_minted"
)

// reply is one answer from the runner or the broker.
type reply struct {
	status int
	body   string
	err    error
}

// fake is an Actions runner and a token broker, in memory. Each side answers
// with its replies in turn and repeats the last one.
type fake struct {
	runner, broker []reply
	seen           []*http.Request
}

func newFake() *fake {
	return &fake{
		runner: []reply{{status: http.StatusOK, body: `{"count":1,"value":"` + proof + `"}`}},
		broker: []reply{{status: http.StatusOK, body: `{"token":"` + minted + `","expiry":null}`}},
	}
}

func (f *fake) RoundTrip(r *http.Request) (*http.Response, error) {
	f.seen = append(f.seen, r)
	replies := &f.broker
	if r.URL.Host == "runner.example" {
		replies = &f.runner
	}
	next := (*replies)[0]
	if len(*replies) > 1 {
		*replies = (*replies)[1:]
	}
	if next.err != nil {
		return nil, next.err
	}
	h := http.Header{"Location": {"https://elsewhere.example/"}}
	return &http.Response{
		StatusCode: next.status, Status: fmt.Sprintf("%d %s", next.status, http.StatusText(next.status)),
		Header: h, Body: io.NopCloser(strings.NewReader(next.body)), Request: r,
	}, nil
}

func actions(k string) string {
	return map[string]string{
		"ACTIONS_ID_TOKEN_REQUEST_URL": runnerURL, "ACTIONS_ID_TOKEN_REQUEST_TOKEN": runnerToken,
	}[k]
}

func provider(t *testing.T, cfg Config, f *fake) Provider {
	t.Helper()
	cfg.Transport = f
	if cfg.Getenv == nil {
		cfg.Getenv = actions
	}
	p, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTokenExchange(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg                Config
		audience, exchange string
	}{
		"defaults": {
			Config{}, "octo-sts.dev", "https://octo-sts.dev/sts/exchange?identity=priskinator&scope=o%2Fr",
		},
		"self-hosted": {
			Config{Provider: "octo-sts", URL: "https://sts.example:8443/base/", Identity: "gate.v1"},
			"sts.example", "https://sts.example:8443/base/sts/exchange?identity=gate.v1&scope=o%2Fr",
		},
		"own audience": {
			Config{Audience: "aud"}, "aud", "https://octo-sts.dev/sts/exchange?identity=priskinator&scope=o%2Fr",
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake()
			got, err := provider(t, tc.cfg, f).Token(t.Context(), "o/r")
			if err != nil || got.Reveal() != minted {
				t.Fatalf("Token = %q, %v, want %q", got.Reveal(), err, minted)
			}
			if len(f.seen) != 2 {
				t.Fatalf("%d requests, want 2", len(f.seen))
			}
			if got, want := f.seen[0].URL.String(), "https://runner.example/token?api-version=2.0&audience="+tc.audience; got != want {
				t.Errorf("runner request = %s, want %s", got, want)
			}
			if got := f.seen[1].URL.String(); got != tc.exchange {
				t.Errorf("exchange = %s, want %s", got, tc.exchange)
			}
			for i, want := range []string{"Bearer " + runnerToken, "Bearer " + proof} {
				if got := f.seen[i].Header.Get("Authorization"); got != want {
					t.Errorf("request %d: Authorization = %q, want %q", i, got, want)
				}
			}
		})
	}
}

func TestNewRejectsBadConfig(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg  Config
		want string
	}{
		"provider":        {Config{Provider: "vault"}, `unknown token provider "vault"`},
		"plain http":      {Config{URL: "http://sts.example"}, "want https"},
		"no host":         {Config{URL: "https://"}, "want https"},
		"not a URL":       {Config{URL: "https://a b"}, "want https"},
		"password":        {Config{URL: "https://user:hunter2@sts.example"}, "want https"},
		"query":           {Config{URL: "https://sts.example?x=1"}, "must not have a query"},
		"identity path":   {Config{Identity: "../other"}, "trust policy identity"},
		"identity dots":   {Config{Identity: ".."}, "trust policy identity"},
		"identity suffix": {Config{Identity: "a/b"}, "trust policy identity"},
	} {
		p, err := New(tc.cfg)
		if err == nil || !strings.Contains(err.Error(), tc.want) || p != nil {
			t.Errorf("%s: New = %v, %v, want an error with %q", name, p, err, tc.want)
		}
		if err != nil && strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: the error repeats the password: %v", name, err)
		}
	}
}

func TestTokenNeedsTheActionsEnvironment(t *testing.T) {
	for name, tc := range map[string]struct{ address, credential, want string }{
		"nothing":       {"", "", "id-token: write"},
		"no address":    {"", "x", "id-token: write"},
		"no credential": {runnerURL, "", "id-token: write"},
		"plain http":    {"http://runner.example/token", "x", "ACTIONS_ID_TOKEN_REQUEST_URL: want https"},
	} {
		f := newFake()
		env := map[string]string{"ACTIONS_ID_TOKEN_REQUEST_URL": tc.address, "ACTIONS_ID_TOKEN_REQUEST_TOKEN": tc.credential}
		got, err := provider(t, Config{Getenv: func(k string) string { return env[k] }}, f).Token(t.Context(), "o/r")
		if err == nil || !strings.Contains(err.Error(), tc.want) || got.Reveal() != "" || len(f.seen) != 0 {
			t.Errorf("%s: Token = %v, %v after %d requests, want an error with %q and none", name, got, err, len(f.seen), tc.want)
		}
	}
}

// TestTokenFailsClosed checks each failed exchange: no token, no secret in the
// error, and a refusal is not retried.
func TestTokenFailsClosed(t *testing.T) {
	for name, tc := range map[string]struct {
		reply    reply
		want     string
		requests int
	}{
		"refused":        {reply{status: 403, body: `{"code":7,"message":"token does not match trust policy"}`}, `403 Forbidden: "token does not match trust policy"`, 1},
		"no reason":      {reply{status: 404, body: `<html>`}, "404 Not Found", 1},
		"empty reason":   {reply{status: 400, body: `{}`}, "400 Bad Request", 1},
		"redirect":       {reply{status: 302, body: ``}, "302 Found", 1},
		"not JSON":       {reply{status: 200, body: minted}, "not a JSON object", 1},
		"no token":       {reply{status: 200, body: `{"other":"` + minted + `"}`}, `no "token"`, 1},
		"wrong type":     {reply{status: 200, body: `{"token":["` + minted + `"]}`}, `no "token"`, 1},
		"empty token":    {reply{status: 200, body: `{"token":""}`}, `no "token"`, 1},
		"broker down":    {reply{status: 500, body: `{"message":"oops"}`}, `500 Internal Server Error: "oops"`, 3},
		"too many":       {reply{status: 429}, "429 Too Many Requests", 3},
		"no connection":  {reply{err: errors.New("connection refused")}, "connection refused", 3},
		"echoes a proof": {reply{status: 401, body: `{"message":"bad ` + proof + `\n::set-output"}`}, `bad [redacted]\n::set-output`, 1},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFake()
				f.broker = []reply{tc.reply}
				got, err := provider(t, Config{}, f).Token(t.Context(), "o/r")
				if err == nil || got.Reveal() != "" {
					t.Fatalf("Token = %q, %v, want no token and an error", got.Reveal(), err)
				}
				for _, want := range []string{"exchange at octo-sts.dev for o/r as priskinator", tc.want} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error = %v, want %q", err, want)
					}
				}
				for _, secret := range []string{runnerToken, proof, minted, "\n"} {
					if strings.Contains(err.Error(), secret) {
						t.Errorf("error %q holds %q", err, secret)
					}
				}
				if n := len(f.seen) - 1; n != tc.requests {
					t.Errorf("%d exchange requests, want %d", n, tc.requests)
				}
			})
		})
	}
}

func TestTokenFailsWithoutAProof(t *testing.T) {
	f := newFake()
	f.runner = []reply{{status: 403, body: `{"message":"no"}`}}
	_, err := provider(t, Config{}, f).Token(t.Context(), "o/r")
	if err == nil || !strings.HasPrefix(err.Error(), "GitHub OIDC token: 403") || len(f.seen) != 1 {
		t.Errorf("error = %v after %d requests, want the runner's refusal and no exchange", err, len(f.seen))
	}
}

func TestTokenRetriesTemporaryFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake()
		f.broker = append([]reply{{status: 503}, {err: errors.New("reset")}}, f.broker...)
		start := time.Now()
		got, err := provider(t, Config{}, f).Token(t.Context(), "o/r")
		if err != nil || got.Reveal() != minted {
			t.Errorf("Token = %q, %v, want %q", got.Reveal(), err, minted)
		}
		if waited := time.Since(start); waited != 3*time.Second {
			t.Errorf("waited %s, want 1s then 2s", waited)
		}
	})
}

func TestTokenStopsWhenCancelled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFake()
		f.broker = []reply{{status: 503}}
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()
		if _, err := provider(t, Config{}, f).Token(ctx, "o/r"); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error = %v, want deadline exceeded", err)
		}
	})
}

// brokenBody fails while a response is being read.
type brokenBody struct{}

func (brokenBody) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Request: r, Body: io.NopCloser(io.MultiReader(strings.NewReader("{"), failingReader{}))}, nil
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("cut off") }

func TestTokenReportsACutOffResponse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, err := New(Config{Getenv: actions, Transport: brokenBody{}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Token(t.Context(), "o/r"); err == nil || !strings.Contains(err.Error(), "read response: cut off") {
			t.Errorf("error = %v, want the read failure", err)
		}
	})
}

func TestMessage(t *testing.T) {
	for _, body := range []string{``, `<html>`, `{}`, `{"message":""}`, `{"message":7}`} {
		if got := message([]byte(body), proof); got != "" {
			t.Errorf("message(%s) = %q, want none", body, got)
		}
	}
	got := message([]byte(`{"message":"`+strings.Repeat("x", maxMessage+1)+`"}`), proof)
	if want := `: "` + strings.Repeat("x", maxMessage) + `"`; got != want {
		t.Errorf("message = %s, want %s", got, want)
	}
}

func TestTokenIsNeverPrinted(t *testing.T) {
	tok := Token{value: minted}
	holder := struct{ T Token }{tok}
	var out bytes.Buffer
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		fmt.Fprintf(&out, verb+" "+verb+" "+verb+"\n", tok, &tok, holder)
	}
	if err := json.NewEncoder(&out).Encode(holder); err != nil {
		t.Fatal(err)
	}
	slog.New(slog.NewTextHandler(&out, nil)).Info("token", "t", tok, "holder", holder)
	slog.New(slog.NewJSONHandler(&out, nil)).Info("token", "t", tok, "holder", holder)
	if strings.Contains(out.String(), minted) || strings.Contains(out.String(), fmt.Sprintf("%x", minted)) {
		t.Errorf("output holds the token:\n%s", out.String())
	}
	if n := strings.Count(out.String(), redacted); n != 26 {
		t.Errorf("%d placeholders, want 26:\n%s", n, out.String())
	}
}

func TestIdentityToken(t *testing.T) {
	f := newFake()
	got, err := IdentityToken(t.Context(), actions, f, "sts.amazonaws.com")
	if err != nil || got.Reveal() != proof || len(f.seen) != 1 {
		t.Fatalf("IdentityToken = %q, %v after %d requests, want the proof after 1", got.Reveal(), err, len(f.seen))
	}
	if url := f.seen[0].URL.String(); url != runnerURL+"&audience=sts.amazonaws.com" {
		t.Errorf("asked %s", url)
	}
	_, err = IdentityToken(t.Context(), func(string) string { return "" }, f, "x")
	if err == nil || !strings.Contains(err.Error(), "GitHub OIDC token") {
		t.Errorf("IdentityToken without a job = %v", err)
	}
}
