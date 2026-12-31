package channels

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"project/internal/attachments"
	"project/internal/bots"
	"project/internal/credentials"
	"project/internal/models"
)

// Network and file I/O must not hold the database lock used for cursor updates.
func (m *Manager) prepare(ctx context.Context, b models.ChannelBinding, events []Message) ([]bots.ChannelInput, func(), error) {
	var saved []models.BotAttachment
	cleanup := func() {
		for _, item := range saved {
			_ = m.files.Remove(item)
		}
	}
	var inputs []bots.ChannelInput
	seen := map[string]bool{}
	for _, event := range events {
		if event.ID == "" || (event.Text == "" && len(event.Files) == 0) {
			continue
		}
		key := digest(b.ID, event.ID)
		if seen[key] {
			continue
		}
		seen[key] = true
		var count int64
		if err := m.db.Model(&models.BotRun{}).Where("channel_event = ?", key).Count(&count).Error; err != nil {
			cleanup()
			return nil, nil, err
		}
		if count > 0 {
			continue
		}
		route, err := credentials.Encrypt(m.key, "route:"+key, event.Route)
		if err != nil {
			cleanup()
			return nil, nil, err
		}
		input := bots.ChannelInput{Event: key, Route: route, Text: event.Text}
		if len([]rune(event.Text)) > 16000 {
			input.Rejected = true
			input.Text = "消息过长，请分段发送。"
		} else if len(event.Files) > attachments.MaxFiles {
			err = attachments.ErrInvalid
		} else {
			input.Files, err = m.saveFiles(ctx, b, event.Files)
		}
		if err != nil {
			if ctx.Err() != nil || !errors.Is(err, attachments.ErrInvalid) {
				cleanup()
				return nil, nil, err
			}
			// Never execute an instruction with a missing or partially downloaded file.
			input.Rejected = true
			input.Text = "附件接收失败，请检查文件名和大小后重新发送。"
		}
		saved = append(saved, input.Files...)
		inputs = append(inputs, input)
	}
	return inputs, cleanup, nil
}

// A missing CDN object must not block later updates on this account.
func downloadFile(ctx context.Context, file Attachment) ([]byte, error) {
	if _, err := attachments.Name(file.Name); file.Name != "" && err != nil {
		return nil, err
	}
	if file.Fetch == nil {
		return nil, attachments.ErrInvalid
	}
	for attempt := 0; attempt < 3; attempt++ {
		data, err := file.Fetch(ctx)
		if err == nil || errors.Is(err, attachments.ErrInvalid) || errors.Is(err, ErrExpired) {
			return data, err
		}
		if retryDelay(err, 0) > 0 {
			return nil, err
		}
		if attempt < 2 && !wait(ctx, time.Second<<attempt) {
			return nil, ctx.Err()
		}
	}
	return nil, attachments.ErrInvalid
}

func (m *Manager) saveFiles(ctx context.Context, b models.ChannelBinding, files []Attachment) ([]models.BotAttachment, error) {
	var items []models.BotAttachment
	var total int64
	for _, file := range files {
		data, err := downloadFile(ctx, file)
		total += int64(len(data))
		if total > attachments.MaxMessageSize || len(data) > attachments.MaxFileSize {
			err = attachments.ErrInvalid
		}
		if err == nil {
			var item models.BotAttachment
			if file.Name == "" {
				file.Name = map[string]string{"image/jpeg": "image.jpg", "image/png": "image.png", "image/webp": "image.webp", "image/gif": "image.gif"}[http.DetectContentType(data)]
				if file.Name == "" {
					file.Name = "attachment.bin"
				}
			}
			item, err = m.files.Save(ctx, b.UserID, b.BotID, file.Name, bytes.NewReader(data))
			if err == nil {
				items = append(items, item)
				continue
			}
		}
		for _, item := range items {
			_ = m.files.Remove(item)
		}
		return nil, err
	}
	return items, nil
}

func (m *Manager) sendReply(ctx context.Context, p Plugin, state, route string, run *models.ChannelDelivery) error {
	files, err := (bots.Store{DB: m.db}).ChannelReplies(*run)
	if err != nil {
		return err
	}
	for i := run.DeliveryPart; i < len(files); i++ {
		item := files[i]
		sender, ok := p.(FileSender)
		if !ok {
			return errors.New("channel does not support attachments")
		}
		f, err := m.files.Open(item)
		if err != nil {
			return err
		}
		if item.Size < 0 || item.Size > attachments.MaxFileSize {
			f.Close()
			return attachments.ErrInvalid
		}
		data := make([]byte, item.Size)
		_, err = io.ReadFull(f, data)
		f.Close()
		if err != nil {
			return err
		}
		sendCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
		err = sender.SendFile(sendCtx, state, route, run.RunID+"-"+item.ID, item.Name, item.ContentType, data)
		cancel()
		if err != nil {
			return err
		}
		if ok, err := m.advance(run); err != nil || !ok {
			return err
		}
	}
	if strings.TrimSpace(run.ChannelReply) == "" {
		return nil
	}
	parts := []string{run.ChannelReply}
	if splitter, ok := p.(TextSplitter); ok {
		parts = splitter.SplitText(run.ChannelReply)
	}
	for i := max(0, run.DeliveryPart-len(files)); i < len(parts); i++ {
		id := run.RunID
		if len(parts) > 1 {
			id += "-" + strconv.Itoa(i)
		}
		sendCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err = p.Send(sendCtx, state, route, id, parts[i])
		cancel()
		if err != nil {
			return err
		}
		if i+1 < len(parts) {
			if ok, err := m.advance(run); err != nil || !ok {
				return err
			}
		}
	}
	return nil
}

// Checkpoint each successful item before attempting the next one.
func (m *Manager) advance(run *models.ChannelDelivery) (bool, error) {
	next := m.db.Model(run).Updates(map[string]any{"delivery_part": run.DeliveryPart + 1, "delivery_attempts": 0, "delivery_at": time.Now().Add(2 * time.Minute)})
	return next.RowsAffected == 1, next.Error
}
