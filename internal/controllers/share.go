package controllers

import (
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"project/internal/attachments"
	"project/internal/bots"
	"project/internal/database"
	"project/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type ShareView struct {
	ID         string    `json:"id"`
	Token      string    `json:"token"`
	TargetType string    `json:"targetType"`
	TargetID   string    `json:"targetId"`
	TargetName string    `json:"targetName"`
	CreatedAt  time.Time `json:"createdAt"`
}

type ShareBotView struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Color       string `json:"color"`
	Icon        string `json:"icon"`
}

type ShareMemberView struct {
	BotID       string `json:"botId"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Color       string `json:"color"`
	Icon        string `json:"icon"`
}

type ShareGroupView struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Members     []ShareMemberView `json:"members"`
}

type ShareRunView struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type ShareMetaView struct {
	TargetType  string          `json:"targetType"`
	TargetName  string          `json:"targetName"`
	Description string          `json:"description"`
	CreatedAt   time.Time       `json:"createdAt"`
	Bot         *ShareBotView   `json:"bot,omitempty"`
	Group       *ShareGroupView `json:"group,omitempty"`
	ActiveRun   *ShareRunView   `json:"activeRun,omitempty"`
}

func shareView(share models.ChatShare) ShareView {
	return ShareView{ID: share.ID, Token: share.Token, TargetType: share.TargetType, TargetID: share.TargetID, TargetName: share.TargetName, CreatedAt: share.CreatedAt}
}

func (ct *Ctx) ShareList(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	shares, err := botStore().Shares(c.GetUint64("user_id"))
	if err != nil {
		botResponse(c, nil, err)
		return
	}
	result := make([]ShareView, 0, len(shares))
	for _, share := range shares {
		result = append(result, shareView(share))
	}
	botResponse(c, result, nil)
}

func (ct *Ctx) ShareCreate(c *gin.Context) {
	var input struct {
		TargetType string `json:"targetType"`
		TargetID   string `json:"targetId"`
	}
	if !bindBotJSON(c, &input) {
		return
	}
	share, err := botStore().CreateShare(c.GetUint64("user_id"), input.TargetType, input.TargetID)
	botResponse(c, shareView(share), err)
}

func (ct *Ctx) ShareDelete(c *gin.Context) {
	botResponse(c, nil, botStore().DeleteShare(c.GetUint64("user_id"), c.Param("shareID")))
}

func activeBotRun(user uint64, botID string) *ShareRunView {
	var run models.BotRun
	err := database.GetDB().Where("user_id = ? AND bot_id = ? AND status IN ?", user, botID, []string{bots.Queued, bots.Running}).Order("created_at, id").First(&run).Error
	if err != nil {
		return nil
	}
	return &ShareRunView{ID: run.ID, Status: run.Status}
}

func activeGroupRun(user uint64, groupID string) *ShareRunView {
	var run models.GroupRun
	err := database.GetDB().Where("user_id = ? AND group_id = ? AND status IN ?", user, groupID, []string{bots.Queued, bots.Running}).Order("created_at, id").First(&run).Error
	if err != nil {
		return nil
	}
	return &ShareRunView{ID: run.ID, Status: run.Status}
}

func (ct *Ctx) shareFromToken(c *gin.Context) (models.ChatShare, bool) {
	share, err := botStore().ShareByToken(c.Param("token"))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			botResponse(c, nil, gorm.ErrRecordNotFound)
		} else {
			botResponse(c, nil, err)
		}
		return share, false
	}
	c.Header("Cache-Control", "private, no-store")
	return share, true
}

func (ct *Ctx) ShareGet(c *gin.Context) {
	share, ok := ct.shareFromToken(c)
	if !ok {
		return
	}
	meta := ShareMetaView{TargetType: share.TargetType, TargetName: share.TargetName, CreatedAt: share.CreatedAt}
	switch share.TargetType {
	case models.ShareTargetBot:
		bot, err := botStore().Bot(share.UserID, share.TargetID)
		if err != nil {
			botResponse(c, nil, gorm.ErrRecordNotFound)
			return
		}
		meta.TargetName = bot.Name
		meta.Description = bot.Description
		meta.Bot = &ShareBotView{Name: bot.Name, Description: bot.Description, Color: bot.Color, Icon: bot.Icon}
		meta.ActiveRun = activeBotRun(share.UserID, share.TargetID)
	case models.ShareTargetGroup:
		group, err := botStore().Group(share.UserID, share.TargetID)
		if err != nil {
			botResponse(c, nil, gorm.ErrRecordNotFound)
			return
		}
		meta.TargetName = group.Name
		meta.Description = group.Description
		members := []ShareMemberView{}
		var rows []struct {
			BotID       string
			Name        string
			Description string
			Color       string
			Icon        string
		}
		if err := database.GetDB().Table("group_members AS gm").
			Select("gm.bot_id, b.name, b.description, b.color, b.icon").
			Joins("JOIN bots AS b ON b.id = gm.bot_id AND b.user_id = ?", share.UserID).
			Where("gm.group_id = ? AND b.deleting = ?", share.TargetID, false).
			Order("gm.position, gm.id").Scan(&rows).Error; err != nil {
			botResponse(c, nil, err)
			return
		}
		for _, row := range rows {
			members = append(members, ShareMemberView{BotID: row.BotID, Name: row.Name, Description: row.Description, Color: row.Color, Icon: row.Icon})
		}
		meta.Group = &ShareGroupView{Name: group.Name, Description: group.Description, Members: members}
		meta.ActiveRun = activeGroupRun(share.UserID, share.TargetID)
	default:
		botResponse(c, nil, gorm.ErrRecordNotFound)
		return
	}
	botResponse(c, meta, nil)
}

func (ct *Ctx) ShareMessages(c *gin.Context) {
	share, ok := ct.shareFromToken(c)
	if !ok {
		return
	}
	before, err := strconv.ParseUint(c.DefaultQuery("before", "0"), 10, 64)
	if err != nil {
		botResponse(c, nil, bots.ErrInvalid)
		return
	}
	switch share.TargetType {
	case models.ShareTargetBot:
		messages, err := botStore().Timeline(share.UserID, share.TargetID, before)
		botResponse(c, messages, err)
	case models.ShareTargetGroup:
		messages, err := botStore().SharedGroupMessages(share.UserID, share.TargetID, before)
		botResponse(c, messages, err)
	default:
		botResponse(c, nil, gorm.ErrRecordNotFound)
	}
}

func (ct *Ctx) ShareAttachment(c *gin.Context) {
	share, ok := ct.shareFromToken(c)
	if !ok {
		return
	}
	var (
		file        *os.File
		name        string
		contentType string
		modified    time.Time
		err         error
	)
	switch share.TargetType {
	case models.ShareTargetBot:
		item, lookupErr := botStore().Attachment(share.UserID, share.TargetID, c.Param("attachmentID"))
		if lookupErr != nil {
			botResponse(c, nil, lookupErr)
			return
		}
		name, contentType, modified = item.Name, item.ContentType, item.CreatedAt
		file, err = ct.Files.Open(item)
	case models.ShareTargetGroup:
		item, lookupErr := botStore().GroupAttachment(share.UserID, share.TargetID, c.Param("attachmentID"))
		if lookupErr != nil {
			botResponse(c, nil, lookupErr)
			return
		}
		name, contentType, modified = item.Name, item.ContentType, item.CreatedAt
		file, err = ct.Files.OpenGroup(item)
	default:
		botResponse(c, nil, gorm.ErrRecordNotFound)
		return
	}
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			c.Status(http.StatusNotFound)
		} else {
			c.Status(http.StatusInternalServerError)
		}
		return
	}
	defer file.Close()
	disposition := "attachment"
	serveType := "application/octet-stream"
	if c.Query("inline") == "1" && attachments.IsImage(contentType) {
		disposition = "inline"
		serveType = contentType
	}
	c.Header("Content-Type", serveType)
	c.Header("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": name}))
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Writer, c.Request, name, modified, file)
}

func (ct *Ctx) ShareStream(c *gin.Context) {
	share, ok := ct.shareFromToken(c)
	if !ok {
		return
	}
	if ct.BotScheduler == nil {
		botResponse(c, nil, bots.ErrConflict)
		return
	}
	runID := c.Query("runId")
	if strings.TrimSpace(runID) == "" {
		botResponse(c, nil, bots.ErrInvalid)
		return
	}
	switch share.TargetType {
	case models.ShareTargetBot:
		if _, err := botStore().Run(share.UserID, share.TargetID, runID); err != nil {
			botResponse(c, nil, gorm.ErrRecordNotFound)
			return
		}
		ct.streamSharedBotRun(c, runID)
	case models.ShareTargetGroup:
		if _, err := botStore().GroupRun(share.UserID, share.TargetID, runID); err != nil {
			botResponse(c, nil, gorm.ErrRecordNotFound)
			return
		}
		ct.streamSharedGroupRun(c, runID)
	default:
		botResponse(c, nil, gorm.ErrRecordNotFound)
	}
}

func streamHeaders(c *gin.Context) bool {
	flusher, _ := c.Writer.(http.Flusher)
	flush := func() {
		if flusher != nil {
			flusher.Flush()
		}
	}
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache, no-store")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	if _, err := fmt.Fprint(c.Writer, ": connected\n\n"); err != nil {
		return false
	}
	flush()
	return true
}

func writeSSE(c *gin.Context, payload any) bool {
	data, err := json.Marshal(payload)
	if err != nil {
		return false
	}
	if _, err := fmt.Fprintf(c.Writer, "data: %s\n\n", data); err != nil {
		return false
	}
	if flusher, ok := c.Writer.(http.Flusher); ok {
		flusher.Flush()
	}
	return true
}

func (ct *Ctx) streamSharedBotRun(c *gin.Context, runID string) {
	sub := ct.BotScheduler.Subscribe(runID)
	defer sub.Close()
	if !streamHeaders(c) {
		return
	}
	sent := ""
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		text, done, status := sub.Snapshot()
		if len(text) > len(sent) {
			if !writeSSE(c, map[string]any{"delta": text[len(sent):]}) {
				return
			}
			sent = text
		}
		if done {
			writeSSE(c, map[string]any{"done": true, "status": status})
			return
		}
		select {
		case <-sub.Notify():
		case <-ticker.C:
			if _, err := fmt.Fprint(c.Writer, ": keepalive\n\n"); err != nil {
				return
			}
			if flusher, ok := c.Writer.(http.Flusher); ok {
				flusher.Flush()
			}
		case <-c.Request.Context().Done():
			return
		}
	}
}

func (ct *Ctx) streamSharedGroupRun(c *gin.Context, runID string) {
	sub := ct.BotScheduler.SubscribeGroupRun(runID)
	defer sub.Close()
	if !streamHeaders(c) {
		return
	}
	sent := 0
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		events, done := sub.EventsFrom(sent)
		for _, event := range events {
			if !writeSSE(c, event) {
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
			if flusher, ok := c.Writer.(http.Flusher); ok {
				flusher.Flush()
			}
		case <-c.Request.Context().Done():
			return
		}
	}
}
