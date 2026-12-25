package controllers

import (
	"context"
	"errors"
	"log"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"project/internal/bots"
	"project/internal/database"
	"project/internal/models"
	"project/internal/repositories"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const adminPageSize = 10

var usernamePattern = regexp.MustCompile("^[A-Za-z0-9_.-]{1,50}$")

type adminBotRow struct {
	UserID       uint64 `json:"-"`
	BotID        string `json:"botId"`
	Name         string `json:"name"`
	Deleting     bool   `json:"deleting"`
	Deleted      bool   `json:"deleted,omitempty"`
	DeletedCount int    `json:"deletedCount,omitempty"`
	Queued       int64  `json:"queued"`
	Running      int64  `json:"running"`
	TotalRuns    int64  `json:"totalRuns"`
	InputTokens  int64  `json:"inputTokens"`
	OutputTokens int64  `json:"outputTokens"`
}

type adminUserRow struct {
	ID           uint64        `json:"id"`
	Username     string        `json:"username"`
	Email        string        `json:"email"`
	Nickname     string        `json:"nickname"`
	IsDelete     bool          `json:"isDelete"`
	CreatedAt    time.Time     `json:"createdAt"`
	Bots         []adminBotRow `json:"bots"`
	BotCount     int           `json:"botCount"`
	Queued       int64         `json:"queued"`
	Running      int64         `json:"running"`
	TotalRuns    int64         `json:"totalRuns"`
	InputTokens  int64         `json:"inputTokens"`
	OutputTokens int64         `json:"outputTokens"`
}

func adminUserRows(users []models.User) ([]adminUserRow, error) {
	rows := make([]adminUserRow, len(users))
	if len(users) == 0 {
		return rows, nil
	}
	userIDs := make([]uint64, len(users))
	indexByID := make(map[uint64]int, len(users))
	for i, user := range users {
		rows[i] = adminUserRow{
			ID: user.ID, Username: user.Username, Email: user.Email, Nickname: user.Nickname,
			IsDelete: user.IsDelete, CreatedAt: user.CreatedAt,
			Bots: []adminBotRow{},
		}
		userIDs[i] = user.ID
		indexByID[user.ID] = i
	}
	botRows, err := adminBotRows(userIDs)
	if err != nil {
		return nil, err
	}
	for _, bot := range botRows {
		index, ok := indexByID[bot.UserID]
		if !ok {
			continue
		}
		row := &rows[index]
		row.Bots = append(row.Bots, bot)
		row.BotCount++
		row.Queued += bot.Queued
		row.Running += bot.Running
		row.TotalRuns += bot.TotalRuns
		row.InputTokens += bot.InputTokens
		row.OutputTokens += bot.OutputTokens
	}
	var deleted []models.DeletedBotUsage
	if err := database.GetDB().Where("user_id IN ?", userIDs).Find(&deleted).Error; err != nil {
		return nil, err
	}
	type deletedSummary struct {
		count        int
		totalRuns    int64
		inputTokens  int64
		outputTokens int64
	}
	summaries := make(map[uint64]*deletedSummary)
	for _, item := range deleted {
		summary := summaries[item.UserID]
		if summary == nil {
			summary = &deletedSummary{}
			summaries[item.UserID] = summary
		}
		summary.count++
		summary.totalRuns += item.TotalRuns
		summary.inputTokens += item.InputTokens
		summary.outputTokens += item.OutputTokens
	}
	for userID, summary := range summaries {
		index, ok := indexByID[userID]
		if !ok || summary.count == 0 {
			continue
		}
		row := &rows[index]
		row.Bots = append(row.Bots, adminBotRow{
			Name: "已删除的bot", Deleted: true, DeletedCount: summary.count,
			TotalRuns: summary.totalRuns, InputTokens: summary.inputTokens, OutputTokens: summary.outputTokens,
		})
		row.BotCount += summary.count
		row.TotalRuns += summary.totalRuns
		row.InputTokens += summary.inputTokens
		row.OutputTokens += summary.outputTokens
	}
	return rows, nil
}

func adminBotRows(userIDs []uint64) ([]adminBotRow, error) {
	var rows []adminBotRow
	err := database.GetDB().Table("bots AS b").
		Select(`b.user_id, b.id AS bot_id, b.name, b.deleting,
			COUNT(r.id) AS total_runs,
			SUM(CASE WHEN r.status = 'queued' THEN 1 ELSE 0 END) AS queued,
			SUM(CASE WHEN r.status = 'running' THEN 1 ELSE 0 END) AS running,
			COALESCE(SUM(r.input_tokens),0) AS input_tokens,
			COALESCE(SUM(r.output_tokens),0) AS output_tokens`).
		Joins("LEFT JOIN bot_runs AS r ON r.bot_id = b.id AND r.user_id = b.user_id").
		Where("b.user_id IN ?", userIDs).
		Group("b.user_id, b.id, b.name, b.deleting").Order("b.user_id, b.id").Scan(&rows).Error
	return rows, err
}

func (ct *Ctx) AdminUsers(c *gin.Context) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 || page > math.MaxInt/adminPageSize {
		adminFail(c, http.StatusBadRequest, "页码无效")
		return
	}
	users, total, err := repositories.NewUserRepository().List((page-1)*adminPageSize, adminPageSize)
	if err != nil {
		adminFail(c, http.StatusInternalServerError, "加载用户记录失败，请重试")
		return
	}
	pages := int((total + adminPageSize - 1) / adminPageSize)
	if pages < 1 {
		pages = 1
	}
	if page > pages {
		adminFail(c, http.StatusNotFound, "页码超出范围")
		return
	}
	rows, err := adminUserRows(users)
	if err != nil {
		adminFail(c, http.StatusInternalServerError, "加载用户用量失败，请重试")
		return
	}
	adminJSON(c, gin.H{"users": rows, "total": total, "page": page, "pages": pages})
}

