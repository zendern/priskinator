package s3

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

const (
	issuer     = "https://token.actions.githubusercontent.com"
	gateCommit = "c41e2e83f5e2065557daaf209d9da96e70a622ef"
)

// gateClaims are the claims GitHub puts in the token of a gate run.
var gateClaims = map[string]string{
	"iss": issuer, "aud": "sts.amazonaws.com", "sub": "repo:acme@1/app@2:ref:refs/heads/main",
	"repository_owner_id": "1", "repository_id": "2", "ref": "refs/heads/main",
	"job_workflow_ref": "zendern/priskinator/.github/workflows/gate.yml@" + gateCommit,
}

// cloud is a store with roles: versitygw, its IAM service, and a stand-in for
// GitHub's token issuer that they trust. The role has the policies in
// templates/aws, with only the placeholders filled in.
type cloud struct {
	server
	sts string
	key *rsa.PrivateKey
}

const roleARN = "arn:aws:iam::000000000000:role/evidence"

func startCloud(t *testing.T) cloud {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	idp := httptest.NewServer(mux)
	t.Cleanup(idp.Close)
	answer := func(path string, v any) {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(v) })
	}
	answer("/discovery", map[string]any{"issuer": issuer, "jwks_uri": idp.URL + "/keys"})
	answer("/keys", map[string]any{"keys": []any{map[string]string{
		"kty": "RSA", "use": "sig", "alg": "RS256", "kid": "test",
		"n": base64url(key.N.Bytes()), "e": base64url(big.NewInt(int64(key.E)).Bytes()),
	}}})

	// A socket's path has to be short, and t.TempDir's may not be.
	dir, err := os.MkdirTemp("", "iam")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "private.sock")
	iam := startVersitygw(t, nil, "iam", "--dir", dir, "--private-ports", socket,
		"--oidc-allow-insecure-transport", "--oidc-allow-private-endpoints",
		"--oidc-discovery-url", issuer+"="+idp.URL+"/discovery")
	c := cloud{server: startServer(t, "--iam-standalone-endpoint", socket), sts: iam, key: key}

	c.bucket(t, "evidence", true)
	fill := strings.NewReplacer("BUCKET", "evidence", "OWNER_ID", "1", "REPO_ID", "2", "OWNER", "acme", "REPO", "app",
		"ACCOUNT_ID", "000000000000", "GATE_COMMIT", gateCommit)
	policy := func(name string) string {
		b, err := os.ReadFile("../../../../templates/aws/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return fill.Replace(string(b))
	}
	c.iam(t, url.Values{
		"Action": {"CreateOpenIDConnectProvider"}, "Url": {issuer}, "ClientIDList.member.1": {"sts.amazonaws.com"},
		"ThumbprintList.member.1": {strings.Repeat("0", 40)},
	})
	c.iam(t, url.Values{
		"Action": {"CreateRole"}, "RoleName": {"evidence"}, "AssumeRolePolicyDocument": {policy("evidence-trust-policy.json")},
	})
	c.iam(t, url.Values{
		"Action": {"PutRolePolicy"}, "RoleName": {"evidence"}, "PolicyName": {"evidence"}, "PolicyDocument": {policy("evidence-role-policy.json")},
	})
	return c
}

func base64url(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// iam sends one signed request to the IAM service.
func (c cloud) iam(t *testing.T, form url.Values) {
	t.Helper()
	form.Set("Version", "2010-05-08")
	body := form.Encode()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, c.sts+"/", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	sum := sha256.Sum256([]byte(body))
	creds, _ := owner.Retrieve(t.Context())
	if err := v4.NewSigner().SignHTTP(t.Context(), creds, req, hex.EncodeToString(sum[:]), "iam", region, time.Now()); err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if answer, _ := io.ReadAll(resp.Body); resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: %s\n%s", form.Get("Action"), resp.Status, answer)
	}
}

