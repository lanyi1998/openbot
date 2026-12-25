package controllers

import (
	"context"
	"net/http"
	"time"

	"project/internal/config"
	"project/internal/database"
	"project/internal/mcpregistry"

	"github.com/gin-gonic/gin"
)

func mcpRegistry() mcpregistry.Registry {
	return mcpregistry.Registry{DB: database.GetDB(), MasterKey: config.GlobalConfig.Jwt.Secret}
}

type adminMCPInput struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Endpoint     string `json:"endpoint"`
	Token        string `json:"token"`
	AllowedTools string `json:"allowedTools"`
	Enabled      bool   `json:"enabled"`
}

func (ct *Ctx) AdminMCPList(c *gin.Context) {
	servers, err := mcpRegistry().List()
	if err != nil {
		adminFail(c, http.StatusInternalServerError, "加载 MCP 服务失败")
		return
	}
	adminJSON(c, servers)
}

func (ct *Ctx) AdminMCPSave(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	var input adminMCPInput
	if err := c.ShouldBindJSON(&input); err != nil {
		adminFail(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	err := mcpRegistry().Save(input.ID, mcpregistry.Form{Name: input.Name, Endpoint: input.Endpoint, Token: input.Token, AllowedTools: input.AllowedTools, Enabled: input.Enabled})
	if err != nil {
		adminFail(c, http.StatusBadRequest, "保存 MCP 服务失败，请检查填写内容")
		return
	}
	adminJSON(c, nil)
}

func (ct *Ctx) AdminMCPTest(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
	var input struct {
		ID string `json:"id"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		adminFail(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	tools, err := mcpRegistry().Test(ctx, input.ID)
	if err != nil {
		adminFail(c, http.StatusBadRequest, "MCP 连接失败")
		return
	}
	if tools == nil {
		tools = []mcpregistry.ToolInfo{}
	}
	adminJSON(c, gin.H{"tools": tools})
}

func (ct *Ctx) AdminMCPDelete(c *gin.Context) {
	if err := mcpRegistry().Delete(c.Param("id")); err != nil {
		adminFail(c, http.StatusInternalServerError, "删除 MCP 服务失败")
		return
	}
	adminJSON(c, nil)
}

func (ct *Ctx) AdminMCPDiscover(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	var input struct {
		ID       string `json:"id"`
		Endpoint string `json:"endpoint"`
		Token    string `json:"token"`
	}
	if err := c.ShouldBindJSON(&input); err != nil {
		adminFail(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 25*time.Second)
	defer cancel()
	tools, err := mcpRegistry().DiscoverTools(ctx, input.ID, input.Endpoint, input.Token)
	if err != nil {
		adminFail(c, http.StatusBadRequest, "MCP 连接失败，请检查地址和 Token")
		return
	}
	if tools == nil {
		tools = []mcpregistry.ToolInfo{}
	}
	adminJSON(c, gin.H{"tools": tools})
}