func (ct *Ctx) AdminUserDetail(c *gin.Context) {
	user, ok := adminFindUser(c)
	if !ok {
		return
	}
	rows, err := adminUserRows([]models.User{*user})
	if err != nil {
		adminFail(c, http.StatusInternalServerError, "加载用户用量失败，请重试")
		return
	}
	adminJSON(c, rows[0])
}

func adminFindUser(c *gin.Context) (*models.User, bool) {
	id, err := strconv.ParseUint(c.Param("userID"), 10, 64)
	if err != nil || id == 0 {
		adminFail(c, http.StatusNotFound, "用户不存在")
		return nil, false
	}
	user, err := repositories.NewUserRepository().GetByID(uint(id))
	if err != nil {
		adminFail(c, http.StatusNotFound, "用户不存在")
		return nil, false
	}
	return user, true
}

func (ct *Ctx) AdminCreateUser(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	var request struct {
		Username string `json:"username"`
		Nickname string `json:"nickname"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		adminFail(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	username, nickname := strings.TrimSpace(request.Username), strings.TrimSpace(request.Nickname)
	password := request.Password
	if !usernamePattern.MatchString(username) || len(password) < 8 || len(password) > 72 || len([]rune(nickname)) > 50 {
		adminFail(c, http.StatusBadRequest, "用户名格式不正确，或密码长度需为 8–72 字节")
		return
	}
	repo := repositories.NewUserRepository()
	_, err := repo.GetByUsername(username)
	if err == nil {
		adminFail(c, http.StatusConflict, "用户名已存在")
		return
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		adminFail(c, http.StatusInternalServerError, "创建用户失败")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		adminFail(c, http.StatusInternalServerError, "创建用户失败")
		return
	}
	user := &models.User{Username: username, Email: username + "@openbot.invalid", Nickname: nickname, Password: string(hash)}
	if err := repo.Create(user); err != nil {
		adminFail(c, http.StatusInternalServerError, "创建用户失败")
		return
	}
	adminJSON(c, gin.H{"id": user.ID, "username": user.Username})
}

func (ct *Ctx) AdminDeleteUser(c *gin.Context) {
	user, ok := adminFindUser(c)
	if !ok {
		return
	}
	if ct.BotScheduler == nil {
		adminFail(c, http.StatusInternalServerError, "无法删除用户，请稍后重试")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()
	if err := ct.BotScheduler.DeleteUser(ctx, user.ID); err != nil {
		log.Printf("OpenBot user %d deletion failed: %s", user.ID, describeCleanupError(err))
		adminFail(c, http.StatusInternalServerError, "无法彻底删除用户，请重试")
		return
	}
	adminJSON(c, nil)
}

func describeCleanupError(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if len(text) > 200 {
		text = text[:200]
	}
	return text
}

func (ct *Ctx) AdminOverview(c *gin.Context) {
	repo := repositories.NewUserRepository()
	total, err := repo.Count()
	if err != nil {
		adminFail(c, http.StatusInternalServerError, "加载用户统计失败")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	runningBots, err := ct.runningBotCount(ctx)
	cancel()
	if err != nil {
		runningBots = 0
	}
	adminJSON(c, gin.H{"totalUsers": total, "runningBots": runningBots})
}

func (ct *Ctx) runningBotCount(ctx context.Context) (int, error) {
	if ct.BotScheduler != nil {
		if runtime, ok := ct.BotScheduler.Runtime.(interface {
			RunningBotCount(context.Context) (int, error)
		}); ok {
			return runtime.RunningBotCount(ctx)
		}
	}
	var count int64
	if err := database.GetDB().Model(&models.BotRun{}).Where("status = ?", bots.Running).Count(&count).Error; err != nil {
		return 0, err
	}
	return int(count), nil
}

func (ct *Ctx) AdminUpdateUser(c *gin.Context) {
	user, ok := adminFindUser(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	var request struct {
		Username string `json:"username"`
		Nickname string `json:"nickname"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		adminFail(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	username, nickname, password := strings.TrimSpace(request.Username), strings.TrimSpace(request.Nickname), request.Password
	if !usernamePattern.MatchString(username) || len([]rune(nickname)) > 50 || (password != "" && (len(password) < 8 || len(password) > 72)) {
		adminFail(c, http.StatusBadRequest, "用户名格式不正确，或密码长度需为 8–72 字节")
		return
	}
	repo := repositories.NewUserRepository()
	if username != user.Username {
		existing, err := repo.GetByUsername(username)
		if err == nil && existing.ID != user.ID {
			adminFail(c, http.StatusConflict, "用户名已存在")
			return
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			adminFail(c, http.StatusInternalServerError, "更新用户失败")
			return
		}
	}
	updates := map[string]any{"username": username, "nickname": nickname}
	if password != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			adminFail(c, http.StatusInternalServerError, "更新用户失败")
			return
		}
		updates["password"] = string(hash)
	}
	if err := database.GetDB().Model(&models.User{}).Where("id = ?", user.ID).Updates(updates).Error; err != nil {
		adminFail(c, http.StatusInternalServerError, "更新用户失败")
		return
	}
	adminJSON(c, gin.H{"id": user.ID, "username": username, "nickname": nickname})
}
