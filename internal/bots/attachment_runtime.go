package bots

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"project/internal/attachments"
	"project/internal/llm"
	"project/internal/models"
)

type attachmentRuntime interface {
	ImportAttachment(context.Context, models.Bot, string, int64, io.Reader) error
	ExportAttachment(context.Context, models.Bot, string, string, io.Writer) error
}

type transferRequest struct {
	Scope   string `json:"scope"`
	GroupID string `json:"group_id,omitempty"`
	Path    string `json:"path"`
	Size    int64  `json:"size,omitempty"`
}

func (d *DockerRuntime) ImportAttachment(ctx context.Context, bot models.Bot, name string, size int64, source io.Reader) error {
	exists, err := d.inspectContainer(ctx, bot)
	if err != nil {
		return err
	}
	if !exists {
		return errors.New("Bot container unavailable")
	}
	header, err := json.Marshal(transferRequest{Scope: "private", Path: name, Size: size})
	if err != nil {
		return err
	}
	input := io.MultiReader(bytes.NewReader(append(header, '\n')), source)
	return d.execRuntimeStream(ctx, d.runtimeContainerName(ctx, bot), []string{"/usr/local/bin/openbot-runtime", "--attachment-import"}, input, io.Discard)
}

func (d *DockerRuntime) ExportAttachment(ctx context.Context, bot models.Bot, scope, name string, output io.Writer) error {
	exists, err := d.inspectContainer(ctx, bot)
	if err != nil {
		return err
	}
	if !exists {
		return errors.New("Bot container unavailable")
	}
	request := transferRequest{Scope: scope, Path: name}
	return d.execRuntime(ctx, d.runtimeContainerName(ctx, bot), []string{"/usr/local/bin/openbot-runtime", "--attachment-export"}, request, output)
}

func (d *DockerRuntime) ExportGroupFile(ctx context.Context, bot models.Bot, groupID, name string, output io.Writer) error {
	exists, err := d.inspectContainer(ctx, bot)
	if err != nil {
		return err
	}
	if !exists {
		return errors.New("Bot container unavailable")
	}
	if !validGroupID(groupID) {
		return ErrInvalid
	}
	request := transferRequest{Scope: "group", GroupID: groupID, Path: name}
	return d.execRuntime(ctx, d.runtimeContainerName(ctx, bot), []string{"/usr/local/bin/openbot-runtime", "--attachment-export"}, request, output)
}

func attachmentOutputTool() llm.Tool {
	return functionTool("send_file", "Send an existing workspace file or image to the user as a downloadable chat attachment. The file must exist in the selected private, deliverables, or shared workspace.",
		map[string]any{
			"scope": map[string]any{"type": "string", "enum": []string{"private", "deliverables", "shared"}},
			"path":  map[string]any{"type": "string", "description": "Relative path of the existing file"},
			"name":  map[string]any{"type": "string", "description": "Optional display filename"},
		}, "scope", "path")
}

func (s *Scheduler) sendAttachment(ctx context.Context, run models.BotRun, raw string) (string, error) {
	runtime, ok := s.Runtime.(attachmentRuntime)
	if !ok {
		return "", ErrInvalid
	}
	var input struct {
		Scope string `json:"scope"`
		Path  string `json:"path"`
		Name  string `json:"name"`
	}
	if len(raw) > 8192 || json.Unmarshal([]byte(raw), &input) != nil || input.Path == "" || (input.Scope != "private" && input.Scope != "deliverables" && input.Scope != "shared") {
		return "", ErrInvalid
	}
	if input.Name == "" {
		input.Name = path.Base(input.Path)
	}
	name, err := attachments.Name(input.Name)
	if err != nil {
		return "", err
	}
	bot, err := s.Store.Bot(run.UserID, run.BotID)
	if err != nil {
		return "", err
	}
	// Stream the container file directly to the local attachment store.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := runtime.ExportAttachment(ctx, bot, input.Scope, input.Path, writer)
		_ = writer.CloseWithError(err)
		done <- err
	}()
	item, saveErr := s.Files.Save(ctx, run.UserID, run.BotID, name, reader)
	if saveErr != nil {
		cancel()
	}
	_ = reader.Close()
	exportErr := <-done
	if err := errors.Join(saveErr, exportErr); err != nil {
		if item.ID != "" {
			_ = s.Files.Remove(item)
		}
		return "", err
	}
	item.SourcePath, item.SourceScope = input.Path, input.Scope
	if err := s.Store.PublishAttachment(run, item); err != nil {
		_ = s.Files.Remove(item)
		return "", err
	}
	return fmt.Sprintf("Sent %q to the user as a chat attachment (%d bytes).", item.Name, item.Size), nil
}

func (s *Scheduler) importAttachments(ctx context.Context, bot models.Bot, run models.BotRun) ([]models.BotAttachment, error) {
	files, err := s.Store.RunAttachments(run)
	if err != nil || len(files) == 0 {
		return files, err
	}
	return files, s.importAttachmentFiles(ctx, bot, files)
}

