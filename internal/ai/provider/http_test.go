package provider

import (
	"net/http"
	"testing"
)

func TestEndpoint(t *testing.T) {
	u, err := Endpoint("https://llm.example:8443/v1")
	if err != nil || u.Host != "llm.example:8443" || u.Path != "/v1" {
		t.Errorf("Endpoint = %v, %v", u, err)
	}
	for _, address := range []string{
		"", "http://llm.example", "llm.example", "https://", "https://:443", "https://u:secret@llm.example", "https://llm.example?key=secret", "https://%zz",
	} {
		const want = "endpoint: want https://host without a user name or a query"
		if u, err := Endpoint(address); u != nil || err == nil || err.Error() != want {
			t.Errorf("Endpoint(%q) = %v, %v", address, u, err)
		}
	}
}

func TestHTTPClientRefusesRedirects(t *testing.T) {
	c := HTTPClient(http.DefaultTransport)
	if c.Transport != http.DefaultTransport {
		t.Error("the transport is not used")
	}
	if err := c.CheckRedirect(nil, nil); err == nil {
		t.Error("a redirect is allowed")
	}
}
