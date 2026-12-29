package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"project/internal/config"
	"project/internal/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestCompletionUsesServerCredential(t *testing.T) {
	const key = "fixture-model-secret"
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var input struct {
			Model    string    `json:"model"`
			Messages []Message `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Model != "fixture" || len(input.Messages) != 1 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"Success"}}],"usage":{"prompt_tokens":10,"completion_tokens":3}}`))
	}))
	defer first.Close()
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"Anonymous endpoint"}}]}`))
	}))
	defer second.Close()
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
	if err := db.AutoMigrate(&models.LLMSettings{}); err != nil {
		t.Fatal(err)
	}
	client := Client{DB: db, Config: &config.Config{Jwt: config.Jwt{Secret: "test-only-key-for-encryption"}}}
	saved, err := client.SaveGatewayModel(0, GatewayModelInput{Name: "fixture", APIFormat: "openai", BaseURL: first.URL + "/v1", Model: "fixture", APIKey: key, ContextChars: 32000, EnableTools: true, EnableVision: true, Enabled: true, IsDefault: true})
	if err != nil {
		t.Fatal(err)
	}
	content, usage, err := client.Complete(context.Background(), []Message{{Role: "user", Content: "hello"}}, 100)
	if err != nil || content != "Success" || usage.Input != 10 || usage.Output != 3 {
		t.Fatalf("completion: %q %+v %v", content, usage, err)
	}
	if _, err := client.SaveGatewayModel(saved.ID, GatewayModelInput{Name: "fixture", APIFormat: "openai", BaseURL: second.URL + "/v1", Model: "fixture", ContextChars: 16000, EnableTools: false, EnableVision: true, Enabled: true, IsDefault: true}); err != nil {
		t.Fatal(err)
	}
	if client.ToolsEnabled() || client.ContextBudget() != 16000 {
		t.Fatal("settings not applied")
	}
	content, _, err = client.Complete(context.Background(), []Message{{Role: "user", Content: "hello"}}, 100)
	if err != nil || content != "Anonymous endpoint" {
		t.Fatalf("credential transferred to new endpoint: %q %v", content, err)
	}
}

type modelDiagnosticTransport func(*http.Request) (*http.Response, error)

func (f modelDiagnosticTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestModelFailureDiagnosticIncludesStatusWithoutResponseBody(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err := db.AutoMigrate(&models.LLMSettings{}); err != nil {
		t.Fatal(err)
	}
	oldTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = oldTransport })
	http.DefaultTransport = modelDiagnosticTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(strings.NewReader("private-provider-response")), Request: r}, nil
	})
	client := Client{DB: db, Config: &config.Config{Jwt: config.Jwt{Secret: "test-only-key-for-encryption"}}}
	if _, err := client.SaveGatewayModel(0, GatewayModelInput{Name: "fixture", APIFormat: "openai", BaseURL: "https://model.invalid/v1", Model: "fixture", APIKey: "private-model-key", ContextChars: DefaultContextChars, EnableTools: true, EnableVision: true, Enabled: true, IsDefault: true}); err != nil {
		t.Fatal(err)
	}
	_, _, err = client.Complete(context.Background(), []Message{{Role: "user", Content: "Hello"}}, 100)
	if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "HTTP 401") || strings.Contains(err.Error(), "private-") {
		t.Fatalf("unexpected diagnostic: %v", err)
	}
}

func TestChatFinishReason(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&models.LLMSettings{}); err != nil {
		t.Fatal(err)
	}
	client := Client{DB: db, Config: &config.Config{Jwt: config.Jwt{Secret: "test-only-key-for-encryption"}}}
	if _, err := client.SaveGatewayModel(0, GatewayModelInput{Name: "fixture", APIFormat: "openai", BaseURL: "https://model.invalid/v1", Model: "fixture", ContextChars: DefaultContextChars, EnableTools: true, EnableVision: true, Enabled: true, IsDefault: true}); err != nil {
		t.Fatal(err)
	}
	oldTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = oldTransport })
	const jsonResponse = `{"choices":[{"message":{"role":"assistant","content":""},"finish_reason":"length"}],"usage":{"completion_tokens":65536}}`
	const reasoningFrame = `data: {"choices":[{"delta":{"reasoning_content":"thinking"},"finish_reason":null}]}

`
	const streamEnd = `data: {"choices":[{"delta":{},"finish_reason":"length"}]}

data: {"choices":[],"usage":{"completion_tokens":65536}}

data: [DONE]

