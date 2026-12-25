package mcpregistry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"project/internal/models"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestSharedMCPDiscoveryAndRevocation(t *testing.T) {
	const token = "fixture-mcp-token"
	type searchInput struct {
		Query string `json:"query"`
	}
	type searchOutput struct {
		Text string `json:"text"`
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "test search", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "search", Description: "Search test records"}, func(_ context.Context, _ *mcp.CallToolRequest, in searchInput) (*mcp.CallToolResult, searchOutput, error) {
		return nil, searchOutput{Text: "found " + in.Query}, nil
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer httpServer.Close()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	defer sqlDB.Close()
	if err := db.AutoMigrate(&models.MCPServer{}); err != nil {
		t.Fatal(err)
	}
	registry := Registry{DB: db, MasterKey: "test-secret"}
	for _, form := range []Form{
		{Name: "First", Endpoint: httpServer.URL, Token: token, Enabled: true, AllowedTools: "search"},
		{Name: "Second", Endpoint: httpServer.URL, Token: token, Enabled: true, AllowedTools: "search"},
		{Name: "Disabled", Endpoint: httpServer.URL, Token: token, Enabled: false, AllowedTools: "search"},
		{Name: "No allowed tools", Endpoint: httpServer.URL, Token: token, Enabled: true},
	} {
		if err := registry.Save("", form); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	first, err := registry.Discover(ctx)
	if err != nil || len(first.Items) != 2 {
		t.Fatalf("shared tools: %v %v", first.Items, err)
	}
	defer first.Close()
	second, err := registry.Discover(ctx)
	if err != nil || len(second.Items) != 2 {
		t.Fatalf("shared tools: %d %v", len(second.Items), err)
	}
	defer second.Close()
	for i, tool := range first.Items {
		if tool.Name != second.Items[i].Name {
			t.Fatal("MCP discovery differs between catalogs")
		}
	}
	result, err := second.Call(ctx, registry, second.Items[0].Name, `{"query":"example"}`)
	if err != nil || !strings.Contains(result, "found example") {
		t.Fatalf("MCP result: %q %v", result, err)
	}
	servers, err := registry.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range servers {
		if item.Secret == "" || strings.Contains(item.Secret, token) {
			t.Fatal("MCP credential exposed")
		}
	}
	if err := db.Model(&models.MCPServer{}).Where("id = ?", second.Items[0].server.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	for _, tools := range []Tools{first, second} {
		if _, err := tools.Call(ctx, registry, second.Items[0].Name, `{"query":"revoked"}`); err == nil {
			t.Fatal("revoked MCP call accepted")
		}
	}
}