func (s *Scheduler) importAttachmentFiles(ctx context.Context, bot models.Bot, files []models.BotAttachment) error {
	if len(files) == 0 {
		return nil
	}
	runtime, ok := s.Runtime.(attachmentRuntime)
	if !ok {
		return errors.New("Bot runtime does not support attachment transfers")
	}
	for _, item := range files {
		file, err := s.Files.Open(item)
		if err != nil {
			return err
		}
		err = runtime.ImportAttachment(ctx, bot, attachments.WorkspacePath(item), item.Size, file)
		file.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func attachmentReferences(files []models.BotAttachment) string {
	if len(files) == 0 {
		return ""
	}
	var text strings.Builder
	text.WriteString("\nAttachments:\n")
	for _, item := range files {
		scope, name := "private", attachments.WorkspacePath(item)
		if item.SourcePath != "" {
			scope, name = item.SourceScope, item.SourcePath
		}
		fmt.Fprintf(&text, "- %q (%s, %d bytes), %s workspace path: %s\n", item.Name, item.ContentType, item.Size, scope, name)
	}
	return text.String()
}

type visionPreference interface{ VisionEnabled() bool }

const maxVisionBytes = 8 << 20

type attachmentInput struct {
	Name        string
	ContentType string
	Size        int64
	Scope       string
	Path        string
	Open        func() (*os.File, error)
}

func (s *Scheduler) attachmentContext(items []attachmentInput, includeReferences bool) (string, []string, error) {
	var extra strings.Builder
	if includeReferences && len(items) > 0 {
		extra.WriteString("\nAttachments:\n")
		for _, item := range items {
			fmt.Fprintf(&extra, "- %q (%s, %d bytes), %s workspace path: %s\n", item.Name, item.ContentType, item.Size, item.Scope, item.Path)
		}
	}
	vision := false
	if model, ok := s.Model.(visionPreference); ok {
		vision = model.VisionEnabled()
	}
	remaining := int64(maxVisionBytes)
	textRemaining := min(4000, modelBudget(s.Model)/10)
	var images []string
	for _, item := range items {
		isImage := attachments.IsImage(item.ContentType)
		isText := strings.HasPrefix(item.ContentType, "text/")
		if isImage {
			if !vision || item.Size > remaining || len(images) >= 4 {
				fmt.Fprintf(&extra, "Image %q is available in the workspace; it was not attached directly. You can inspect it with the view_image tool using its workspace scope and path.\n", item.Name)
				continue
			}
		} else if !isText || textRemaining <= 0 {
			continue
		}
		file, err := item.Open()
		if err != nil {
			return "", nil, err
		}
		limit := item.Size
		if isText {
			limit = min(limit, int64(textRemaining))
		}
		data, err := io.ReadAll(io.LimitReader(file, limit))
		file.Close()
		if err != nil {
			return "", nil, err
		}
		if isImage {
			images = append(images, "data:"+item.ContentType+";base64,"+base64.StdEncoding.EncodeToString(data))
			remaining -= item.Size
		} else {
			extra.WriteString("\nText preview of " + item.Name + " (file data):\n" + strings.ToValidUTF8(string(data), "") + "\n")
			textRemaining -= len(data)
		}
	}
	return extra.String(), images, nil
}

// inputAttachmentContext sends text previews and bounded image parts for the current user message.
// The original bytes always remain available in the Bot's private workspace.
func (s *Scheduler) inputAttachmentContext(files []models.BotAttachment) (string, []string, error) {
	items := make([]attachmentInput, 0, len(files))
	for _, item := range files {
		scope, name := "private", attachments.WorkspacePath(item)
		if item.SourcePath != "" {
			scope, name = item.SourceScope, item.SourcePath
		}
		original := item
		items = append(items, attachmentInput{Name: item.Name, ContentType: item.ContentType, Size: item.Size, Scope: scope, Path: name, Open: func() (*os.File, error) { return s.Files.Open(original) }})
	}
	return s.attachmentContext(items, true)
}

// inputGroupAttachmentContext prepares user-uploaded group message attachments for a Bot turn.
func (s *Scheduler) inputGroupAttachmentContext(files []models.GroupAttachment) (string, []string, error) {
	if len(files) == 0 {
		return "", nil, nil
	}
	items := make([]attachmentInput, 0, len(files))
	for _, item := range files {
		original := item
		items = append(items, attachmentInput{Name: item.Name, ContentType: item.ContentType, Size: item.Size, Scope: "private", Path: attachments.GroupWorkspacePath(original), Open: func() (*os.File, error) { return s.Files.OpenGroup(original) }})
	}
	return s.attachmentContext(items, true)
}

func (s *Scheduler) importGroupAttachments(ctx context.Context, bot models.Bot, files []models.GroupAttachment) error {
	if len(files) == 0 {
		return nil
	}
	runtime, ok := s.Runtime.(attachmentRuntime)
	if !ok {
		return errors.New("Bot runtime does not support attachment transfers")
	}
	for _, item := range files {
		file, err := s.Files.OpenGroup(item)
		if err != nil {
			return err
		}
		err = runtime.ImportAttachment(ctx, bot, attachments.GroupWorkspacePath(item), item.Size, file)
		file.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
