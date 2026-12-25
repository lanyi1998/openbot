package bots

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"project/internal/llm"
	"project/internal/mcpclient"
	"project/internal/mcpregistry"
	"project/internal/models"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"
)

func TestInternalMCPAuthorizationUsageAndReplay(t *testing.T) {
	store := testStore(t)
	user := models.User{Username: "mcp-user", Email: "mcp@test.invalid"}
	if err := store.DB.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	bot, err := store.Create(user.ID, BotForm{Name: "MCP Bot"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.Enqueue(user.ID, bot.ID, "remember")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.DB.Model(&run).Updates(map[string]any{"status": Running, "claimed": true}).Error; err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := NewScheduler(store, nil, nil, 1)
	s.active[bot.ID] = activeRun{run: run, ctx: ctx, cancel: cancel}
	catalog, err := s.newToolCatalog(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.close()
	token, err := s.activateMCP(run, catalog)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(s.ServeMCP))
	defer server.Close()

	if _, err := mcpclient.Connect(ctx, server.URL, "not-authorized", time.Second, true); err == nil {
		t.Fatal("unauthenticated MCP session accepted")
	}
	session, err := mcpclient.Connect(ctx, server.URL, token, 5*time.Second, true)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := mcpclient.ListTools(ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range tools {
		names[tool.Name] = true
	}
	if !names["save_memory"] || !names["save_routine"] {
		t.Fatal("default tools missing")
	}
	call := &mcp.CallToolParams{Name: "save_memory", Arguments: map[string]any{"topic": "format", "content": "Concise reports"}, Meta: mcp.Meta{mcpclient.CallIDKey: "same-call"}}
	for i := 0; i < 2; i++ {
		result, err := session.CallTool(ctx, call)
		if err != nil || result.IsError {
			t.Fatalf("MCP execution: %+v %v", result, err)
		}
	}
	memories, err := store.Memories(user.ID, bot.ID)
	if err != nil || len(memories) != 1 || memories[0].Content != "Concise reports" {
		t.Fatalf("memory not shared with Go: %v %v", memories, err)
	}
	call.Arguments = map[string]any{"topic": "other", "content": "different"}
	if result, err := session.CallTool(ctx, call); err != nil || !result.IsError {
		t.Fatal("same invocation ID with changed arguments accepted", err)
	}
	invalid := &mcp.CallToolParams{Name: "save_memory", Arguments: map[string]any{"topic": ""}, Meta: mcp.Meta{mcpclient.CallIDKey: "failed-call"}}
	if result, err := session.CallTool(ctx, invalid); err != nil || !result.IsError {
		t.Fatal("invalid tool call not rejected", err)
	}
	var usage []models.BotToolUsage
	if err := store.DB.Order("event_id").Find(&usage).Error; err != nil || len(usage) != 2 {
		t.Fatalf("usage should count only two dispatches: %v %v", usage, err)
	}
	if usage[0].Status != Completed || usage[1].Status != Failed || usage[0].BotID != bot.ID || usage[0].UserID != user.ID {
		t.Fatalf("usage outcomes: %+v", usage)
	}
	events, err := store.ToolEvents(user.ID, bot.ID, run.ID)
	if err != nil || len(events) != 2 {
		t.Fatal("execution trace duplicated", err)
	}
	s.deactivateMCP(run)
	if _, err := session.CallTool(ctx, invalid); err == nil {
		t.Fatal("revoked credential still works")
	}
	if err := store.MarkDeleting(user.ID, bot.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.Remove(bot); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := store.DB.Model(&models.BotToolUsage{}).Count(&count).Error; err != nil || count != 2 {
		t.Fatal("historical usage lost when Bot deleted")
	}
	if err := store.DB.Model(&models.BotToolEvent{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("private traces were retained")
	}
}

type loopbackMCPRuntime struct {
	scheduler *Scheduler
	endpoint  string
	done      chan error
	lists     int
	calls     int
}

func (*loopbackMCPRuntime) Recover(context.Context) error            { return nil }
func (*loopbackMCPRuntime) Delete(context.Context, models.Bot) error { return nil }
func (r *loopbackMCPRuntime) Run(ctx context.Context, _ models.Bot, boot Bootstrap) error {
	id := strings.Split(boot.URL, "/")[5]
	err := r.scheduler.Execute(ctx, id, boot.Token, nil)
	r.done <- err
	return err
}
func (r *loopbackMCPRuntime) MCPList(ctx context.Context, _ models.Bot, token string) ([]llm.Tool, error) {
	r.lists++
	session, err := mcpclient.Connect(ctx, r.endpoint, token, 5*time.Second, true)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	list, err := mcpclient.ListTools(ctx, session)
	if err != nil {
		return nil, err
	}
	var results []llm.Tool
	for _, tool := range list {
		results = append(results, llm.Tool{Type: "function", Function: llm.Function{Name: tool.Name, Description: tool.Description, Parameters: tool.InputSchema}})
	}
	return results, nil
}
func (r *loopbackMCPRuntime) MCPCall(ctx context.Context, _ models.Bot, token string, call llm.ToolCall) (string, error) {
	r.calls++
	session, err := mcpclient.Connect(ctx, r.endpoint, token, 5*time.Second, true)
	if err != nil {
		return "", err
	}
	defer session.Close()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: call.Function.Name, Arguments: json.RawMessage(call.Function.Arguments), Meta: mcp.Meta{mcpclient.CallIDKey: call.ID}})
	if err != nil {
		return "", err
	}
	if result.IsError {
		return "", errors.New("tool failed")
	}
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			return text.Text, nil
		}
	}
	return "", nil
}

type gatewayModel struct {
	requested string
	calls     int
}

func (*gatewayModel) Complete(context.Context, []llm.Message, int) (string, llm.Usage, error) {
	return "summary", llm.Usage{}, nil
}
func (m *gatewayModel) Chat(_ context.Context, messages []llm.Message, tools []llm.Tool, _ int) (llm.Message, llm.Usage, error) {
	m.calls++
	if m.calls == 1 {
		for _, tool := range tools {
			if strings.Contains(tool.Function.Description, m.requested) {
				var call llm.ToolCall
				call.ID = "remote-1"
				call.Type = "function"
				call.Function.Name = tool.Function.Name
				call.Function.Arguments = `{"query":"test"}`
				return llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{call}}, llm.Usage{Input: 1, Output: 1}, nil
			}
		}
		return llm.Message{}, llm.Usage{}, errors.New("shared MCP tool not discovered")
	}
	if !strings.Contains(messages[len(messages)-1].Content, "found test") {
		return llm.Message{}, llm.Usage{}, errors.New("unexpected MCP output")
	}
	return llm.Message{Role: "assistant", Content: "Done"}, llm.Usage{Input: 1, Output: 1}, nil
}

