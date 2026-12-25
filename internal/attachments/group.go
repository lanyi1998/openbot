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

	"project/internal/models"

	"github.com/google/uuid"
)

func groupPrefix(user uint64, groupID string) string {
	return path.Join("groups", strconv.FormatUint(user, 10), groupID, "attachments")
}

func GroupKey(item models.GroupAttachment) string {
	return path.Join(groupPrefix(item.UserID, item.GroupID), item.ID)
}

func GroupWorkspacePath(item models.GroupAttachment) string {
	return path.Join("attachments", item.ID, item.Name)
}

func (s Service) SaveGroup(ctx context.Context, user uint64, groupID, name string, source io.Reader) (models.GroupAttachment, error) {
	var item models.GroupAttachment
	name, err := Name(name)
	if err != nil {
		return item, err
	}
	reader := bufio.NewReader(source)
	sample, err := reader.Peek(512)
	if err != nil && !errors.Is(err, io.EOF) {
		return item, err
	}
	item = models.GroupAttachment{ID: uuid.NewString(), UserID: user, GroupID: groupID, Name: name, ContentType: http.DetectContentType(sample)}
	if len(sample) == 0 {
		item.ContentType = "application/octet-stream"
	}
	size, err := s.Files.UploadReader(ctx, GroupKey(item), reader, MaxFileSize)
	if err != nil {
		return models.GroupAttachment{}, err
	}
	item.Size = size
	return item, nil
}

func (s Service) OpenGroup(item models.GroupAttachment) (*os.File, error) {
	file, err := s.Files.Open(GroupKey(item))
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

func (s Service) RemoveGroup(item models.GroupAttachment) error {
	return s.Files.Remove(GroupKey(item))
}

func (s Service) DeleteGroup(user uint64, groupID string) error {
	return s.Files.RemoveDirectory(path.Join("groups", strconv.FormatUint(user, 10), groupID))
}
