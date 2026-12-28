package provider

import (
	"errors"
	"net/http"
	"net/url"
)

// Endpoint parses a provider's address, which must be https. The error doesn't
// repeat the address, which may hold a password.
func Endpoint(address string) (*url.URL, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" {
		return nil, errors.New("endpoint: want https://host without a user name or a query")
	}
	return u, nil
}

// HTTPClient returns a client that follows no redirect, which would send the
// source code somewhere the policy doesn't name. A nil transport means
// http.DefaultTransport.
func HTTPClient(transport http.RoundTripper) *http.Client {
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("the endpoint answered with a redirect")
		},
	}
}
