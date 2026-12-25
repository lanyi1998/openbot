package bots

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"

	"project/internal/llm"
	"project/internal/mcpclient"
	"project/internal/models"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func (c *toolCatalog) handler() http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: "openbot", Version: "1.0.0"}, nil)
	for _, definition := range c.definitions {
		tool := definition.Function
		server.AddTool(&mcp.Tool{Name: tool.Name, Description: tool.Description, InputSchema: tool.Parameters}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var call llm.ToolCall
			call.ID, _ = req.Params.Meta[mcpclient.CallIDKey].(string)
			call.Function.Name = tool.Name
			if len(req.Params.Arguments) == 0 {
				call.Function.Arguments = "{}"
			} else {
				call.Function.Arguments = string(req.Params.Arguments)
			}
			output, err := c.invoke(ctx, call)
			if err != nil {
				output = "Tool unavailable or call failed."
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: output}}, IsError: err != nil}, nil
		})
	}
	// The internal MCP route is authenticated with a per-Run bearer token and is
	// reached from Bot containers using the openbot-control host alias, so the
	// SDK's localhost Host header DNS-rebinding check must stay disabled here.
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, DisableLocalhostProtection: true})
}

func (s *Scheduler) activateMCP(run models.BotRun, catalog *toolCatalog) (string, error) {
	catalog.gateway = true
	handler := catalog.handler()
	token := base64.RawURLEncoding.EncodeToString(randomToken())
	s.mu.Lock()
	defer s.mu.Unlock()
	active, ok := s.active[run.BotID]
	if !ok || active.run.ID != run.ID || active.run.UserID != run.UserID || active.ctx.Err() != nil || active.mcpHandler != nil {
		return "", ErrUnauthorized
	}
	active.mcpToken, active.mcpHandler = token, handler
	s.active[run.BotID] = active
	return token, nil
}

func (s *Scheduler) deactivateMCP(run models.BotRun) {
	s.mu.Lock()
	defer s.mu.Unlock()
	active, ok := s.active[run.BotID]
	if ok && active.run.ID == run.ID {
		active.mcpToken, active.mcpHandler = "", nil
		s.active[run.BotID] = active
	}
}

// ServeMCP exposes only the tools belonging to the authenticated active Run.
func (s *Scheduler) ServeMCP(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(token) != 43 {
		http.Error(w, "MCP authentication required", http.StatusUnauthorized)
		return
	}
	s.mu.Lock()
	var active activeRun
	for _, candidate := range s.active {
		if candidate.mcpHandler != nil && subtle.ConstantTimeCompare([]byte(candidate.mcpToken), []byte(token)) == 1 {
			active = candidate
			break
		}
	}
	s.mu.Unlock()
	if active.mcpHandler == nil || active.ctx.Err() != nil {
		http.Error(w, "MCP authentication required", http.StatusUnauthorized)
		return
	}
	var count int64
	err := s.Store.DB.WithContext(r.Context()).Model(&models.BotRun{}).
		Joins("JOIN users ON users.id = bot_runs.user_id").
		Where("bot_runs.id = ? AND bot_runs.user_id = ? AND bot_runs.bot_id = ? AND bot_runs.status = ? AND bot_runs.claimed = ? AND users.is_delete = ?", active.run.ID, active.run.UserID, active.run.BotID, Running, true, false).
		Count(&count).Error
	if err != nil {
		http.Error(w, "MCP unavailable", http.StatusServiceUnavailable)
		return
	}
	if count != 1 {
		http.Error(w, "MCP authentication required", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	r.Body = http.MaxBytesReader(w, r.Body, (2<<20)+(64<<10))
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(active.ctx, cancel)
	defer stop()
	active.mcpHandler.ServeHTTP(w, r.WithContext(ctx))
}

// toolArguments normalizes absent arguments for the MCP client.
func toolArguments(raw string) json.RawMessage {
	if strings.TrimSpace(raw) == "" {
		return json.RawMessage("{}")
	}
	return json.RawMessage(raw)
}
