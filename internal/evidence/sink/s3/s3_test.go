package s3

import (
	"cmp"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/zendern/priskinator/internal/evidence"
	"github.com/zendern/priskinator/internal/evidence/sink"
	"github.com/zendern/priskinator/internal/policy"
	"github.com/zendern/priskinator/internal/verdict"
)

const region = "us-east-1"

// owner has every permission in the test stores.
var owner = aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
	return aws.Credentials{AccessKeyID: "test", SecretAccessKey: "test-secret"}, nil
})

func jobToken(context.Context) (string, error) { return "job-token", nil }

func evaluation(t *testing.T, platform string) evidence.Record {
	t.Helper()
	r, err := evidence.NewEvaluation(evidence.Evaluation{
		Host: "github.com", Repo: "acme/app", ChangeID: "7",
		At:      time.Date(2026, 12, 28, 1, 2, 3, 0, time.UTC),
		Run:     evidence.Run{Platform: platform},
		Verdict: verdict.Verdict{Risk: policy.RiskLow, HumanReview: verdict.HumanReviewRequired, Evaluation: verdict.EvaluationOK},
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// server is a real S3-compatible store, versitygw from mise.toml, on this
// machine.
type server struct {
	endpoint string
	admin    *awss3.Client
}

// startServer starts the store, with options that go before its backend's.
func startServer(t *testing.T, options ...string) server {
	t.Helper()
	dir := t.TempDir()
	for _, d := range []string{"objects", "versions", "metadata"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s := server{endpoint: startVersitygw(t, options, "posix", "--versioning-dir", filepath.Join(dir, "versions"),
		"--sidecar", filepath.Join(dir, "metadata"), filepath.Join(dir, "objects"))}
	s.admin = awss3.New(awss3.Options{Region: region, Credentials: owner, BaseEndpoint: &s.endpoint, UsePathStyle: true})
	return s
}

// startVersitygw starts one versitygw process and returns its address.
func startVersitygw(t *testing.T, options []string, command ...string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	args := append([]string{"--port", address, "--region", region, "--health", "/health", "--quiet"}, options...)
	log := &strings.Builder{}
	cmd := exec.Command("versitygw", append(args, command...)...)
	cmd.Env = []string{"ROOT_ACCESS_KEY=test", "ROOT_SECRET_KEY=test-secret"}
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatalf("start versitygw (mise install puts it on PATH): %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if t.Failed() {
			t.Log(log)
		}
	})
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		resp, err := http.Get("http://" + address + "/health")
		if err == nil {
			_ = resp.Body.Close()
			return "http://" + address
		}
		if time.Now().After(deadline) {
			t.Fatalf("versitygw did not start: %v", err)
		}
	}
}

func (s server) bucket(t *testing.T, name string, lock bool) {
	t.Helper()
	if _, err := s.admin.CreateBucket(t.Context(), &awss3.CreateBucketInput{Bucket: &name, ObjectLockEnabledForBucket: &lock}); err != nil {
		t.Fatal(err)
	}
}

// store writes as the bucket's owner. role_test.go covers the gate's role.
func (s server) store(t *testing.T, bucket string, days int) sink.Sink {
	t.Helper()
	st, err := New(Config{
		Bucket: bucket, Region: region, Endpoint: s.endpoint, RetentionDays: days, Role: roleARN, IdentityToken: jobToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	st.client = s.admin
	return st
}

// TestPutLocksRecords checks against a real store that a record is stored once
// and that not even the bucket's owner can delete it or shorten its lock.
func TestPutLocksRecords(t *testing.T) {
	s := startServer(t)
	s.bucket(t, "evidence", true)
	ctx := t.Context()
	r := evaluation(t, "github-actions")

	// The second Put is a retry of a record that was already stored.
	for range 2 {
		if err := s.store(t, "evidence", 0).Put(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	versions, err := s.admin.ListObjectVersions(ctx, &awss3.ListObjectVersionsInput{Bucket: aws.String("evidence")})
	if err != nil || len(versions.Versions) != 1 {
		t.Fatalf("%d versions stored, %v; want 1", len(versions.Versions), err)
	}
	object := &awss3.GetObjectInput{Bucket: aws.String("evidence"), Key: &r.Key, VersionId: versions.Versions[0].VersionId}
	got, err := s.admin.GetObject(ctx, object)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(got.Body)
	if err != nil || string(data) != string(r.Data) {
		t.Errorf("stored %q, %v; want the record", data, err)
	}
	if aws.ToString(got.ContentType) != "application/json" || got.ObjectLockMode != types.ObjectLockModeCompliance {
		t.Errorf("content type %q, lock mode %q", aws.ToString(got.ContentType), got.ObjectLockMode)
	}
	wantUntil(t, aws.ToTime(got.ObjectLockRetainUntilDate), DefaultRetentionDays)

	if _, err := s.admin.DeleteObject(ctx, &awss3.DeleteObjectInput{
		Bucket: object.Bucket, Key: object.Key, VersionId: object.VersionId, BypassGovernanceRetention: aws.Bool(true),
	}); err == nil {
		t.Error("the owner deleted a locked record")
	}
	if _, err := s.admin.PutObjectRetention(ctx, &awss3.PutObjectRetentionInput{
		Bucket: object.Bucket, Key: object.Key, VersionId: object.VersionId, BypassGovernanceRetention: aws.Bool(true),
		Retention: &types.ObjectLockRetention{Mode: types.ObjectLockRetentionModeCompliance, RetainUntilDate: aws.Time(time.Now().Add(time.Hour))},
	}); err == nil {
		t.Error("the owner shortened the lock")
	}
}

func wantUntil(t *testing.T, got time.Time, days int) {
	t.Helper()
	if off := time.Until(got) - time.Duration(days)*24*time.Hour; off.Abs() > 2*time.Hour {
		t.Errorf("locked until %s, want %d days from now", got, days)
	}
}

func TestPutNeedsObjectLock(t *testing.T) {
	s := startServer(t)
	s.bucket(t, "unlocked", false)
	r := evaluation(t, "github-actions")
	for _, bucket := range []string{"unlocked", "missing"} {
		if err := s.store(t, bucket, 1).Put(t.Context(), r); err == nil || !strings.Contains(err.Error(), r.Key) {
			t.Errorf("%s: Put = %v, want an error naming the record", bucket, err)
		}
	}
}

// fake answers every request to the store the same way and keeps them.
type fake struct {
	status int
	header http.Header
	body   string
	err    error
	// failures is how many requests fail with err; 0 means all of them.
	failures int
	seen     []*http.Request
	// session is what the token exchange answers; empty means a session. The
	// address and forms it was asked with are kept.
	session   string
	exchange  string
	exchanges []string
}

const session1 = `<AssumeRoleWithWebIdentityResponse><AssumeRoleWithWebIdentityResult><Credentials>
<AccessKeyId>AKIA1</AccessKeyId><SecretAccessKey>secret</SecretAccessKey><SessionToken>session-token</SessionToken>
<Expiration>2099-01-01T00:00:00Z</Expiration></Credentials></AssumeRoleWithWebIdentityResult></AssumeRoleWithWebIdentityResponse>`

func (f *fake) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodPost {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		f.exchange, f.exchanges = r.URL.String(), append(f.exchanges, string(body))
		answer := cmp.Or(f.session, session1)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(answer)), Request: r}, nil
	}
	f.seen = append(f.seen, r)
	if f.err != nil && (f.failures == 0 || len(f.seen) <= f.failures) {
		return nil, f.err
	}
	return &http.Response{StatusCode: f.status, Header: f.header, Body: io.NopCloser(strings.NewReader(f.body)), Request: r}, nil
}

func fakeStore(t *testing.T, f *fake, cfg Config) *Store {
	t.Helper()
	cfg.Bucket, cfg.Region, cfg.Role, cfg.Transport = "evidence", region, roleARN, f
	if cfg.IdentityToken == nil {
		cfg.IdentityToken = jobToken
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPutRequest(t *testing.T) {
	r := evaluation(t, "github-actions")
	for name, tt := range map[string]struct {
		cfg      Config
		url      string
		wantDays int
	}{
		"aws":        {Config{}, "https://evidence.s3.us-east-1.amazonaws.com/", 397},
		"compatible": {Config{Endpoint: "https://store.example:9000", RetentionDays: 1}, "https://store.example:9000/evidence/", 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fake{status: http.StatusOK, header: http.Header{"X-Amz-Version-Id": {"1"}}}
			if err := fakeStore(t, f, tt.cfg).Put(t.Context(), r); err != nil {
				t.Fatal(err)
			}
			got := f.seen[0]
			if url, _, _ := strings.Cut(got.URL.String(), "?"); url != tt.url+r.Key || got.Method != http.MethodPut {
				t.Errorf("%s %s, want PUT %s", got.Method, url, tt.url+r.Key)
			}
			if got.Header.Get("If-None-Match") != "*" || got.Header.Get("X-Amz-Object-Lock-Mode") != "COMPLIANCE" {
				t.Errorf("headers = %v", got.Header)
			}
			until, err := time.Parse(time.RFC3339, got.Header.Get("X-Amz-Object-Lock-Retain-Until-Date"))
			if err != nil {
				t.Fatal(err)
			}
			wantUntil(t, until, tt.wantDays)
		})
	}
}

func TestPutAnswers(t *testing.T) {
	version := http.Header{"X-Amz-Version-Id": {"1"}}
	xml := func(code string) string { return "<Error><Code>" + code + "</Code><Message>no</Message></Error>" }
	for name, tt := range map[string]struct {
		fake fake
		want string
	}{
		"already stored": {fake{status: 412, body: xml("PreconditionFailed")}, ""},
		"denied":         {fake{status: 403, body: xml("AccessDenied")}, "AccessDenied"},
		"no lock":        {fake{status: 400, body: xml("InvalidRequest")}, "InvalidRequest"},
		"no version":     {fake{status: 200}, "isn't locked"},
		"redirect":       {fake{status: 307, header: http.Header{"Location": {"https://elsewhere.example/"}, "X-Amz-Version-Id": version["X-Amz-Version-Id"]}, body: xml("TemporaryRedirect")}, "TemporaryRedirect"},
	} {
		t.Run(name, func(t *testing.T) {
			err := fakeStore(t, &tt.fake, Config{}).Put(t.Context(), evaluation(t, "github-actions"))
			if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("Put = %v, want %q", err, tt.want)
			}
			if len(tt.fake.seen) != 1 {
				t.Errorf("%d requests, want 1", len(tt.fake.seen))
			}
		})
	}
}

// TestPutRefusesWhatIsNotEvidence checks that nothing is sent for a run
// outside a supported CI platform: a locked record can't be taken back.
func TestPutRefusesWhatIsNotEvidence(t *testing.T) {
	for _, platform := range []string{"local", "unknown"} {
		f := &fake{status: http.StatusOK, header: http.Header{"X-Amz-Version-Id": {"1"}}}
		r := evaluation(t, platform)
		err := fakeStore(t, f, Config{}).Put(t.Context(), r)
		if err == nil || !strings.Contains(err.Error(), platform) || !strings.Contains(err.Error(), r.Key) || len(f.seen) != 0 {
			t.Errorf("%s: Put = %v after %d requests, want a refusal and none", platform, err, len(f.seen))
		}
	}
}

// TestPutRetries checks the case the first request was stored but its answer
// was lost: the retry finds the record there, which is a success.
func TestPutRetries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gone := errors.New("connection reset")
		f := &fake{err: gone}
		s := fakeStore(t, f, Config{})
		if err := s.Put(t.Context(), evaluation(t, "github-actions")); !errors.Is(err, gone) {
			t.Errorf("Put = %v, want %v", err, gone)
		}
		if len(f.seen) != 3 {
			t.Errorf("%d requests, want 3", len(f.seen))
		}
		f.seen, f.status, f.body, f.failures = nil, http.StatusPreconditionFailed, "<Error><Code>PreconditionFailed</Code></Error>", 1
		if err := s.Put(t.Context(), evaluation(t, "github-actions")); err != nil || len(f.seen) != 2 {
			t.Errorf("Put = %v after %d requests, want success after 2", err, len(f.seen))
		}
	})
}

