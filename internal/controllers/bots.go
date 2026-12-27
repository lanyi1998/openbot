package controllers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"project/internal/attachments"
	"project/internal/bots"
	"project/internal/database"
	"project/internal/llm"
	"project/internal/localfiles"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func botStore() bots.Store { return bots.Store{DB: database.GetDB()} }

func botRequest(c *gin.Context) (uint64, string) {
	return c.GetUint64("user_id"), c.Param("botID")
}

func botResponse(c *gin.Context, data any, err error) {
	status, message := http.StatusOK, ResponseSuccess
	switch {
	case errors.Is(err, localfiles.ErrTooLarge):
		status, message = http.StatusRequestEntityTooLarge, "Attachment too large"
	case errors.Is(err, bots.ErrInvalid), errors.Is(err, attachments.ErrInvalid), errors.Is(err, llm.ErrSettings):
		status, message = http.StatusBadRequest, "Invalid input"
	case errors.Is(err, gorm.ErrRecordNotFound):
		status, message = http.StatusNotFound, "Resource not found"
	case errors.Is(err, bots.ErrDuplicate):
		status, message = http.StatusConflict, "Name already exists"
	case errors.Is(err, bots.ErrConflict):
		status, message = http.StatusConflict, "Resource is busy"
	case err != nil:
		status, message = http.StatusInternalServerError, "Request failed"
	}
	if err != nil {
		data = nil
	}
	c.JSON(status, Response{Code: status, Msg: message, Data: data})
}

func bindBotJSON(c *gin.Context, dest any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10)
	if err := c.ShouldBindJSON(dest); err != nil {
		botResponse(c, nil, bots.ErrInvalid)
		return false
	}
	return true
}

func (ct *Ctx) BotList(c *gin.Context) {
	list, err := botStore().List(c.GetUint64("user_id"))
	botResponse(c, list, err)
}

func (ct *Ctx) BotCreate(c *gin.Context) {
	var form bots.BotForm
	if !bindBotJSON(c, &form) {
		return
	}
	bot, err := botStore().Create(c.GetUint64("user_id"), form)
	botResponse(c, bot, err)
}

func (ct *Ctx) BotGet(c *gin.Context) {
	user, id := botRequest(c)
	bot, err := botStore().Bot(user, id)
	botResponse(c, bot, err)
}

func (ct *Ctx) BotUpdate(c *gin.Context) {
	var form bots.BotForm
	if !bindBotJSON(c, &form) {
		return
	}
	user, id := botRequest(c)
	bot, err := botStore().Update(user, id, form)
	botResponse(c, bot, err)
}

func (ct *Ctx) BotDelete(c *gin.Context) {
	user, id := botRequest(c)
	if ct.BotScheduler == nil {
		botResponse(c, nil, bots.ErrConflict)
		return
	}
	botResponse(c, nil, ct.BotScheduler.Delete(user, id))
}

func (ct *Ctx) BotTimeline(c *gin.Context) {
	user, id := botRequest(c)
	before, err := strconv.ParseUint(c.DefaultQuery("before", "0"), 10, 64)
	if err != nil {
		botResponse(c, nil, bots.ErrInvalid)
		return
	}
	messages, err := botStore().Timeline(user, id, before)
	botResponse(c, messages, err)
}

func (ct *Ctx) BotSend(c *gin.Context) {
	if strings.HasPrefix(strings.ToLower(c.GetHeader("Content-Type")), "multipart/form-data") {
		ct.BotSendAttachments(c)
		return
	}
	var input struct {
		Content string `json:"content"`
	}
	if !bindBotJSON(c, &input) {
		return
	}
	user, id := botRequest(c)
	run, err := botStore().Enqueue(user, id, input.Content)
	if err == nil && ct.BotScheduler != nil {
		ct.BotScheduler.Wake()
	}
	botResponse(c, run, err)
}

func (ct *Ctx) BotResendMessage(c *gin.Context) {
	var input struct {
		Content string `json:"content"`
	}
	if !bindBotJSON(c, &input) {
		return
	}
	user, id := botRequest(c)
	messageID, err := strconv.ParseUint(c.Param("messageID"), 10, 64)
	if err != nil || messageID == 0 {
		botResponse(c, nil, bots.ErrInvalid)
		return
	}
	run, removed, err := botStore().EditAndResend(user, id, messageID, input.Content)
	if err == nil {
		for _, item := range removed {
			if removeErr := ct.Files.Remove(item); removeErr != nil {
				log.Printf("OpenBot attachment cleanup failed: %s", removeErr)
			}
		}
		if ct.BotScheduler != nil {
			ct.BotScheduler.Wake()
		}
	}
	botResponse(c, run, err)
}