// token signs claims as the issuer does.
func (c cloud) token(t *testing.T, claims map[string]string) string {
	t.Helper()
	all := map[string]any{"iat": time.Now().Unix(), "exp": time.Now().Add(5 * time.Minute).Unix()}
	for k, v := range claims {
		all[k] = v
	}
	payload, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	signed := base64url([]byte(`{"alg":"RS256","kid":"test","typ":"JWT"}`)) + "." + base64url(payload)
	sum := sha256.Sum256([]byte(signed))
	sig, err := rsa.SignPKCS1v15(rand.Reader, c.key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return signed + "." + base64url(sig)
}

func (c cloud) gate(t *testing.T, claims map[string]string) *Store {
	t.Helper()
	s, err := New(Config{
		Bucket: "evidence", Region: region, Endpoint: c.endpoint, STSEndpoint: c.sts, Role: roleARN, Session: "run-1",
		IdentityToken: func(context.Context) (string, error) { return c.token(t, claims), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// TestRoleOnlyAddsRecords checks the policies people copy: the gate can add a
// record to its own repository's folder, and nothing else.
func TestRoleOnlyAddsRecords(t *testing.T) {
	c := startCloud(t)
	s := c.gate(t, gateClaims)
	r := evaluation(t, "github-actions")
	// The second Put finds the record there, without permission to read it.
	for range 2 {
		if err := s.Put(t.Context(), r); err != nil {
			t.Fatal(err)
		}
	}

	ctx, bucket := t.Context(), aws.String("evidence")
	put := func(key string, change func(*awss3.PutObjectInput)) error {
		in := &awss3.PutObjectInput{Bucket: bucket, Key: &key, Body: bytes.NewReader([]byte("x")), IfNoneMatch: aws.String("*")}
		if change != nil {
			change(in)
		}
		_, err := s.client.PutObject(ctx, in)
		return err
	}
	if err := put("github.com/acme/app/evaluations/new", nil); err != nil {
		t.Errorf("a new object in the repository's folder: %v", err)
	}
	for name, err := range map[string]error{
		"overwrite":        put(r.Key, func(in *awss3.PutObjectInput) { in.IfNoneMatch = nil }),
		"other repository": put("github.com/acme/other/evaluations/new", nil),
		"longer name":      put("github.com/acme/app2/evaluations/new", nil),
		"read": func() error {
			_, err := s.client.GetObject(ctx, &awss3.GetObjectInput{Bucket: bucket, Key: &r.Key})
			return err
		}(),
		"list": func() error {
			_, err := s.client.ListObjectsV2(ctx, &awss3.ListObjectsV2Input{Bucket: bucket})
			return err
		}(),
		"delete": func() error {
			_, err := s.client.DeleteObject(ctx, &awss3.DeleteObjectInput{Bucket: bucket, Key: &r.Key})
			return err
		}(),
		"turn off the default lock": func() error {
			_, err := s.client.PutObjectLockConfiguration(ctx, &awss3.PutObjectLockConfigurationInput{
				Bucket: bucket, ObjectLockConfiguration: &types.ObjectLockConfiguration{ObjectLockEnabled: types.ObjectLockEnabledEnabled},
			})
			return err
		}(),
	} {
		if err == nil || !strings.Contains(err.Error(), "AccessDenied") {
			t.Errorf("%s: %v, want AccessDenied", name, err)
		}
	}
}

func TestRoleTrustsOnlyTheGate(t *testing.T) {
	c := startCloud(t)
	for claim, value := range map[string]string{
		"aud":                 "https://github.com/acme",
		"repository_owner_id": "9",
		"repository_id":       "9",
		"sub":                 "repo:acme/app:ref:refs/heads/main",
		"ref":                 "refs/heads/feature",
		"job_workflow_ref":    "acme/app/.github/workflows/gate.yml@" + gateCommit,
	} {
		claims := maps.Clone(gateClaims)
		claims[claim] = value
		err := c.gate(t, claims).Put(t.Context(), evaluation(t, "github-actions"))
		if err == nil || !strings.Contains(err.Error(), "assume "+roleARN) {
			t.Errorf("%s %q: Put = %v, want the role refused", claim, value, err)
		}
	}
}
