package r2

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"project/internal/config"
)

func TestNewClientGeneratesEndpoint(t *testing.T) {
	cfg := config.R2Config{AccountID: "account123", AccessKeyID: "key", SecretAccessKey: "secret"}
	client, err := NewClient(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got := aws.ToString(client.Options().BaseEndpoint); got != "https://account123.r2.cloudflarestorage.com" {
		t.Fatalf("unexpected R2 endpoint: %s", got)
	}
}

func TestUploadFile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assertUploadRequest(t, r)
		w.Header().Set("ETag", `"example-etag"`)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "hello.txt")
	if err := os.WriteFile(path, []byte("hello R2"), 0600); err != nil {
		t.Fatal(err)
	}
	client := s3.NewFromConfig(aws.Config{
		Region: "auto", Credentials: credentials.NewStaticCredentialsProvider("key", "secret", ""),
		BaseEndpoint: aws.String(server.URL), RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
	}, func(options *s3.Options) { options.UsePathStyle = true })
	if err := UploadFile(context.Background(), client, "test-bucket", "examples/hello.txt", path, "text/plain"); err != nil {
		t.Fatal(err)
	}
}

func TestPresignUploadRejectsInvalidRequests(t *testing.T) {
	client := s3.New(s3.Options{
		Region:      "auto",
		Credentials: credentials.NewStaticCredentialsProvider("key", "secret", ""),
	})
	for _, test := range []struct {
		name        string
		bucket      string
		key         string
		contentType string
		expires     time.Duration
	}{
		{"missing bucket", "", "file.txt", "text/plain", time.Minute},
		{"missing key", "bucket", "", "text/plain", time.Minute},
		{"dot segment", "bucket", "uploads/../file.txt", "text/plain", time.Minute},
		{"invalid content type", "bucket", "file.txt", "invalid content type", time.Minute},
		{"subsecond expiry", "bucket", "file.txt", "text/plain", time.Millisecond},
		{"expiry over 7 days", "bucket", "file.txt", "text/plain", 7*24*time.Hour + time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := PresignUpload(context.Background(), client, test.bucket, test.key, test.contentType, test.expires); err == nil {
				t.Fatal("presigning an invalid upload succeeded")
			}
		})
	}
}

func assertUploadRequest(t *testing.T, r *http.Request) {
	t.Helper()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Errorf("read upload: %v", err)
	}
	if r.Method != http.MethodPut || r.URL.Path != "/test-bucket/examples/hello.txt" {
		t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
	}
	if string(body) != "hello R2" || r.Header.Get("Content-Type") != "text/plain" {
		t.Errorf("unexpected upload body or content type")
	}
}
