package controllers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"project/internal/attachments"
	"project/internal/bots"
	"project/internal/localfiles"
	"project/internal/models"

	"github.com/gin-gonic/gin"
)

func groupRequest(c *gin.Context) (uint64, string) {
	return c.GetUint64("user_id"), c.Param("groupID")
}

func (ct *Ctx) GroupList(c *gin.Context) {
	groups, err := botStore().GroupList(c.GetUint64("user_id"))
	botResponse(c, groups, err)
}

func (ct *Ctx) GroupCreate(c *gin.Context) {
	var form bots.GroupForm
	if !bindBotJSON(c, &form) {
		return
	}
	group, err := botStore().CreateGroup(c.GetUint64("user_id"), form)
	botResponse(c, group, err)
}

func (ct *Ctx) GroupGet(c *gin.Context) {
	user, id := groupRequest(c)
	group, err := botStore().Group(user, id)
	if err != nil {
		botResponse(c, nil, err)
		return
	}
	list, err := botStore().GroupList(user)
	if err != nil {
		botResponse(c, nil, err)
		return
	}
	for _, item := range list {
		if item.ID == group.ID {
			botResponse(c, item, nil)
			return
		}
	}
	botResponse(c, nil, errors.New("group view unavailable"))
}

func (ct *Ctx) GroupUpdate(c *gin.Context) {
	var form bots.GroupForm
	if !bindBotJSON(c, &form) {
		return
	}
	user, id := groupRequest(c)
	group, err := botStore().UpdateGroup(user, id, form)
	botResponse(c, group, err)
}

func (ct *Ctx) GroupDelete(c *gin.Context) {
	user, id := groupRequest(c)
	if ct.BotScheduler != nil {
		botResponse(c, nil, ct.BotScheduler.DeleteGroup(user, id))
		return
	}
	botResponse(c, nil, botStore().DeleteGroup(user, id))
}

func (ct *Ctx) GroupRoutines(c *gin.Context) {
	user, id := groupRequest(c)
	list, err := botStore().GroupRoutines(user, id)
	botResponse(c, list, err)
}

func (ct *Ctx) GroupSaveRoutine(c *gin.Context) {
	var input bots.RoutineForm
	if !bindBotJSON(c, &input) {
		return
	}
	user, id := groupRequest(c)
	routine, err := botStore().SaveGroupRoutine(user, id, c.Param("routineID"), input)
	if err == nil && ct.BotScheduler != nil {
		ct.BotScheduler.Wake()
	}
	botResponse(c, routine, err)
}

func (ct *Ctx) GroupDeleteRoutine(c *gin.Context) {
	user, id := groupRequest(c)
	botResponse(c, nil, botStore().DeleteGroupRoutine(user, id, c.Param("routineID")))
}

func (ct *Ctx) GroupMessages(c *gin.Context) {
	user, id := groupRequest(c)
	before, err := strconv.ParseUint(c.DefaultQuery("before", "0"), 10, 64)
	if err != nil {
		botResponse(c, nil, bots.ErrInvalid)
		return
	}
	messages, err := botStore().GroupMessages(user, id, before)
	botResponse(c, messages, err)
}

func (ct *Ctx) GroupSend(c *gin.Context) {
	if strings.HasPrefix(strings.ToLower(c.GetHeader("Content-Type")), "multipart/form-data") {
		ct.GroupSendAttachments(c)
		return
	}
	var input struct {
		Content string `json:"content"`
	}
	if !bindBotJSON(c, &input) {
		return
	}
	user, id := groupRequest(c)
	result, err := botStore().EnqueueGroupMessage(user, id, input.Content)
	if err == nil && ct.BotScheduler != nil {
		ct.BotScheduler.Wake()
	}
	botResponse(c, result, err)
}

