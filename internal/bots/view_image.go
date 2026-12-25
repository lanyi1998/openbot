package bots

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"project/internal/llm"
	"project/internal/models"
)

const maxViewImageBytes = 8 << 20

type toolImagesKey struct{}

type toolImageCollector struct {
	images []string
}

func appendToolImage(ctx context.Context, dataURL string) bool {
	collector, ok := ctx.Value(toolImagesKey{}).(*toolImageCollector)
	if !ok || collector == nil {
		return false
	}
	collector.images = append(collector.images, dataURL)
	return true
}

func viewImageTool() llm.Tool {
	return functionTool("view_image", "Look at an image file in the workspace as visual input. Use this to inspect screenshots, photos, design references or generated images. Supported formats: PNG, JPEG, GIF, WebP. The image is added to your conversation so you can see it.",
		map[string]any{
			"scope": map[string]any{"type": "string", "enum": []string{"private", "deliverables", "shared", "group"}, "description": "private (this Bot), deliverables (this Bot's deliverables), shared (user workspace), or group (current group chat shared folder)"},
			"path":  map[string]any{"type": "string", "description": "Relative path of the image file in the chosen workspace"},
		}, "scope", "path")
}

func (s *Scheduler) callViewImage(ctx context.Context, run models.BotRun, raw string) (string, error) {
	runtime, ok := s.Runtime.(attachmentRuntime)
	if !ok {
		return "Image viewing is not available in this runtime.", nil
	}
	var input struct {
		Scope string `json:"scope"`
		Path  string `json:"path"`
	}
	if len(raw) > 8192 || json.Unmarshal([]byte(raw), &input) != nil || input.Path == "" || (input.Scope != "private" && input.Scope != "deliverables" && input.Scope != "shared" && input.Scope != "group") {
		return "", ErrInvalid
	}
	if model, ok := s.Model.(visionPreference); ok && !model.VisionEnabled() {
		return "Image input is disabled in platform settings.", nil
	}
	bot, err := s.Store.Bot(run.UserID, run.BotID)
	if err != nil {
		return "", err
	}
	var output bytes.Buffer
	var exportErr error
	if input.Scope == "group" {
		gc := groupTurnFromContext(ctx)
		if gc == nil {
			return "Group workspace is only available inside a group chat.", nil
		}
		exporter, ok := s.Runtime.(interface {
			ExportGroupFile(context.Context, models.Bot, string, string, io.Writer) error
		})
		if !ok {
			return "Image viewing is not available in this runtime.", nil
		}
		exportErr = exporter.ExportGroupFile(ctx, bot, gc.exec.group.ID, input.Path, &output)
	} else {
		exportErr = runtime.ExportAttachment(ctx, bot, input.Scope, input.Path, &output)
	}
	if exportErr != nil {
		return "Unable to open image file. Ensure the path exists in the selected workspace: " + input.Path, nil
	}
	data := output.Bytes()
	if len(data) == 0 {
		return "Image file is empty.", nil
	}
	if len(data) > maxViewImageBytes {
		return fmt.Sprintf("Image file is too large to view (%d bytes, limit %d).", len(data), maxViewImageBytes), nil
	}
	mediaType := http.DetectContentType(data)
	switch mediaType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return fmt.Sprintf("Unsupported image format %q. Only PNG, JPEG, GIF and WebP can be viewed.", mediaType), nil
	}
	dataURL := "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(data)
	if !appendToolImage(ctx, dataURL) {
		return "", ErrInvalid
	}
	return fmt.Sprintf("Loaded image %s (%s, %d bytes) for viewing.", input.Path, mediaType, len(data)), nil
}
