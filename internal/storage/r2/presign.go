package r2

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// PresignedUpload contains the information a browser needs to upload one object.
type PresignedUpload struct {
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
	Key     string            `json:"key"`
}

// PresignUpload signs a PUT for the given bucket and key without sending a request to R2.
func PresignUpload(ctx context.Context, client *s3.Client, bucket, key, contentType string, expires time.Duration) (PresignedUpload, error) {
	if bucket == "" || strings.TrimSpace(key) == "" {
		return PresignedUpload{}, errors.New("R2 bucket and object key are required")
	}
	for segment := range strings.SplitSeq(key, "/") {
		if segment == "." || segment == ".." {
			return PresignedUpload{}, errors.New("R2 direct upload key must not contain dot segments")
		}
	}
	if expires < time.Second || expires > 7*24*time.Hour {
		return PresignedUpload{}, errors.New("R2 presigned upload expiry must be between 1 second and 7 days")
	}
	contentType = strings.TrimSpace(contentType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	if _, _, err := mime.ParseMediaType(contentType); err != nil {
		return PresignedUpload{}, fmt.Errorf("invalid R2 upload content type: %w", err)
	}
	request, err := s3.NewPresignClient(client).PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(bucket),
		Key:         aws.String(key),
		ContentType: aws.String(contentType),
		// An unknown body length keeps the SDK from removing Content-Type before signing.
		Body: io.LimitReader(http.NoBody, 0),
	}, s3.WithPresignExpires(expires))
	if err != nil {
		return PresignedUpload{}, fmt.Errorf("presign R2 upload: %w", err)
	}
	if request.SignedHeader.Get("Content-Type") != contentType {
		return PresignedUpload{}, errors.New("R2 presigned upload is missing the signed Content-Type")
	}
	return PresignedUpload{
		URL:     request.URL,
		Method:  request.Method,
		Headers: map[string]string{"Content-Type": contentType},
		Key:     key,
	}, nil
}
