package github

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-github/v94/github"
)

func TestParseRepo(t *testing.T) {
	for in, want := range map[string]Repo{
		"zendern/priskinator": {Owner: "zendern", Name: "priskinator"},
		"a-b/.github":         {Owner: "a-b", Name: ".github"},
		"corp_x/a_b.c-d":      {Owner: "corp_x", Name: "a_b.c-d"},
	} {
		got, err := ParseRepo(in)
		if err != nil || got != want {
			t.Errorf("ParseRepo(%q) = %v, %v, want %v", in, got, err, want)
		}
		if got.String() != in {
			t.Errorf("String() = %q, want %q", got.String(), in)
		}
	}
	for _, in := range []string{
		"", "zendern", "/x", "x/", "a/b/c", "a/.", "a/..", "../x", "a/b?c", "a/b c", "a/b\n",
		"https://github.com/a/b",
	} {
		if got, err := ParseRepo(in); err == nil {
			t.Errorf("ParseRepo(%q) = %v, want an error", in, got)
		} else if !strings.Contains(err.Error(), "want owner/name") {
			t.Errorf("ParseRepo(%q) error %q does not say what is wanted", in, err)
		}
	}
}

func TestTokenFromEnv(t *testing.T) {
	for _, tc := range []struct{ gh, github, want string }{
		{"", "", ""},
		{"a", "b", "a"},
		{"", "b", "b"},
		{" \n", " b\n", "b"},
		{" a\n", "", "a"},
	} {
		env := map[string]string{"GH_TOKEN": tc.gh, "GITHUB_TOKEN": tc.github}
		if got := TokenFromEnv(func(k string) string { return env[k] }); got != tc.want {
			t.Errorf("GH_TOKEN=%q GITHUB_TOKEN=%q: got %q, want %q", tc.gh, tc.github, got, tc.want)
		}
	}
}

func TestRequestsCarryTheTokenOnlyWhenSet(t *testing.T) {
	for token, want := range map[string]string{"": "", "s3cret": "Bearer s3cret"} {
		var got *http.Request
		c := newClient(t, Options{Token: token}, func(r *http.Request) *http.Response {
			got = r
			return response(http.StatusOK, `[]`)
		})
		if _, err := c.MergedBetween(t.Context(), repo, time.Unix(0, 0), time.Unix(1, 0)); err != nil {
			t.Fatal(err)
		}
		if h := got.Header.Get("Authorization"); h != want {
			t.Errorf("token %q: Authorization = %q, want %q", token, h, want)
		}
		if h := got.Header.Get("User-Agent"); h != "priskinator" {
			t.Errorf("User-Agent = %q", h)
		}
		if got.URL.Scheme != "https" || got.URL.Host != "api.github.com" {
			t.Errorf("request went to %s", got.URL)
		}
	}
}

// limit is one rate limit answer from GitHub. It is data, not a response,
// because the reset time depends on the clock when the request is answered.
type limit struct {
	primary bool
	resetIn time.Duration // primary only
	headers []string      // secondary only
}

// primary is the answer once the hourly limit is used up.
func primary(resetIn time.Duration) limit { return limit{primary: true, resetIn: resetIn} }

// secondary is the answer to too many requests at once.
func secondary(headers ...string) limit { return limit{headers: headers} }

