package mcpregistry

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"project/internal/credentials"
	"project/internal/mcpclient"
	"project/internal/models"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"
)

type Registry struct {
	DB        *gorm.DB
	MasterKey string
}

var ErrInvalid = errors.New("invalid MCP configuration")

type Form struct {
	Name         string
	Endpoint     string
	Token        string
	AllowedTools string
	Enabled      bool
}

func (r Registry) List() ([]models.MCPServer, error) {
	servers := []models.MCPServer{}
	err := r.DB.Order("created_at").Find(&servers).Error
	for i := range servers {
		servers[i].HasToken = servers[i].Secret != ""
	}
	return servers, err
}

func (r Registry) Save(id string, form Form) error {
	form.Name, form.Endpoint = strings.TrimSpace(form.Name), strings.TrimSpace(form.Endpoint)
	u, err := url.Parse(form.Endpoint)
	if form.Name == "" || len(form.Name) > 100 || len(form.Endpoint) > 2048 || len(form.Token) > 8192 || len(form.AllowedTools) > 4096 || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return ErrInvalid
	}
	var server models.MCPServer
	if id != "" {
		if err := r.DB.First(&server, "id = ?", id).Error; err != nil {
			return err
		}
	} else {
		server.ID = uuid.NewString()
	}
	if server.Endpoint != form.Endpoint {
		server.Secret = ""
	}
	if form.Token != "" {
		server.Secret, err = credentials.Encrypt(r.MasterKey, "openbot-mcp-v1:"+server.ID, form.Token)
		if err != nil {
			return err
		}
	}
	server.Name, server.Endpoint, server.AllowedTools, server.Enabled = form.Name, form.Endpoint, form.AllowedTools, form.Enabled
	if id == "" {
		return r.DB.Create(&server).Error
	}
	return r.DB.Save(&server).Error
}

func (r Registry) Delete(id string) error {
	return r.DB.Where("id = ?", id).Delete(&models.MCPServer{}).Error
}

func (r Registry) Connect(ctx context.Context, server models.MCPServer) (*mcp.ClientSession, error) {
	return r.connect(ctx, server, nil)
}

func (r Registry) connect(ctx context.Context, server models.MCPServer, onStatus func(int)) (*mcp.ClientSession, error) {
	token, err := credentials.Decrypt(r.MasterKey, "openbot-mcp-v1:"+server.ID, server.Secret)
	if err != nil {
		return nil, err
	}
	return mcpclient.ConnectObserved(ctx, server.Endpoint, token, 20*time.Second, false, onStatus)
}

func validateEndpoint(endpoint string) error {
	if endpoint == "" || len(endpoint) > 2048 {
		return ErrInvalid
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return ErrInvalid
	}
	return nil
}

type ToolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (r Registry) listTools(ctx context.Context, endpoint, token string) ([]ToolInfo, error) {
	session, err := mcpclient.Connect(ctx, endpoint, token, 20*time.Second, false)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	result, err := mcpclient.ListTools(ctx, session)
	if err != nil {
		return nil, err
	}
	tools := make([]ToolInfo, 0, len(result))
	for _, tool := range result {
		if tool != nil {
			tools = append(tools, ToolInfo{Name: tool.Name, Description: strings.TrimSpace(tool.Description)})
		}
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	return tools, nil
}

// DiscoverTools connects with an unsaved or saved configuration and lists available tools.
func (r Registry) DiscoverTools(ctx context.Context, id, endpoint, token string) ([]ToolInfo, error) {
	endpoint = strings.TrimSpace(endpoint)
	if len(token) > 8192 || validateEndpoint(endpoint) != nil {
		return nil, ErrInvalid
	}
	if token == "" && id != "" {
		var server models.MCPServer
		if err := r.DB.First(&server, "id = ?", id).Error; err == nil && server.Endpoint == endpoint && server.Secret != "" {
			if decrypted, err := credentials.Decrypt(r.MasterKey, "openbot-mcp-v1:"+server.ID, server.Secret); err == nil {
				token = decrypted
			}
		}
	}
	return r.listTools(ctx, endpoint, token)
}

func (r Registry) Test(ctx context.Context, id string) ([]ToolInfo, error) {
	var server models.MCPServer
	if err := r.DB.First(&server, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return r.DiscoverTools(ctx, server.ID, server.Endpoint, "")
}

type Tool struct {
	Name        string
	Label       string
	Description string
	Schema      any
	server      models.MCPServer
	original    string
	session     *mcp.ClientSession
	lastStatus  *int
}

type Tools struct {
	Items    []Tool
	sessions []*mcp.ClientSession
}

func (t *Tools) Close() {
	for _, session := range t.sessions {
		_ = session.Close()
	}
}

// recordCall counts forwarded tool calls; only an upstream HTTP 200 counts as success.
func (r Registry) recordCall(id string, success bool) {
	column := "failure_count"
	if success {
		column = "success_count"
	}
	_ = r.DB.Model(&models.MCPServer{}).Where("id = ?", id).UpdateColumn(column, gorm.Expr(column+" + 1")).Error
}

func allowedTool(names, name string) bool {
	for _, candidate := range strings.Split(names, ",") {
		if strings.TrimSpace(candidate) == name {
			return true
		}
	}
	return false
}

func (r Registry) Discover(ctx context.Context) (Tools, error) {
	var tools Tools
	var servers []models.MCPServer
	if err := r.DB.Where("enabled = ?", true).Order("created_at").Find(&servers).Error; err != nil {
		return tools, err
	}
	for _, server := range servers {
		if server.AllowedTools == "" {
			continue
		}
		if ctx.Err() != nil {
			tools.Close()
			return Tools{}, ctx.Err()
		}
		lastStatus := new(int)
		session, err := r.connect(ctx, server, func(status int) { *lastStatus = status })
		if err != nil {
			continue
		}
		tools.sessions = append(tools.sessions, session)
		result, err := mcpclient.ListTools(ctx, session)
		if err != nil {
			continue
		}
		for _, tool := range result {
			if tool == nil || !allowedTool(server.AllowedTools, tool.Name) {
				continue
			}
			digest := sha256.Sum256([]byte(server.ID + ":" + tool.Name))
			tools.Items = append(tools.Items, Tool{Name: fmt.Sprintf("mcp_%x", digest[:12]), Label: server.Name + ": " + tool.Name, Description: server.Name + ": " + tool.Name + " — " + tool.Description, Schema: tool.InputSchema, server: server, original: tool.Name, session: session, lastStatus: lastStatus})
			if len(tools.Items) >= 24 {
				return tools, nil
			}
		}
	}
	return tools, nil
}

func (t Tools) Call(ctx context.Context, r Registry, name, arguments string) (string, error) {
	if len(arguments) > 64<<10 {
		return "", ErrInvalid
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(arguments), &args); err != nil || args == nil {
		return "", ErrInvalid
	}
	for _, tool := range t.Items {
		if tool.Name != name {
			continue
		}
		// Recheck authorization so a disabled or revoked service cannot be used in a later turn.
		var server models.MCPServer
		err := r.DB.Where("id = ? AND enabled = ?", tool.server.ID, true).First(&server).Error
		if err != nil || !allowedTool(server.AllowedTools, tool.original) || server.Secret != tool.server.Secret || server.Endpoint != tool.server.Endpoint {
			return "", ErrInvalid
		}
		result, err := tool.session.CallTool(ctx, &mcp.CallToolParams{Name: tool.original, Arguments: args})
		if err != nil {
			r.recordCall(tool.server.ID, false)
			return "", errors.New("MCP call failed")
		}
		r.recordCall(tool.server.ID, tool.lastStatus == nil || *tool.lastStatus == http.StatusOK)
		if result.IsError {
			return "", errors.New("MCP tool reported an error")
		}
		data, err := json.Marshal(result)
		if err != nil {
			return "", err
		}
		if len(data) > 24000 {
			runes := []rune(string(data))
			return string(runes[:min(len(runes), 6000)]) + "…", nil
		}
		return string(data), nil
	}
	return "", ErrInvalid
}
