package attachments

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"project/internal/models"
	"project/internal/storage"
	"project/internal/storage/filestore"
	"project/internal/workspace"

	"github.com/google/uuid"
)

const MaxFiles = 8
const MaxFileSize = workspace.MaxAttachmentSize
const MaxMessageSize = 64 << 20

var ErrInvalid = errors.New("invalid attachment")

type Service struct{ Files *filestore.Store }

func Local() Service { return Service{Files: storage.Local()} }

func prefix(user uint64, botID string) string {
	return path.Join("bots", strconv.FormatUint(user, 10), botID, "attachments")
}
func Key(item models.BotAttachment) string {
	return path.Join(prefix(item.UserID, item.BotID), item.ID)
}
func WorkspacePath(item models.BotAttachment) string {
	return path.Join("attachments", item.ID, item.Name)
}

func Name(value string) (string, error) {
	value = path.Base(strings.ReplaceAll(strings.TrimSpace(value), "\\", "/"))
	if value == "" || value == "." || value == ".." || value == "/" || !utf8.ValidString(value) || len(value) > 240 {
		return "", ErrInvalid
	}
	lower := strings.ToLower(value)
	if lower == ".env" || strings.HasPrefix(lower, ".env.") {
		return "", ErrInvalid
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return "", ErrInvalid
		}
	}
	// Workspace paths cannot contain hidden components.
	if strings.HasPrefix(value, ".") {
		value = "_" + value
	}
	if len(value) > 240 {
		return "", ErrInvalid
	}
	return value, nil
}

func IsImage(contentType string) bool {
	switch contentType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	default:
		return false
	}
}

// Save persists a bounded stream before its metadata is committed with a message.
func (s Service) Save(ctx context.Context, user uint64, botID, name string, source io.Reader) (models.BotAttachment, error) {
	var item models.BotAttachment
	name, err := Name(name)
	if err != nil {
		return item, err
	}
	reader := bufio.NewReader(source)
	sample, err := reader.Peek(512)
	if err != nil && !errors.Is(err, io.EOF) {
		return item, err
	}
	item = models.BotAttachment{ID: uuid.NewString(), UserID: user, BotID: botID, Name: name, ContentType: http.DetectContentType(sample)}
	if len(sample) == 0 {
		item.ContentType = "application/octet-stream"
	}
	size, err := s.Files.UploadReader(ctx, Key(item), reader, MaxFileSize)
	if err != nil {
		return models.BotAttachment{}, err
	}
	item.Size = size
	return item, nil
}

func (s Service) Open(item models.BotAttachment) (*os.File, error) {
	file, err := s.Files.Open(Key(item))
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || info.Size() != item.Size {
		file.Close()
		return nil, fmt.Errorf("attachment length mismatch")
	}
	return file, nil
}

func (s Service) Remove(item models.BotAttachment) error { return s.Files.Remove(Key(item)) }
func (s Service) DeleteBot(user uint64, botID string) error {
	return s.Files.RemoveDirectory(prefix(user, botID))
}

func (s Service) DeleteUser(user uint64) error {
	return errors.Join(
		s.Files.RemoveDirectory(path.Join("bots", strconv.FormatUint(user, 10))),
		s.Files.RemoveDirectory(path.Join("groups", strconv.FormatUint(user, 10))),
	)
}
