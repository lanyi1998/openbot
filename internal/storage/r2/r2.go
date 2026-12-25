package r2

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"project/internal/config"
)

// NewClient creates an S3-compatible client for the configured R2 account.
func NewClient(ctx context.Context, cfg config.R2Config) (*s3.Client, error) {
	if cfg.AccountID == "" || cfg.AccessKeyID == "" || cfg.SecretAccessKey == "" {
		return nil, errors.New("R2 account ID and access keys are required")
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion("auto"),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, "")),
		awsconfig.WithRequestChecksumCalculation(aws.RequestChecksumCalculationWhenRequired),
	)
	if err != nil {
		return nil, fmt.Errorf("load R2 client config: %w", err)
	}
	return s3.NewFromConfig(awsCfg, func(options *s3.Options) {
		options.BaseEndpoint = aws.String("https://" + cfg.AccountID + ".r2.cloudflarestorage.com")
		options.UsePathStyle = true
	}), nil
}

// UploadFile is an example of uploading a local file to an R2 bucket.
func UploadFile(ctx context.Context, client *s3.Client, bucket, key, path, contentType string) error {
	if bucket == "" || key == "" {
		return errors.New("R2 bucket and object key are required")
	}
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open upload file: %w", err)
	}
	defer file.Close()
	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(key),
		Body: file, ContentType: aws.String(contentType),
	})
	if err != nil {
		return fmt.Errorf("upload file to R2: %w", err)
	}
	return nil
}