func (l limit) response() *http.Response {
	if l.primary {
		return response(http.StatusForbidden, `{"message":"API rate limit exceeded for user ID 1."}`,
			"X-RateLimit-Limit", "5000", "X-RateLimit-Remaining", "0",
			"X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(l.resetIn).Unix(), 10))
	}
	return response(http.StatusTooManyRequests, `{"message":"You have exceeded a secondary rate limit.",`+
		`"documentation_url":"https://docs.github.com/rest/using-the-rest-api/rate-limits-for-the-rest-api#about-secondary-rate-limits"}`,
		l.headers...)
}

// limited answers with each limit in turn, then with an empty list.
func limited(calls *int, limits ...limit) transport {
	return func(*http.Request) *http.Response {
		*calls++
		if *calls <= len(limits) {
			return limits[*calls-1].response()
		}
		return response(http.StatusOK, `[]`)
	}
}

func TestRateLimits(t *testing.T) {
	for name, tc := range map[string]struct {
		maxWait   time.Duration
		limits    []limit
		wantWait  time.Duration
		wantCalls int
		wantErr   bool
	}{
		"primary waits until the reset":           {time.Hour, []limit{primary(10 * time.Minute)}, 10*time.Minute + time.Second, 2, false},
		"primary wait of exactly the maximum":     {10*time.Minute + time.Second, []limit{primary(10 * time.Minute)}, 10*time.Minute + time.Second, 2, false},
		"primary over the maximum":                {10 * time.Minute, []limit{primary(10 * time.Minute)}, 0, 1, true},
		"primary with a reset now":                {time.Hour, []limit{primary(0)}, time.Minute, 2, false},
		"primary with a reset in the past":        {time.Hour, []limit{primary(-time.Hour)}, time.Minute, 2, false},
		"secondary waits as told":                 {time.Hour, []limit{secondary("Retry-After", "30")}, 31 * time.Second, 2, false},
		"secondary without a time waits a minute": {time.Hour, []limit{secondary()}, time.Minute, 2, false},
		"waits add up to the maximum":             {2 * time.Minute, []limit{secondary(), secondary()}, 2 * time.Minute, 3, false},
		"waits add up to over the maximum":        {2 * time.Minute, []limit{secondary(), secondary(), secondary()}, 2 * time.Minute, 3, true},
		"no waiting by default":                   {0, []limit{secondary()}, 0, 1, true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var calls int
				c := newClient(t, Options{MaxWait: tc.maxWait}, limited(&calls, tc.limits...))
				start := time.Now()
				_, err := c.MergedBetween(t.Context(), repo, time.Unix(0, 0), time.Unix(1, 0))
				if (err != nil) != tc.wantErr {
					t.Errorf("error = %v, want one: %v", err, tc.wantErr)
				}
				if waited := time.Since(start); waited != tc.wantWait {
					t.Errorf("waited %s, want %s", waited, tc.wantWait)
				}
				if calls != tc.wantCalls {
					t.Errorf("%d requests, want %d", calls, tc.wantCalls)
				}
			})
		})
	}
}

func TestRateLimitErrorSurvivesWrapping(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls int
		c := newClient(t, Options{}, limited(&calls, primary(time.Minute)))
		_, err := c.MergedBetween(t.Context(), repo, time.Unix(0, 0), time.Unix(1, 0))
		var rateErr *github.RateLimitError
		if !errors.As(err, &rateErr) {
			t.Fatalf("error %v is not a rate limit error", err)
		}
		if !strings.Contains(err.Error(), "merged pull requests in zendern/priskinator") {
			t.Errorf("error %q does not say what was being read", err)
		}
	})
}

func TestCancelStopsARateLimitWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls int
		c := newClient(t, Options{MaxWait: time.Hour}, limited(&calls, secondary()))
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		start := time.Now()
		_, err := c.MergedBetween(ctx, repo, time.Unix(0, 0), time.Unix(1, 0))
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error = %v, want deadline exceeded", err)
		}
		if waited := time.Since(start); waited != 5*time.Second || calls != 1 {
			t.Errorf("waited %s over %d requests, want 5s and 1", waited, calls)
		}
	})
}

func TestOtherErrorsAreNotRetried(t *testing.T) {
	var calls int
	c := newClient(t, Options{MaxWait: time.Hour}, func(*http.Request) *http.Response {
		calls++
		return response(http.StatusNotFound, `{"message":"Not Found"}`)
	})
	_, err := c.MergedBetween(t.Context(), repo, time.Unix(0, 0), time.Unix(1, 0))
	if err == nil || !strings.Contains(err.Error(), "404") || calls != 1 {
		t.Errorf("error = %v after %d requests, want a 404 after 1", err, calls)
	}
}
