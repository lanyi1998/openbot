package localfiles

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"
)

var ErrUnsafeTarget = errors.New("target is not a regular file")
var ErrTooLarge = errors.New("file size limit exceeded")
var ErrSizeMismatch = errors.New("file size mismatch")

// WriteAtomic updates a regular text file within an opened, confined directory.
func WriteAtomic(dir *os.Root, name, content string) error {
	_, err := WriteAtomicReader(dir, name, strings.NewReader(content), 0644, 0, -1)
	return err
}

// WriteAtomicReader publishes a file only after the complete stream is saved and validated.
// A zero limit means unbounded; expected -1 means that the length is not known ahead of time.
func WriteAtomicReader(dir *os.Root, name string, source io.Reader, mode os.FileMode, limit, expected int64) (int64, error) {
	info, err := dir.Lstat(name)
	if err != nil && !os.IsNotExist(err) {
		return 0, err
	}
	if err == nil && !info.Mode().IsRegular() {
		return 0, ErrUnsafeTarget
	}
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return 0, err
	}
	temp := ".openbot-" + hex.EncodeToString(random)
	file, err := dir.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return 0, err
	}
	defer dir.Remove(temp)
	if limit > 0 {
		source = io.LimitReader(source, limit+1)
	}
	size, copyErr := io.Copy(file, source)
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return size, err
	}
	if limit > 0 && size > limit {
		return size, ErrTooLarge
	}
	if expected >= 0 && size != expected {
		return size, ErrSizeMismatch
	}
	return size, dir.Rename(temp, name)
}
