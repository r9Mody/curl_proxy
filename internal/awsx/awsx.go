// Package awsx builds AWS SDK configuration from the static credentials in the
// config file and validates them with STS. It deliberately ignores environment
// variables and ~/.aws so that only the configured keys are ever used.
package awsx

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/r9Mody/curl_proxy/internal/config"
)

// Config builds an aws.Config from static credentials only. No environment
// variables or shared config/credential files are consulted.
func Config(cfg *config.Config) aws.Config {
	return aws.Config{
		Region: cfg.AWS.Region,
		Credentials: credentials.NewStaticCredentialsProvider(
			cfg.AWS.AccessKeyID,
			cfg.AWS.SecretAccessKey,
			"",
		),
	}
}

// Validate calls STS GetCallerIdentity to confirm the credentials work. It
// returns an error when they are empty or rejected by AWS.
func Validate(ctx context.Context, awsCfg aws.Config) error {
	client := sts.NewFromConfig(awsCfg)
	if _, err := client.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{}); err != nil {
		return fmt.Errorf("verifying credentials: %w", err)
	}
	return nil
}
