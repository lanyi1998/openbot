package storage

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"

	"project/internal/config"
)

func TestDisabledR2StoresFilesLocally(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx := context.Background()
	store, err := New(ctx, config.R2Config{AccountID: "unused-account", Bucket: "unused-bucket"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "hello.txt")
	if err := os.WriteFile(path, []byte("hello file storage"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.UploadFile(ctx, "examples/hello.txt", path, "text/plain"); err != nil {
		t.Fatal(err)
	}
	if _, err := PresignUpload(ctx, store, "examples/hello.txt", "text/plain", time.Minute); !errors.Is(err, ErrDirectUploadUnsupported) {
		t.Fatalf("presign with local storage = %v, want ErrDirectUploadUnsupported", err)
	}
	contents, err := os.ReadFile("data/files/examples/hello.txt")
	if err != nil || string(contents) != "hello file storage" {
		t.Fatalf("stored file = %q, error = %v", contents, err)
	}
	if err := store.UploadFile(ctx, "../outside.txt", path, "text/plain"); !errors.Is(err, fs.ErrInvalid) {
		t.Fatalf("path traversal error = %v, want fs.ErrInvalid", err)
	}
	if err := store.UploadFile(ctx, "examples/hello.txt", filepath.Dir(path), "text/plain"); err == nil {
		t.Fatal("uploading a directory succeeded")
	}
	contents, err = os.ReadFile("data/files/examples/hello.txt")
	if err != nil || string(contents) != "hello file storage" {
		t.Fatalf("failed upload replaced the existing file: %q, error = %v", contents, err)
	}
}

func TestEnabledR2SelectsConfiguredBucket(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("AWS_CONFIG_FILE", "missing-config")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", "missing-credentials")
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_DEFAULT_PROFILE", "")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	cfg := config.R2Config{
		Enabled: true, AccountID: "test-account", AccessKeyID: "test-key", SecretAccessKey: "test-secret",
	}
	if _, err := New(context.Background(), cfg); err == nil {
		t.Fatal("enabled R2 without a bucket succeeded")
	}
	cfg.Bucket = "test-bucket"
	store, err := New(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	remote, ok := store.(r2Store)
	if !ok || remote.bucket != "test-bucket" {
		t.Fatalf("expected R2 store for test-bucket, got %T", store)
	}
	if endpoint := aws.ToString(remote.client.Options().BaseEndpoint); endpoint != "https://test-account.r2.cloudflarestorage.com" {
		t.Fatalf("unexpected R2 endpoint: %s", endpoint)
	}
	if _, err := os.Stat("data/files"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("enabling R2 created a local storage directory or stat failed: %v", err)
	}
}

func TestPresignUpload(t *testing.T) {
	ctx := context.Background()
	store, err := New(ctx, config.R2Config{
		Enabled: true, AccountID: "test-account", AccessKeyID: "test-key", SecretAccessKey: "test-secret",
		Bucket: "test-bucket", Domain: "https://files.example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	key := "uploads/测试 #1+draft.txt"
	upload, err := PresignUpload(ctx, store, key, "text/plain", 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if upload.Method != http.MethodPut || upload.Key != key || len(upload.Headers) != 1 || upload.Headers["Content-Type"] != "text/plain" {
		t.Fatalf("unexpected browser request: method = %q, key = %q, headers = %v", upload.Method, upload.Key, upload.Headers)
	}
	signedURL, err := url.Parse(upload.URL)
	if err != nil {
		t.Fatal(err)
	}
	if signedURL.Scheme != "https" || signedURL.Host != "test-account.r2.cloudflarestorage.com" || signedURL.Path != "/test-bucket/"+key || signedURL.Fragment != "" {
		t.Fatalf("unexpected R2 target: %s://%s%s", signedURL.Scheme, signedURL.Host, signedURL.EscapedPath())
	}
	query := signedURL.Query()
	if query.Get("X-Amz-Expires") != "300" || query.Get("X-Amz-SignedHeaders") != "content-type;host" || query.Get("X-Amz-Signature") == "" {
		t.Fatalf("unexpected upload signature parameters: expires = %q, signed headers = %q", query.Get("X-Amz-Expires"), query.Get("X-Amz-SignedHeaders"))
	}
}
