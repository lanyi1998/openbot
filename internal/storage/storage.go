package storage

import (
	"context"
	"errors"
	"time"

	"project/internal/config"
	"project/internal/storage/filestore"
	"project/internal/storage/r2"

	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const localDirectory = "data/files"

func Local() *filestore.Store { return filestore.New(localDirectory) }

// ErrDirectUploadUnsupported indicates that the selected store cannot sign a direct upload.
var ErrDirectUploadUnsupported = errors.New("direct upload requires R2 storage")

type Store interface {
	UploadFile(ctx context.Context, key, path, contentType string) error
}

// New selects the upload backend once from the application configuration.
func New(ctx context.Context, cfg config.R2Config) (Store, error) {
	if !cfg.Enabled {
		return Local(), nil
	}
	if cfg.Bucket == "" {
		return nil, errors.New("R2 bucket is required")
	}
	client, err := r2.NewClient(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return r2Store{client: client, bucket: cfg.Bucket}, nil
}

// PresignUpload signs a browser upload using the R2 client and bucket selected by New.
func PresignUpload(ctx context.Context, store Store, key, contentType string, expires time.Duration) (r2.PresignedUpload, error) {
	remote, ok := store.(r2Store)
	if !ok {
		return r2.PresignedUpload{}, ErrDirectUploadUnsupported
	}
	return r2.PresignUpload(ctx, remote.client, remote.bucket, key, contentType, expires)
}

type r2Store struct {
	client *s3.Client
	bucket string
}

func (s r2Store) UploadFile(ctx context.Context, key, path, contentType string) error {
	return r2.UploadFile(ctx, s.client, s.bucket, key, path, contentType)
}
