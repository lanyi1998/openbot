package controllers

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"os"

	"project/internal/attachments"
	"project/internal/bots"
	"project/internal/localfiles"
	"project/internal/models"

	"github.com/gin-gonic/gin"
)

func (ct *Ctx) BotSendAttachments(c *gin.Context) {
	user, id := botRequest(c)
	if _, err := botStore().Bot(user, id); err != nil {
		botResponse(c, nil, err)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, attachments.MaxMessageSize+(1<<20))
	reader, err := c.Request.MultipartReader()
	if err != nil {
		botResponse(c, nil, bots.ErrInvalid)
		return
	}
	files := []models.BotAttachment{}
	committed := false
	defer func() {
		if !committed {
			for _, file := range files {
				_ = ct.Files.Remove(file)
			}
		}
	}()
	var content string
	var seenContent bool
	var total int64
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			uploadError(c, err)
			return
		}
		switch part.FormName() {
		case "content":
			if seenContent || part.FileName() != "" {
				botResponse(c, nil, bots.ErrInvalid)
				return
			}
			seenContent = true
			data, err := io.ReadAll(io.LimitReader(part, (128<<10)+1))
			if err != nil {
				uploadError(c, err)
				return
			}
			if len(data) > 128<<10 {
				botResponse(c, nil, bots.ErrInvalid)
				return
			}
			content = string(data)
		case "files":
			if len(files) >= attachments.MaxFiles || part.FileName() == "" {
				botResponse(c, nil, bots.ErrInvalid)
				return
			}
			file, err := ct.Files.Save(c.Request.Context(), user, id, part.FileName(), part)
			if err != nil {
				uploadError(c, err)
				return
			}
			files = append(files, file)
			total += file.Size
			if total > attachments.MaxMessageSize {
				botResponse(c, nil, localfiles.ErrTooLarge)
				return
			}
		default:
			botResponse(c, nil, bots.ErrInvalid)
			return
		}
		if err := part.Close(); err != nil {
			uploadError(c, err)
			return
		}
	}
	run, err := botStore().EnqueueWithAttachments(user, id, content, files)
	if err == nil {
		committed = true
		if ct.BotScheduler != nil {
			ct.BotScheduler.Wake()
		}
	}
	botResponse(c, run, err)
}

func uploadError(c *gin.Context, err error) {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) || errors.Is(err, localfiles.ErrTooLarge) {
		botResponse(c, nil, localfiles.ErrTooLarge)
		return
	}
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, attachments.ErrInvalid) {
		botResponse(c, nil, bots.ErrInvalid)
		return
	}
	botResponse(c, nil, err)
}

func (ct *Ctx) BotAttachment(c *gin.Context) {
	user, id := botRequest(c)
	item, err := botStore().Attachment(user, id, c.Param("attachmentID"))
	if err != nil {
		botResponse(c, nil, err)
		return
	}
	file, err := ct.Files.Open(item)
	if err != nil {
		if os.IsNotExist(err) {
			c.Status(http.StatusNotFound)
		} else {
			c.Status(http.StatusInternalServerError)
		}
		return
	}
	defer file.Close()
	disposition := "attachment"
	contentType := "application/octet-stream"
	if c.Query("inline") == "1" && attachments.IsImage(item.ContentType) {
		disposition = "inline"
		contentType = item.ContentType
	}
	c.Header("Content-Type", contentType)
	c.Header("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": item.Name}))
	c.Header("Cache-Control", "private, max-age=31536000, immutable")
	c.Header("Vary", "Authorization")
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Writer, c.Request, item.Name, item.CreatedAt, file)
}