func TestSchedulerUsesMCPClientAndSharedUpstream(t *testing.T) {
	store := testStore(t)
	user := models.User{Username: "shared-user", Email: "shared-user@test.invalid"}
	if err := store.DB.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	bot, err := store.Create(user.ID, BotForm{Name: "Search Bot"})
	if err != nil {
		t.Fatal(err)
	}
	type input struct {
		Query string `json:"query"`
	}
	type output struct {
		Text string `json:"text"`
	}
	upstream := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	mcp.AddTool(upstream, &mcp.Tool{Name: "search", Description: "Search fixture records"}, func(_ context.Context, _ *mcp.CallToolRequest, in input) (*mcp.CallToolResult, output, error) {
		return nil, output{Text: "found " + in.Query}, nil
	})
	external := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return upstream }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	defer external.Close()
	registry := mcpregistry.Registry{DB: store.DB, MasterKey: "fixture-secret"}
	if err := registry.Save("", mcpregistry.Form{Name: "Shared search service", Endpoint: external.URL, AllowedTools: "search", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	run, err := store.Enqueue(user.ID, bot.ID, "Search fixture records")
	if err != nil {
		t.Fatal(err)
	}
	runtime := &loopbackMCPRuntime{done: make(chan error, 1)}
	model := &gatewayModel{requested: "Shared search service"}
	s := NewScheduler(store, model, runtime, 1)
	s.MCP = &registry
	runtime.scheduler = s
	gateway := httptest.NewServer(http.HandlerFunc(s.ServeMCP))
	defer gateway.Close()
	runtime.endpoint = gateway.URL
	s.Start()
	defer s.Close()
	select {
	case err := <-runtime.done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("MCP run did not finish")
	}
	if runtime.lists != 1 || runtime.calls != 1 {
		t.Fatalf("runtime MCP client not used: %d %d", runtime.lists, runtime.calls)
	}
	var usage []models.BotToolUsage
	if err := store.DB.Find(&usage).Error; err != nil || len(usage) != 1 || usage[0].RunID != run.ID || usage[0].ToolLabel != "Shared search service: search" {
		t.Fatalf("usage: %+v %v", usage, err)
	}
	var completed models.BotRun
	if err := store.DB.First(&completed, "id = ?", run.ID).Error; err != nil || completed.Status != Completed {
		t.Fatal("model run not completed", err)
	}
	s.Close()
	// Another Bot sees no private upstream tool.
	other, err := store.Create(user.ID, BotForm{Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	otherRun, err := store.Enqueue(user.ID, other.ID, "Other")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := s.newToolCatalog(context.Background(), otherRun)
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.close()
	for _, tool := range catalog.definitions {
		if strings.HasPrefix(tool.Function.Name, "mcp_") {
			t.Fatal("private service exposed to another Bot")
		}
	}
	if _, err := catalog.invoke(context.Background(), llm.ToolCall{}); !errors.Is(err, ErrInvalid) && !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("invalid tool call: %v", err)
	}
}
