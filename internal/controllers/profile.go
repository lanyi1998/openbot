package controllers

import (
	"context"
	"errors"
	"strings"
	"time"

	"project/internal/bots"
	"project/internal/database"
	"project/internal/llm"
	"project/internal/models"
	"project/internal/repositories"

	"github.com/gin-gonic/gin"
)

type ProfileView struct {
	Name     string            `json:"name"`
	Username string            `json:"username"`
	Email    string            `json:"email"`
	LLMs     []llm.UserLLMView `json:"llms"`
}

type profileInput struct {
	Name string             `json:"name"`
	LLMs []llm.UserLLMInput `json:"llms"`
}

func (ct *Ctx) profileResponse(user *models.User) (ProfileView, error) {
	llms, err := llmClient().ProfileLLMs(user.ID)
	if err != nil {
		return ProfileView{}, err
	}
	name := strings.TrimSpace(user.Nickname)
	if name == "" {
		name = strings.TrimSpace(user.Username)
	}
	if name == "" {
		name = user.Email
	}
	return ProfileView{Name: name, Username: user.Username, Email: user.Email, LLMs: llms}, nil
}

func (ct *Ctx) Profile(c *gin.Context) {
	user, err := repositories.NewUserRepository().GetByID(uint(c.GetUint64("user_id")))
	if err != nil {
		botResponse(c, nil, err)
		return
	}
	view, err := ct.profileResponse(user)
	botResponse(c, view, err)
}

func (ct *Ctx) SaveProfile(c *gin.Context) {
	var input profileInput
	if !bindBotJSON(c, &input) {
		return
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len([]rune(name)) > 50 {
		botResponse(c, nil, bots.ErrInvalid)
		return
	}
	userID := c.GetUint64("user_id")
	user, err := repositories.NewUserRepository().GetByID(uint(userID))
	if err != nil {
		botResponse(c, nil, err)
		return
	}
	if _, err := llmClient().SaveProfileLLMs(user.ID, input.LLMs); err != nil {
		botResponse(c, nil, err)
		return
	}
	if err := database.GetDB().Model(&models.User{}).Where("id = ?", user.ID).Update("nickname", name).Error; err != nil {
		botResponse(c, nil, err)
		return
	}
	user.Nickname = name
	view, err := ct.profileResponse(user)
	botResponse(c, view, err)
}

func llmTestErrorText(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, llm.ErrSettings) {
		return "configuration is incomplete or API key is missing"
	}
	text := err.Error()
	switch {
	case strings.Contains(text, "HTTP 401"), strings.Contains(text, "HTTP 403"):
		return "API key was rejected by the model service"
	case strings.Contains(text, "timed out"):
		return "model service timed out"
	case strings.Contains(text, "DNS lookup failed"):
		return "model endpoint host could not be resolved"
	case strings.Contains(text, "refused the connection"):
		return "model endpoint refused the connection"
	case strings.Contains(text, "model settings are missing"), strings.Contains(text, "not configured"), strings.Contains(text, "model settings are unavailable"):
		return "LLM 网关尚未配置可用的默认模型"
	case strings.Contains(text, "empty response"):
		return "模型返回了空响应"
	case strings.Contains(text, "HTTP 429"):
		return "模型服务请求过于频繁，请稍后重试"
	case strings.Contains(text, "HTTP 5"):
		return "模型服务暂时不可用，请稍后重试"
	}
	if len([]rune(text)) > 240 {
		text = string([]rune(text)[:240]) + "…"
	}
	return text
}

func (ct *Ctx) TestProfileLLM(c *gin.Context) {
	var input llm.UserLLMInput
	if !bindBotJSON(c, &input) {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	err := llmClient().TestUserLLM(ctx, c.GetUint64("user_id"), input)
	if err != nil {
		botResponse(c, gin.H{"ok": false, "message": "连接测试失败：" + llmTestErrorText(err)}, nil)
		return
	}
	botResponse(c, gin.H{"ok": true, "message": "连接测试成功"}, nil)
}

func (ct *Ctx) FetchProfileLLMModels(c *gin.Context) {
	var input llm.UserLLMInput
	if !bindBotJSON(c, &input) {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	models, err := llmClient().FetchUserLLMModels(ctx, c.GetUint64("user_id"), input)
	if err != nil {
		botResponse(c, gin.H{"models": []string{}, "ok": false, "message": "获取模型列表失败：" + llmTestErrorText(err)}, nil)
		return
	}
	botResponse(c, gin.H{"models": models, "ok": true}, nil)
}

func (ct *Ctx) ClearWorkspace(c *gin.Context) {
	if ct.BotScheduler == nil {
		botResponse(c, nil, bots.ErrConflict)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()
	botResponse(c, nil, ct.BotScheduler.ClearWorkspace(ctx, c.GetUint64("user_id")))
}