func TestNewRejectsBadConfig(t *testing.T) {
	good := Config{Bucket: "b", Region: "r", Role: roleARN, IdentityToken: jobToken}
	for name, tt := range map[string]struct {
		change func(*Config)
		want   string
	}{
		"no bucket":          {func(c *Config) { c.Bucket = "" }, "want a bucket and a region"},
		"no region":          {func(c *Config) { c.Region = "" }, "want a bucket and a region"},
		"no role":            {func(c *Config) { c.Role = "" }, "want a role"},
		"no identity token":  {func(c *Config) { c.IdentityToken = nil }, "want a role"},
		"plain http for STS": {func(c *Config) { c.STSEndpoint = "http://sts.example" }, "token exchange: endpoint: want https"},
		"store behind STS":   {func(c *Config) { c.Endpoint, c.STSEndpoint = "http://store.example", "https://sts.example" }, "store: endpoint: want https"},
		"negative retention": {func(c *Config) { c.RetentionDays = -1 }, "retention of -1 days"},
		"plain http":         {func(c *Config) { c.Endpoint = "http://store.example" }, "want https"},
		"plain http by IP":   {func(c *Config) { c.Endpoint = "http://10.0.0.1" }, "want https"},
		"other scheme":       {func(c *Config) { c.Endpoint = "ftp://127.0.0.1" }, "want https"},
		"no host":            {func(c *Config) { c.Endpoint = "https://" }, "want https"},
		"not a URL":          {func(c *Config) { c.Endpoint = "https://a b" }, "want https"},
		"password":           {func(c *Config) { c.Endpoint = "https://u:hunter2@store.example" }, "want https"},
		"query":              {func(c *Config) { c.Endpoint = "https://store.example?x=1" }, "want https"},
	} {
		cfg := good
		tt.change(&cfg)
		s, err := New(cfg)
		if err == nil || !strings.Contains(err.Error(), tt.want) || s != nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: New = %v, %v, want an error with %q", name, s, err, tt.want)
		}
	}
}