func (ct *Ctx) BotRuns(c *gin.Context) {
	user, id := botRequest(c)
	runs, err := botStore().Runs(user, id)
	botResponse(c, runs, err)
}

func (ct *Ctx) BotRun(c *gin.Context) {
	user, id := botRequest(c)
	run, err := botStore().Run(user, id, c.Param("runID"))
	botResponse(c, run, err)
}

func (ct *Ctx) BotRunStream(c *gin.Context) {
	if ct.BotScheduler == nil {
		botResponse(c, nil, bots.ErrConflict)
		return
	}
	user, id := botRequest(c)
	runID := c.Param("runID")
	// Subscribe before checking persisted status so a run that finishes mid-handshake still resolves.
	sub := ct.BotScheduler.Subscribe(runID)
	defer sub.Close()
	run, err := botStore().Run(user, id, runID)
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
	write := func(payload any) bool {
		data, marshalErr := json.Marshal(payload)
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
		write(map[string]any{"done": true, "status": run.Status})
		return
	}
	sent := []bots.ReplySegment{}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		segments, done, status := sub.SnapshotSegments()
		for index, segment := range segments {
			previous := ""
			if index < len(sent) {
				previous = sent[index].Content
			}
			if len(segment.Content) <= len(previous) {
				continue
			}
			event := map[string]any{"delta": segment.Content[len(previous):], "segment": index}
			if !segment.CreatedAt.IsZero() {
				event["createdAt"] = segment.CreatedAt.UnixMilli()
			}
			if index >= len(sent) {
				event["reset"] = true
			}
			if !write(event) {
				return
			}
		}
		sent = segments
		if done {
			write(map[string]any{"done": true, "status": status})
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

func (ct *Ctx) BotCancel(c *gin.Context) {
	user, id := botRequest(c)
	if ct.BotScheduler == nil {
		botResponse(c, nil, bots.ErrConflict)
		return
	}
	botResponse(c, nil, ct.BotScheduler.Cancel(user, id, c.Param("runID")))
}

func (ct *Ctx) BotMemories(c *gin.Context) {
	user, id := botRequest(c)
	memories, err := botStore().Memories(user, id)
	botResponse(c, memories, err)
}

func (ct *Ctx) BotRemember(c *gin.Context) {
	var input struct {
		Topic   string `json:"topic"`
		Content string `json:"content"`
	}
	if !bindBotJSON(c, &input) {
		return
	}
	user, id := botRequest(c)
	botResponse(c, nil, botStore().Remember(user, id, input.Topic, input.Content))
}

func (ct *Ctx) BotForget(c *gin.Context) {
	user, id := botRequest(c)
	botResponse(c, nil, botStore().Forget(user, id, c.Param("memoryID")))
}

func (ct *Ctx) BotRoutines(c *gin.Context) {
	user, id := botRequest(c)
	routines, err := botStore().Routines(user, id)
	botResponse(c, routines, err)
}

func (ct *Ctx) BotSaveRoutine(c *gin.Context) {
	var input bots.RoutineForm
	if !bindBotJSON(c, &input) {
		return
	}
	user, id := botRequest(c)
	routine, err := botStore().SaveRoutine(user, id, c.Param("routineID"), input)
	if err == nil && ct.BotScheduler != nil {
		ct.BotScheduler.Wake()
	}
	botResponse(c, routine, err)
}

func (ct *Ctx) BotDeleteRoutine(c *gin.Context) {
	user, id := botRequest(c)
	botResponse(c, nil, botStore().DeleteRoutine(user, id, c.Param("routineID")))
}

func (ct *Ctx) ExecuteBotRun(c *gin.Context) {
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
	err := ct.BotScheduler.Execute(c.Request.Context(), c.Param("runID"), token, input.Skills)
	switch {
	case errors.Is(err, bots.ErrUnauthorized):
		c.Status(http.StatusUnauthorized)
	case err != nil:
		c.Status(http.StatusConflict)
	default:
		c.Status(http.StatusNoContent)
	}
}

func (ct *Ctx) BotRunTools(c *gin.Context) {
	user, id := botRequest(c)
	events, err := botStore().ToolEvents(user, id, c.Param("runID"))
	botResponse(c, events, err)
}

func (ct *Ctx) BotMCP(c *gin.Context) {
	if ct.BotScheduler == nil {
		c.Status(http.StatusUnauthorized)
		return
	}
	ct.BotScheduler.ServeMCP(c.Writer, c.Request)
}