func (ct *Ctx) GroupSendAttachments(c *gin.Context) {
	user, id := groupRequest(c)
	if _, err := botStore().Group(user, id); err != nil {
		botResponse(c, nil, err)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, attachments.MaxMessageSize+(1<<20))
	reader, err := c.Request.MultipartReader()
	if err != nil {
		botResponse(c, nil, bots.ErrInvalid)
		return
	}
	files := []models.GroupAttachment{}
	committed := false
	defer func() {
		if !committed {
			for _, file := range files {
				_ = ct.Files.RemoveGroup(file)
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
			file, err := ct.Files.SaveGroup(c.Request.Context(), user, id, part.FileName(), part)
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
	result, err := botStore().EnqueueGroupMessageWithAttachments(user, id, content, files)
	if err == nil {
		committed = true
		if ct.BotScheduler != nil {
			ct.BotScheduler.Wake()
		}
	}
	botResponse(c, result, err)
}

func (ct *Ctx) GroupAttachment(c *gin.Context) {
	user, id := groupRequest(c)
	item, err := botStore().GroupAttachment(user, id, c.Param("attachmentID"))
	if err != nil {
		botResponse(c, nil, err)
		return
	}
	file, err := ct.Files.OpenGroup(item)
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

func (ct *Ctx) GroupRuns(c *gin.Context) {
	user, id := groupRequest(c)
	runs, err := botStore().GroupRuns(user, id)
	botResponse(c, runs, err)
}

func (ct *Ctx) GroupCancel(c *gin.Context) {
	user, id := groupRequest(c)
	if ct.BotScheduler == nil {
		botResponse(c, nil, bots.ErrConflict)
		return
	}
	botResponse(c, nil, ct.BotScheduler.CancelGroup(user, id, c.Param("runID")))
}

func (ct *Ctx) GroupRunStream(c *gin.Context) {
	if ct.BotScheduler == nil {
		botResponse(c, nil, bots.ErrConflict)
		return
	}
	user, id := groupRequest(c)
	runID := c.Param("runID")
	sub := ct.BotScheduler.SubscribeGroupRun(runID)
	defer sub.Close()
	run, err := botStore().GroupRun(user, id, runID)
	if err != nil {
		botResponse(c, nil, err)
		return
	}
	flusher, _ := c.Writer.(http.Flusher)
	flush := func() {
		if flusher != nil {
			flusher.Flush()
		}
	}
	write := func(event bots.GroupStreamEvent) bool {
		data, marshalErr := json.Marshal(event)
		if marshalErr != nil {
			return false
		}
		if _, writeErr := fmt.Fprintf(c.Writer, "data: %s\n\n", data); writeErr != nil {
			return false
		}
		flush()
		return true
	}
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache, no-store")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	if _, err := fmt.Fprint(c.Writer, ": connected\n\n"); err != nil {
		return
	}
	flush()
	if run.Status == bots.Completed || run.Status == bots.Failed || run.Status == bots.Cancelled {
		write(bots.GroupStreamEvent{Type: "run_end", Status: run.Status, Error: run.Error})
		return
	}
	sent := 0
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		events, done := sub.EventsFrom(sent)
		for _, event := range events {
			if !write(event) {
				return
			}
			sent++
		}
		if done {
			return
		}
		select {
		case <-sub.Notify():
		case <-ticker.C:
			if _, err := fmt.Fprint(c.Writer, ": keepalive\n\n"); err != nil {
				return
			}
			flush()
		case <-c.Request.Context().Done():
			return
		}
	}
}

func (ct *Ctx) ExecuteGroupTurn(c *gin.Context) {
	token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok || token == "" || ct.BotScheduler == nil {
		c.Status(http.StatusUnauthorized)
		return
	}
	var input struct {
		Skills []string `json:"skills"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 48<<10)
	if err := json.NewDecoder(c.Request.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		c.Status(http.StatusBadRequest)
		return
	}
	err := ct.BotScheduler.ExecuteGroupTurn(c.Request.Context(), c.Param("turnID"), token, input.Skills)
	switch {
	case errors.Is(err, bots.ErrUnauthorized):
		c.Status(http.StatusUnauthorized)
	case err != nil:
		c.Status(http.StatusConflict)
	default:
		c.Status(http.StatusNoContent)
	}
}

func (ct *Ctx) GroupDAV(c *gin.Context) {
	if ct.BotScheduler == nil {
		c.Status(http.StatusUnauthorized)
		return
	}
	ct.BotScheduler.ServeGroupDAV(c.Writer, c.Request, c.Param("turnID"), c.Param("filepath"))
}
