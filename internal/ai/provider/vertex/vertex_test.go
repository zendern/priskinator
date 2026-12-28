package vertex

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/zendern/priskinator/internal/ai/provider"
	"github.com/zendern/priskinator/internal/ai/provider/providertest"
)

const endpoint = "https://aiplatform.googleapis.com/v1/projects/my-project/locations/global"

var credentials = &google.Credentials{TokenSource: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "test-token"})}

// capture answers every request with a finished answer and keeps the last one.
type capture struct{ request *http.Request }

func (c *capture) RoundTrip(r *http.Request) (*http.Response, error) {
	c.request = r
	return &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(strings.NewReader(responses.Finished)), Request: r,
	}, nil
}

func TestCompleteGoesOnlyToTheEndpoint(t *testing.T) {
	// None of these may change where the request goes.
	t.Setenv("ANTHROPIC_VERTEX_BASE_URL", "https://elsewhere.example")
	t.Setenv("ANTHROPIC_BASE_URL", "https://elsewhere.example")
	t.Setenv("CLOUD_ML_REGION", "us-east5")
	t.Setenv("GOOGLE_CLOUD_PROJECT", "other")
	for address, want := range map[string]string{
		endpoint: endpoint,
		"https://aiplatform.eu.rep.googleapis.com/v1/projects/p/locations/eu/":        "https://aiplatform.eu.rep.googleapis.com/v1/projects/p/locations/eu",
		"https://us-east5-aiplatform.googleapis.com/v1/projects/p/locations/us-east5": "https://us-east5-aiplatform.googleapis.com/v1/projects/p/locations/us-east5",
	} {
		c := &capture{}
		p, err := New(t.Context(), Config{Model: "claude-haiku-5-5", Endpoint: address, Credentials: credentials, Transport: c})
		if err != nil {
			t.Fatal(err)
		}
		reply, err := p.Complete(t.Context(), provider.Request{System: "s", Input: "i", Schema: []byte("{}"), MaxOutputTokens: 1})
		if err != nil || string(reply.Output) != providertest.Answer {
			t.Fatalf("Complete = %+v, %v", reply, err)
		}
		if got := c.request.URL.String(); got != want+"/publishers/anthropic/models/claude-haiku-5-5:rawPredict" {
			t.Errorf("sent to %s", got)
		}
		if auth := c.request.Header.Get("Authorization"); auth != "Bearer test-token" {
			t.Errorf("Authorization = %s", auth)
		}
	}
}

func TestNewRefuses(t *testing.T) {
	const wrongPlace = "vertex: endpoint: want https://<host>.googleapis.com/v1/projects/"
	for name, tc := range map[string]struct{ model, endpoint, want string }{
		"no model":       {"", endpoint, "vertex: no model configured"},
		"no endpoint":    {"m", "", "vertex: endpoint: want https://host"},
		"no location":    {"m", "https://aiplatform.googleapis.com", wrongPlace},
		"longer path":    {"m", endpoint + "/publishers/x", wrongPlace},
		"another host":   {"m", strings.Replace(endpoint, "googleapis.com", "evil.example", 1), wrongPlace},
		"host as prefix": {"m", strings.Replace(endpoint, "googleapis.com", "googleapis.com.evil.example", 1), wrongPlace},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := New(t.Context(), Config{Model: tc.model, Endpoint: tc.endpoint, Credentials: credentials})
			if p != nil || err == nil || !strings.HasPrefix(err.Error(), tc.want) {
				t.Errorf("New = %v, %v, want %q", p, err, tc.want)
			}
		})
	}
}

func TestNewWithoutCredentials(t *testing.T) {
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", t.TempDir()+"/missing.json")
	if p, err := New(t.Context(), Config{Model: "m", Endpoint: endpoint}); p != nil || err == nil || !strings.HasPrefix(err.Error(), "vertex: ") {
		t.Errorf("New = %v, %v, want an error", p, err)
	}
}
