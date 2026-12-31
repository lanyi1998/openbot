package telegram

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"project/internal/attachments"
	"project/internal/channels"
)

const maxDownload = 20 << 20

type file struct {
	ID   string `json:"file_id"`
	Name string `json:"file_name"`
	Size int64  `json:"file_size"`
	Path string `json:"file_path"`
}

func (m *message) attachment() (*file, string) {
	switch {
	case m.Document != nil:
		return m.Document, "file.bin"
	case m.Video != nil:
		return m.Video, "video.mp4"
	case len(m.Photos) > 0:
		return &m.Photos[len(m.Photos)-1], "image.jpg"
	default:
		return nil, ""
	}
}

func (p *Plugin) attachment(token string, item file, fallback string) channels.Attachment {
	if item.Name == "" {
		item.Name = fallback
	}
	return channels.Attachment{Name: item.Name, Fetch: func(ctx context.Context) ([]byte, error) {
		if item.ID == "" || item.Size > maxDownload {
			return nil, attachments.ErrInvalid
		}
		var meta file
		err := p.call(ctx, token, "getFile", map[string]string{"file_id": item.ID}, &meta)
		if errors.Is(err, errInvalid) {
			return nil, attachments.ErrInvalid
		}
		if err != nil {
			return nil, err
		}
		if meta.Size > maxDownload || meta.Path == "" || path.Clean(meta.Path) != meta.Path || strings.HasPrefix(meta.Path, "/") {
			return nil, attachments.ErrInvalid
		}
		parts := strings.Split(meta.Path, "/")
		for i, part := range parts {
			if part == ".." || part == "." || strings.Contains(part, "\\") {
				return nil, attachments.ErrInvalid
			}
			parts[i] = url.PathEscape(part)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBase+"/file/bot"+token+"/"+strings.Join(parts, "/"), nil)
		if err != nil {
			return nil, errRequest
		}
		res, err := p.client.Do(req)
		if err != nil {
			return nil, errRequest
		}
		defer res.Body.Close()
		if res.StatusCode == 401 {
			return nil, channels.ErrExpired
		}
		if res.StatusCode == 404 || res.ContentLength > maxDownload {
			return nil, attachments.ErrInvalid
		}
		if res.StatusCode != 200 {
			return nil, errRequest
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, maxDownload+1))
		if err != nil {
			return nil, errRequest
		}
		if len(data) > maxDownload {
			return nil, attachments.ErrInvalid
		}
		return data, nil
	}}
}

func (p *Plugin) SendFile(ctx context.Context, state, route, id, name, mime string, data []byte) error {
	s, err := destination(state, route)
	if err != nil {
		return err
	}
	if len(data) > attachments.MaxFileSize {
		return attachments.ErrInvalid
	}
	method, field := "sendDocument", "document"
	switch {
	case (mime == "image/jpeg" || mime == "image/png") && len(data) <= 10<<20:
		method, field = "sendPhoto", "photo"
	case mime == "video/mp4":
		method, field = "sendVideo", "video"
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if err = w.WriteField("chat_id", strconv.FormatInt(s.ChatID, 10)); err != nil {
		return err
	}
	part, err := w.CreateFormFile(field, name)
	if err != nil {
		return err
	}
	if _, err = part.Write(data); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	err = p.request(ctx, s.Token, method, w.FormDataContentType(), &buf, nil)
	// Telegram may reject a photo's dimensions or a video's codec.
	if errors.Is(err, errInvalid) && method != "sendDocument" {
		return p.SendFile(ctx, state, route, id, name, "application/octet-stream", data)
	}
	return err
}
