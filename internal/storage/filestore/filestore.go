package filestore

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"project/internal/localfiles"
)

type Store struct {
	dir string
}

func New(dir string) *Store {
	return &Store{dir: dir}
}

func localKey(key string) (string, error) {
	name, err := filepath.Localize(key)
	if err != nil || name == "." || strings.ContainsRune(key, '\\') {
		return "", fmt.Errorf("invalid file key %q: %w", key, fs.ErrInvalid)
	}
	return name, nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

func (s *Store) UploadFile(ctx context.Context, key, path, _ string) error {
	if _, err := localKey(key); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	source, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open upload file: %w", err)
	}
	defer source.Close()
	_, err = s.UploadReader(ctx, key, source, 0)
	return err
}

// UploadReader streams an upload into private storage using an atomic rename.
func (s *Store) UploadReader(ctx context.Context, key string, source io.Reader, limit int64) (int64, error) {
	name, err := localKey(key)
	if err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		return 0, err
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	parent := filepath.Dir(name)
	if err := root.MkdirAll(parent, 0700); err != nil {
		return 0, err
	}
	dir, err := root.OpenRoot(parent)
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	return localfiles.WriteAtomicReader(dir, filepath.Base(name), contextReader{ctx, source}, 0600, limit, -1)
}

func (s *Store) Open(key string) (*os.File, error) {
	name, err := localKey(key)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fs.ErrInvalid
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	actual, err := file.Stat()
	if err != nil || !os.SameFile(info, actual) {
		file.Close()
		return nil, fs.ErrInvalid
	}
	return file, nil
}

func (s *Store) Remove(key string) error {
	name, err := localKey(key)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(s.dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	err = root.Remove(name)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// RemoveDirectory removes a confined, application-generated storage prefix.
func (s *Store) RemoveDirectory(key string) error {
	name, err := localKey(key)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(s.dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	return root.RemoveAll(name)
}
