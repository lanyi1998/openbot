package controllers

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"project/internal/config"
	"project/internal/database"
	"project/internal/llm"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func llmClient() llm.Client { return llm.Client{DB: database.GetDB(), Config: config.GlobalConfig} }

func (ct *Ctx) AdminLLMList(c *gin.Context) {
	models, err := llmClient().GatewayModels()
	if err != nil {
		adminFail(c, http.StatusInternalServerError, "加载 LLM 网关模型失败")
		return
	}
	if models == nil {
		models = []llm.GatewayModelView{}
	}
	adminJSON(c, models)
}

func (ct *Ctx) AdminLLMSave(c *gin.Context) {
	var id uint
	if value := c.Param("id"); value != "" {
		parsed, err := strconv.ParseUint(value, 10, 64)
		if err != nil || parsed == 0 {
			adminFail(c, http.StatusBadRequest, "模型 ID 无效")
			return
		}
		id = uint(parsed)
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	var input llm.GatewayModelInput
	if err := c.ShouldBindJSON(&input); err != nil {
		adminFail(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	view, err := llmClient().SaveGatewayModel(id, input)
	if errors.Is(err, llm.ErrSettings) {
		adminFail(c, http.StatusBadRequest, "保存失败，请检查模型配置")
		return
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		adminFail(c, http.StatusNotFound, "模型不存在")
		return
	}
	if err != nil {
		adminFail(c, http.StatusInternalServerError, "保存模型失败")
		return
	}
	adminJSON(c, view)
}

func (ct *Ctx) AdminLLMDelete(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		adminFail(c, http.StatusBadRequest, "模型 ID 无效")
		return
	}
	err = llmClient().DeleteGatewayModel(uint(id))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		adminFail(c, http.StatusNotFound, "模型不存在")
		return
	}
	if err != nil {
		adminFail(c, http.StatusInternalServerError, "删除模型失败")
		return
	}
	adminJSON(c, nil)
}

func (ct *Ctx) AdminLLMTest(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	var payload struct {
		ID uint `json:"id"`
		llm.GatewayModelInput
	}
	if err := c.ShouldBindJSON(&payload); err != nil {
		adminFail(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	if err := llmClient().TestGatewayModel(ctx, payload.ID, payload.GatewayModelInput); err != nil {
		adminFail(c, http.StatusBadRequest, "连接测试失败："+llmTestErrorText(err))
		return
	}
	adminJSON(c, gin.H{"ok": true, "message": "连接测试成功。"})
}

func (ct *Ctx) AdminLLMFetchModels(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	var payload struct {
		ID uint `json:"id"`
		llm.GatewayModelInput
	}
	if err := c.ShouldBindJSON(&payload); err != nil {
		adminFail(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	models, err := llmClient().FetchGatewayModels(ctx, payload.ID, payload.GatewayModelInput)
	if err != nil {
		adminFail(c, http.StatusBadRequest, "获取模型列表失败："+llmTestErrorText(err))
		return
	}
	adminJSON(c, gin.H{"models": models})
}
