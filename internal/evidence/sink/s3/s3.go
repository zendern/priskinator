// Package s3 stores evidence records in an S3-compatible object store that
// keeps each one unchanged until its retention ends (ADR 0009, ADR 0043). It is
// the only package that uses the AWS SDK.
package s3

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go"

	"github.com/zendern/priskinator/internal/evidence"
)

// DefaultRetentionDays is the longest that 13 months can be: a 12-month audit
// period and a month to report on it (ADR 0009).
const DefaultRetentionDays = 397

// requestTimeout bounds one attempt. The SDK makes up to three.
const requestTimeout = 30 * time.Second

// Config says which bucket to write to.
type Config struct {
	// Bucket must have object lock turned on, which also turns on versioning.
	Bucket string
	// Region is the bucket's region.
	Region string
	// Endpoint is the https address of an S3-compatible store. Empty means AWS.
	Endpoint string
	// RetentionDays is how long nobody can delete a record. 0 means
	// DefaultRetentionDays.
	RetentionDays int
	// Role is the ARN of the role that may write to the bucket. The job's
	// identity token is exchanged for a short session of it. Nothing is read
	// from AWS variables or configuration files, so no stored key can be used.
	Role string
	// STSEndpoint is the https address that exchanges the token. Empty means
	// Endpoint, or AWS when that is empty too.
	STSEndpoint string
	// Session names the session in the store's access log, such as the ID of
	// the run. Empty means "priskinator".
	Session string
	// IdentityToken returns the OIDC token of the running job.
	IdentityToken func(context.Context) (string, error)
	// Transport sends the requests; nil means http.DefaultTransport.
	Transport http.RoundTripper
}

// Store is a sink.Sink that writes each record to a bucket once, locked in
// compliance mode.
type Store struct {
	client    *awss3.Client
	bucket    string
	retention int
}

// New returns the store cfg describes. It sends nothing.
func New(cfg Config) (*Store, error) {
	if cfg.Bucket == "" || cfg.Region == "" {
		return nil, errors.New("evidence store: want a bucket and a region")
	}
	if cfg.RetentionDays < 0 {
		return nil, fmt.Errorf("evidence store: retention of %d days: want 1 or more", cfg.RetentionDays)
	}
	if cfg.Role == "" || cfg.IdentityToken == nil {
		return nil, errors.New("evidence store: want a role and the job's identity token")
	}
	client := &http.Client{
		Transport: cfg.Transport,
		Timeout:   requestTimeout,
		// A redirect would send the record or the token somewhere the
		// configuration doesn't name.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	exchange := sts.Options{Region: cfg.Region, HTTPClient: client}
	if address := cmp.Or(cfg.STSEndpoint, cfg.Endpoint); address != "" {
		if err := checkEndpoint(address); err != nil {
			return nil, fmt.Errorf("evidence store token exchange: %w", err)
		}
		exchange.BaseEndpoint = &address
	}
	opts := awss3.Options{
		Region:     cfg.Region,
		HTTPClient: client,
		Credentials: aws.NewCredentialsCache(session{
			sts: sts.New(exchange), role: cfg.Role, name: cmp.Or(cfg.Session, "priskinator"), token: cfg.IdentityToken,
		}),
	}
	if cfg.Endpoint != "" {
		if err := checkEndpoint(cfg.Endpoint); err != nil {
			return nil, fmt.Errorf("evidence store: %w", err)
		}
		opts.BaseEndpoint = &cfg.Endpoint
		// Few stores other than AWS have a host name for each bucket.
		opts.UsePathStyle = true
	}
	return &Store{
		client: awss3.New(opts), bucket: cfg.Bucket,
		retention: cmp.Or(cfg.RetentionDays, DefaultRetentionDays),
	}, nil
}

// checkEndpoint refuses an address that would send records unencrypted, except
// to this machine, where the tests run a store. The error doesn't repeat the
// address, which may hold a password.
func checkEndpoint(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" {
		return errors.New("endpoint: want https://host")
	}
	ip, _ := netip.ParseAddr(u.Hostname())
	if u.Scheme != "https" && (u.Scheme != "http" || !ip.IsLoopback()) {
		return errors.New("endpoint: want https://host")
	}
	return nil
}

// Put implements sink.Sink. It refuses a record that isn't admissible as real
// evidence. It needs permission only to write, so it can't read back what is
// already stored under r's key; the key holds the content's hash, so that is
// the same record.
func (s *Store) Put(ctx context.Context, r evidence.Record) error {
	err := r.Admissible()
	if err == nil {
		err = s.put(ctx, r)
	}
	if err != nil {
		return fmt.Errorf("store evidence %s: %w", r.Key, err)
	}
	return nil
}

func (s *Store) put(ctx context.Context, r evidence.Record) error {
	sum := sha256.Sum256(r.Data)
	out, err := s.client.PutObject(ctx, &awss3.PutObjectInput{
		Bucket:      &s.bucket,
		Key:         &r.Key,
		Body:        bytes.NewReader(r.Data),
		ContentType: aws.String("application/json"),
		// The store checks that it received exactly the bytes the key names.
		ChecksumSHA256: aws.String(base64.StdEncoding.EncodeToString(sum[:])),
		// Write only when nothing has this key yet.
		IfNoneMatch:               aws.String("*"),
		ObjectLockMode:            types.ObjectLockModeCompliance,
		ObjectLockRetainUntilDate: aws.Time(time.Now().UTC().AddDate(0, 0, s.retention)),
	})
	var refused smithy.APIError
	if errors.As(err, &refused) && refused.ErrorCode() == "PreconditionFailed" {
		return nil
	}
	if err != nil {
		return err
	}
	// Object lock needs versioning. A store without versions ignored the lock.
	if aws.ToString(out.VersionId) == "" {
		return errors.New("the store returned no version, so the record isn't locked: turn on object lock for the bucket")
	}
	return nil
}