func TestSession(t *testing.T) {
	for name, tt := range map[string]struct {
		cfg           Config
		address, name string
	}{
		"aws":          {Config{}, "https://sts.us-east-1.amazonaws.com/", "priskinator"},
		"compatible":   {Config{Endpoint: "https://store.example"}, "https://store.example/", "priskinator"},
		"separate STS": {Config{Endpoint: "https://store.example", STSEndpoint: "https://sts.example", Session: "run-7"}, "https://sts.example/", "run-7"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fake{status: http.StatusOK, header: http.Header{"X-Amz-Version-Id": {"1"}}}
			s := fakeStore(t, f, tt.cfg)
			for range 2 {
				if err := s.Put(t.Context(), evaluation(t, "github-actions")); err != nil {
					t.Fatal(err)
				}
			}
			if len(f.exchanges) != 1 || f.exchange != tt.address {
				t.Fatalf("%d exchanges at %s, want 1 at %s", len(f.exchanges), f.exchange, tt.address)
			}
			form, err := url.ParseQuery(f.exchanges[0])
			if err != nil {
				t.Fatal(err)
			}
			for k, want := range map[string]string{
				"RoleArn": roleARN, "RoleSessionName": tt.name, "WebIdentityToken": "job-token", "DurationSeconds": "900",
			} {
				if got := form.Get(k); got != want {
					t.Errorf("%s = %q, want %q", k, got, want)
				}
			}
			h := f.seen[0].Header
			if h.Get("X-Amz-Security-Token") != "session-token" || !strings.Contains(h.Get("Authorization"), "Credential=AKIA1/") {
				t.Errorf("the store was not asked with the session: %v", h)
			}
		})
	}
}

func TestSessionFailures(t *testing.T) {
	gone := errors.New("no id-token permission")
	for name, tt := range map[string]struct {
		cfg     Config
		session string
		want    string
	}{
		"no token":      {Config{IdentityToken: func(context.Context) (string, error) { return "", gone }}, "", gone.Error()},
		"empty answer":  {Config{}, "<AssumeRoleWithWebIdentityResponse><AssumeRoleWithWebIdentityResult/></AssumeRoleWithWebIdentityResponse>", "no credentials"},
		"not an answer": {Config{}, "nope", "assume " + roleARN},
	} {
		f := &fake{status: http.StatusOK, session: tt.session}
		err := fakeStore(t, f, tt.cfg).Put(t.Context(), evaluation(t, "github-actions"))
		if err == nil || !strings.Contains(err.Error(), tt.want) || strings.Contains(err.Error(), "job-token") || len(f.seen) != 0 {
			t.Errorf("%s: Put = %v after %d requests, want an error with %q and none", name, err, len(f.seen), tt.want)
		}
	}
}
