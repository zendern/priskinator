package bedrock

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/zendern/priskinator/internal/ai/provider"
	"github.com/zendern/priskinator/internal/ai/provider/providertest"
)

const endpoint = "https://bedrock-runtime.eu-west-1.amazonaws.com"

// setCredentials gives the AWS default chain a fixed key and no files to read.
func setCredentials(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIATEST")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_SESSION_TOKEN", "")
	t.Setenv("AWS_BEARER_TOKEN_BEDROCK", "")
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_CONFIG_FILE", "/dev/null")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "/dev/null")
}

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
	setCredentials(t)
	// None of these may change where the request goes.
	t.Setenv("AWS_REGION", "us-east-1")
	t.Setenv("ANTHROPIC_BEDROCK_BASE_URL", "https://elsewhere.example")
	t.Setenv("ANTHROPIC_BASE_URL", "https://elsewhere.example")
	c := &capture{}
	p, err := New(t.Context(), Config{Model: "eu.anthropic.claude-haiku-5-5", Endpoint: endpoint, Transport: c})
	if err != nil {
		t.Fatal(err)
	}
	reply, err := p.Complete(t.Context(), provider.Request{System: "s", Input: "i", Schema: []byte("{}"), MaxOutputTokens: 1})
	if err != nil || string(reply.Output) != providertest.Answer {
		t.Fatalf("Complete = %+v, %v", reply, err)
	}
	if got := c.request.URL.String(); got != endpoint+"/model/eu.anthropic.claude-haiku-5-5/invoke" {
		t.Errorf("sent to %s", got)
	}
	if auth := c.request.Header.Get("Authorization"); !strings.Contains(auth, "Credential=AKIATEST/") || !strings.Contains(auth, "/eu-west-1/bedrock/") {
		t.Errorf("Authorization = %s", auth)
	}
}

func TestRuntimeHost(t *testing.T) {
	for host, want := range map[string]string{
		"bedrock-runtime.us-east-1.amazonaws.com":              "us-east-1",
		"bedrock-runtime-fips.us-gov-west-1.amazonaws.com":     "us-gov-west-1",
		"bedrock-runtime.cn-north-1.amazonaws.com.cn":          "cn-north-1",
		"vpce-1.bedrock-runtime.eu-west-1.vpce.amazonaws.com":  "eu-west-1",
		"bedrock.us-east-1.amazonaws.com":                      "",
		"evil-bedrock-runtime.us-east-1.amazonaws.com":         "",
		"bedrock-runtime.us-east-1.amazonaws.com.evil.example": "",
		"bedrock-runtime.us-east-1.amazonaws.evil.example":     "",
	} {
		got := ""
		if m := runtimeHost.FindStringSubmatch(host); m != nil {
			got = m[1]
		}
		if got != want {
			t.Errorf("region of %s = %q, want %q", host, got, want)
		}
	}
}

func TestNewRefuses(t *testing.T) {
	setCredentials(t)
	for name, tc := range map[string]struct {
		cfg  Config
		env  string
		want string
	}{
		"no model":      {Config{Endpoint: endpoint}, "", "bedrock: no model configured"},
		"no endpoint":   {Config{Model: "m"}, "", "bedrock: endpoint: want https://host"},
		"another host":  {Config{Model: "m", Endpoint: "https://llm.example"}, "", "bedrock: endpoint: want a bedrock-runtime address"},
		"broken config": {Config{Model: "m", Endpoint: endpoint}, "missing", "bedrock: AWS configuration: "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("AWS_PROFILE", tc.env)
			if p, err := New(t.Context(), tc.cfg); p != nil || err == nil || !strings.HasPrefix(err.Error(), tc.want) {
				t.Errorf("New = %v, %v, want %q", p, err, tc.want)
			}
		})
	}
}
