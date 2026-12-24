package github

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// repo is the repository the recorded responses in testdata came from.
var repo = Repo{Owner: "zendern", Name: "priskinator"}

// transport answers requests in memory, so tests need no network and can run
// inside a synctest bubble, where waits take no real time.
type transport func(*http.Request) *http.Response

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) {
	resp := f(r)
	resp.Request = r
	return resp, nil
}

// maxRequests is far more than any test needs. Going over it stops a client
// that would otherwise retry or read pages forever.
const maxRequests = 20

func newClient(t *testing.T, opts Options, f transport) *Client {
	t.Helper()
	requests := 0
	opts.Transport = transport(func(r *http.Request) *http.Response {
		requests++
		if requests > maxRequests {
			t.Fatalf("more than %d requests, the last to %s", maxRequests, r.URL)
		}
		return f(r)
	})
	c, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// response builds a JSON response from header name and value pairs.
func response(status int, body string, headers ...string) *http.Response {
	h := http.Header{"Content-Type": {"application/json"}}
	for i := 0; i < len(headers); i += 2 {
		h.Set(headers[i], headers[i+1])
	}
	return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(bytes.NewBufferString(body))}
}

// replay serves the recorded pages of one list. Each file is a page, linked to
// the next as GitHub does. It records the requests it answered.
type replay struct {
	t     *testing.T
	path  string
	pages []string
	seen  []*http.Request
}

func (p *replay) serve(r *http.Request) *http.Response {
	p.t.Helper()
	p.seen = append(p.seen, r)
	if r.Method != http.MethodGet || r.URL.Path != p.path {
		p.t.Errorf("request %s %s, want GET %s", r.Method, r.URL.Path, p.path)
	}
	page := 1
	if s := r.URL.Query().Get("page"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			p.t.Fatalf("page %q: %v", s, err)
		}
		page = n
	}
	if page < 1 || page > len(p.pages) {
		p.t.Fatalf("request for page %d of %d", page, len(p.pages))
	}
	data, err := os.ReadFile(filepath.Join("testdata", p.pages[page-1]))
	if err != nil {
		p.t.Fatal(err)
	}
	if page == len(p.pages) {
		return response(http.StatusOK, string(data))
	}
	next := *r.URL
	q := next.Query()
	q.Set("page", strconv.Itoa(page+1))
	next.RawQuery = q.Encode()
	return response(http.StatusOK, string(data), "Link", fmt.Sprintf(`<%s>; rel="next"`, next.String()))
}
