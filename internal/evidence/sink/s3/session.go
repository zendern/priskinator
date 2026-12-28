package s3

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

// sessionSeconds is the shortest session STS gives. A record takes seconds to
// write.
const sessionSeconds = 900

// session exchanges the job's OIDC token for credentials of a role. The token
// is the only proof, so there is no stored secret (ADR 0009).
type session struct {
	sts        *sts.Client
	role, name string
	token      func(context.Context) (string, error)
}

// Retrieve implements aws.CredentialsProvider.
func (s session) Retrieve(ctx context.Context) (aws.Credentials, error) {
	token, err := s.token(ctx)
	if err != nil {
		return aws.Credentials{}, err
	}
	out, err := s.sts.AssumeRoleWithWebIdentity(ctx, &sts.AssumeRoleWithWebIdentityInput{
		RoleArn: &s.role, RoleSessionName: &s.name, WebIdentityToken: &token, DurationSeconds: aws.Int32(sessionSeconds),
	})
	if err != nil {
		return aws.Credentials{}, fmt.Errorf("assume %s: %w", s.role, err)
	}
	c := out.Credentials
	if c == nil {
		return aws.Credentials{}, fmt.Errorf("assume %s: %w", s.role, errors.New("the answer has no credentials"))
	}
	return aws.Credentials{
		AccessKeyID: aws.ToString(c.AccessKeyId), SecretAccessKey: aws.ToString(c.SecretAccessKey),
		SessionToken: aws.ToString(c.SessionToken), CanExpire: true, Expires: aws.ToTime(c.Expiration),
	}, nil
}