`
	for _, tc := range []struct {
		name, contentType, body string
		stream                  bool
	}{
		{"chat", "application/json", jsonResponse, false},
		{"json fallback", "application/json", jsonResponse, true},
		{"stream", "text/event-stream", reasoningFrame + streamEnd, true},
		{"long stream", "text/event-stream", strings.Repeat(reasoningFrame, 65536) + streamEnd, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			http.DefaultTransport = modelDiagnosticTransport(func(r *http.Request) (*http.Response, error) {
				var input chatRequest
				if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.MaxTokens != 65536 {
					t.Fatalf("unexpected model request: max_tokens=%d, %v", input.MaxTokens, err)
				}
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {tc.contentType}}, Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			})
			messages := []Message{{Role: "user", Content: "hello"}}
			var message Message
			var usage Usage
			var err error
			if tc.stream {
				message, usage, err = client.ChatStream(context.Background(), messages, nil, 65536, func(delta string) { t.Fatalf("unexpected delta: %q", delta) })
			} else {
				message, usage, err = client.Chat(context.Background(), messages, nil, 65536)
				_, _, completeErr := client.Complete(context.Background(), messages, 65536)
				if !errors.Is(completeErr, ErrUnavailable) || !strings.Contains(completeErr.Error(), "finish_reason=length") {
					t.Fatalf("completion diagnostic: %v", completeErr)
				}
			}
			if err != nil || message.FinishReason != "length" || message.Content != "" || usage.Output != 65536 {
				t.Fatalf("model response: %+v %+v %v", message, usage, err)
			}
			data, err := json.Marshal(message)
			if err != nil || strings.Contains(string(data), "finish_reason") {
				t.Fatalf("response metadata leaked into a request message: %s %v", data, err)
			}
		})
	}
}

func TestOpenCodeSessionHeader(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.LLMSettings{}); err != nil {
		t.Fatal(err)
	}
	client := Client{DB: db, Config: &config.Config{Jwt: config.Jwt{Secret: "test-only-key-for-encryption"}}}
	saved, err := client.SaveGatewayModel(0, GatewayModelInput{Name: "fixture", APIFormat: "openai", BaseURL: "https://opencode.ai/zen/go/v1", Model: "fixture", APIKey: "test-key", ContextChars: DefaultContextChars, EnableTools: true, EnableVision: true, Enabled: true, IsDefault: true})
	if err != nil {
		t.Fatal(err)
	}
	oldTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = oldTransport })
	var requests []struct{ session, agent string }
	http.DefaultTransport = modelDiagnosticTransport(func(r *http.Request) (*http.Response, error) {
		requests = append(requests, struct{ session, agent string }{r.Header.Get("x-opencode-session"), r.Header.Get("User-Agent")})
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"role":"assistant","content":"reply"}}]}`)), Request: r}, nil
	})
	messages := []Message{{Role: "user", Content: "Hello"}}
	first := WithSessionID(context.Background(), "bot-first")
	second := WithSessionID(context.Background(), "bot-second")
	if _, _, err := client.Complete(first, messages, 100); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.Chat(first, messages, nil, 100); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.Chat(second, messages, nil, 100); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.Complete(context.Background(), messages, 100); err != nil {
		t.Fatalf("default session should be added: %v", err)
	}
	if _, err := client.SaveGatewayModel(saved.ID, GatewayModelInput{Name: "fixture", APIFormat: "openai", BaseURL: "https://model.invalid/v1", Model: "fixture", APIKey: "test-key", ContextChars: DefaultContextChars, EnableTools: true, EnableVision: true, Enabled: true, IsDefault: true}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.Complete(first, messages, 100); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 5 {
		t.Fatalf("expected five requests, got %d", len(requests))
	}
	for i, expected := range []string{"bot-first", "bot-first", "bot-second", "openbot", ""} {
		if requests[i].session != expected {
			t.Fatalf("request %d session = %q, want %q", i, requests[i].session, expected)
		}
		if expected != "" && requests[i].agent != "OpenBot/1.0" {
			t.Fatalf("unexpected OpenCode client identity: %q", requests[i].agent)
		}
	}
}

func TestVisionMessageUsesImageContentParts(t *testing.T) {
	message := Message{Role: "user", Content: "Inspect the picture", Images: []string{"data:image/png;base64,fixture"}}
	data, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Role    string `json:"role"`
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			ImageURL struct {
				URL string `json:"url"`
			} `json:"image_url"`
		} `json:"content"`
	}
	if err := json.Unmarshal(data, &payload); err != nil || payload.Role != "user" || len(payload.Content) != 2 || payload.Content[0].Text != "Inspect the picture" || payload.Content[1].ImageURL.URL != message.Images[0] {
		t.Fatalf("unexpected vision payload: %s %v", data, err)
	}
}

func TestSummaryOutputBudget(t *testing.T) {
	body, err := json.Marshal(chatRequest{Model: "test"})
	if err != nil || strings.Contains(string(body), "max_tokens") {
		t.Fatalf("unexpected summary payload: %s %v", body, err)
	}
	params := (Client{}).anthropicParams(models.LLMSettings{}, nil, nil, 0)
	if params.MaxTokens != DefaultReplyTokens {
		t.Fatalf("required Anthropic output limit: %d", params.MaxTokens)
	}
}
