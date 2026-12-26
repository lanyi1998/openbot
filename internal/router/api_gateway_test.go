package router

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"project/internal/database"
	"project/internal/models"
	"project/internal/skills"
)

type gatewayTransport func(*http.Request) (*http.Response, error)

func (transport gatewayTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func TestAPIGateway(t *testing.T) {
	r := testRouter(t)
	if err := database.DB.AutoMigrate(&models.GatewayAPI{}); err != nil {
		t.Fatal(err)
	}
	const key = "real+secret&123"
	previous := http.DefaultTransport
	defer func() { http.DefaultTransport = previous }()
	http.DefaultTransport = gatewayTransport(func(req *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		if req.URL.Path == "/redirect" {
			http.Redirect(w, req, "https://other.invalid", 302)
			return w.Result(), nil
		}
		var got string
		switch req.URL.Path {
		case "/header":
			got = strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
		case "/query":
			got = req.URL.Query().Get("key")
		case "/form":
			got = req.PostFormValue("key")
		case "/json":
			var input map[string]string
			if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
				t.Error(err)
			}
			got = input["key"]
		}
		if req.Host != strings.TrimPrefix(req.URL.Path, "/")+".example.invalid" || got != key || req.Header.Get("Cookie") != "" || req.URL.Query().Get("q") != "hello" {
			t.Errorf("unexpected upstream request %s", req.URL.Path)
		}
		w.WriteHeader(201)
		io.WriteString(w, got)
		return w.Result(), nil
	})
	const admin = "/api/v1/admin/apis"
	for _, tc := range []struct{ name, location, method, field, content string }{
		{"redirect", "header", "GET", "Authorization", ""},
		{"header", "header", "GET", "Authorization", ""},
		{"query", "query", "GET", "key", ""},
		{"form", "body", "POST", "key", "application/x-www-form-urlencoded"},
		{"json", "body", "POST", "key", "application/json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := tc.name + ".example.invalid"
			input := map[string]any{"name": tc.name, "endpoint": host + "/" + tc.name, "key": key}
			w := adminRequest(t, r, "PUT", admin, input)
			if w.Code != 200 || strings.Contains(w.Body.String(), key) {
				t.Fatal(w.Body.String())
			}
			var row models.GatewayAPI
			if err := database.DB.Where("name = ?", tc.name).First(&row).Error; err != nil || row.Secret == key || row.Secret == "" {
				t.Fatal("missing encrypted credential", err)
			}
			call := func(token string) int {
				path := "/api/v1/internal/apis/" + row.ID + "?q=hello"
				body := ""
				switch tc.name {
				case "query":
					path += "&key=" + token
				case "form":
					body = "key=" + token
				case "json":
					body = `{"key":"` + token + `"}`
				}
				req := httptest.NewRequest(tc.method, path, strings.NewReader(body))
				req.Header.Set("Content-Type", tc.content)
				req.Header.Set("Cookie", "private=value")
				if tc.location == "header" {
					req.Header.Set("Authorization", "Bearer "+token)
				}
				rec := httptest.NewRecorder()
				r.ServeHTTP(rec, req)
				if strings.Contains(rec.Body.String(), key) {
					t.Fatal("leaked key")
				}
				return rec.Code
			}
			expected := 201
			if tc.name == "redirect" {
				expected = 502
			}
			if call("wrong") != 401 || call("{KEY}") != expected {
				t.Fatal("unexpected gateway status")
			}
			if adminRequest(t, r, "DELETE", admin+"/"+row.ID, nil).Code != 200 || call("{KEY}") != 401 {
				t.Fatal("delete failed")
			}
		})
	}
}

func TestGatewayFixedEndpoint(t *testing.T) {
	r := testRouter(t)
	if err := database.DB.AutoMigrate(&models.GatewayAPI{}); err != nil {
		t.Fatal(err)
	}
	const admin = "/api/v1/admin/apis"
	for _, address := range []string{"example.invalid/v1/../other", "example.invalid/v1%2Fsearch", "example.invalid/v1?key=test"} {
		if adminRequest(t, r, "PUT", admin, map[string]string{"name": "test", "endpoint": address, "key": "secret"}).Code != 400 {
			t.Fatal(address)
		}
	}
	input := map[string]string{"endpoint": "example.invalid/v1/Search/", "key": "secret"}
	if adminRequest(t, r, "PUT", admin, input).Code != 400 {
		t.Fatal("missing name accepted")
	}
	input["name"] = "  文章搜索  "
	if adminRequest(t, r, "PUT", admin, input).Code != 200 {
		t.Fatal("save endpoint")
	}
	var row models.GatewayAPI
	if err := database.DB.First(&row).Error; err != nil || row.Name != "文章搜索" || row.Endpoint != "https://example.invalid/v1/Search/" {
		t.Fatal("unexpected endpoint", err)
	}
	previous := http.DefaultTransport
	defer func() { http.DefaultTransport = previous }()
	calls := 0
	http.DefaultTransport = gatewayTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.String() != row.Endpoint+"?q=hello" || req.Header.Get("X-Api-Key") != "secret" {
			t.Errorf("unexpected upstream %s", req.URL)
		}
		return httptest.NewRecorder().Result(), nil
	})
	for _, suffix := range []string{"", "/", "/items", "/v1/Search", "/../other", "/other"} {
		req := httptest.NewRequest("GET", "/api/v1/internal/apis/"+row.ID+suffix+"?q=hello", nil)
		req.Header.Set("X-Api-Key", "{KEY}")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		want := 404
		if suffix == "" || suffix == "/" {
			want = 200
		}
		if w.Code != want {
			t.Errorf("%q: got %d, want %d", suffix, w.Code, want)
		}
	}
	if calls != 2 {
		t.Fatalf("unexpected upstream calls %d", calls)
	}
}

func TestGatewaySharedSkillGeneration(t *testing.T) {
	r := testRouter(t)
	t.Setenv("OPENBOT_SKILLS_DIR", t.TempDir())
	if err := database.DB.AutoMigrate(models.Models...); err != nil {
		t.Fatal(err)
	}
	w := adminRequest(t, r, "POST", "/api/v1/admin/llm/models", map[string]any{
		"name": "Test", "apiFormat": "openai", "baseUrl": "https://example.invalid/v1", "model": "test", "apiKey": "test-llm-key", "contextChars": 512000, "enabled": true, "isDefault": true,
	})
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	w = adminRequest(t, r, "PUT", "/api/v1/admin/apis", map[string]string{"name": "文章搜索", "endpoint": "search.invalid/v1/find", "key": "upstream-private-key"})
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	var row models.GatewayAPI
	if err := database.DB.First(&row).Error; err != nil {
		t.Fatal(err)
	}
	previous := http.DefaultTransport
	defer func() { http.DefaultTransport = previous }()
	http.DefaultTransport = gatewayTransport(func(req *http.Request) (*http.Response, error) {
		var payload struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil || len(payload.Messages) < 2 {
			t.Fatalf("missing model messages: %v", err)
		}
		system := payload.Messages[0]
		if payload.Messages[1].Content == "普通 Skill 生成测试" {
			if strings.Contains(system.Content, "/internal/apis/") || strings.Contains(system.Content, "{KEY}") {
				t.Fatal("gateway instructions leaked into regular Skill generation")
			}
			rec := httptest.NewRecorder()
			io.WriteString(rec, `{"choices":[{"message":{"role":"assistant","content":"---\nname: regular-test\n---\nDraft"}}]}`)
			return rec.Result(), nil
		}
		if system.Role != "system" || !strings.Contains(system.Content, "{KEY}") || !strings.Contains(system.Content, "/internal/apis/"+row.ID) || strings.Contains(system.Content, "upstream-private-key") || !strings.Contains(system.Content, "文章搜索") {
			t.Fatal("unexpected gateway prompt")
		}
		rec := httptest.NewRecorder()
		content := "---\nname: find-articles\ndescription: 搜索文章\n---\ncurl -H 'X-API-Key: {KEY}' http://openbot-control:0/api/v1/internal/apis/" + row.ID
		json.NewEncoder(rec).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": content}}}})
		return rec.Result(), nil
	})
	store := skills.Store{Path: skills.SharedDir()}
	draft := adminRequest(t, r, "POST", "/api/v1/admin/skills/generate", map[string]string{"apiId": row.ID, "prompt": "普通 Skill 生成测试"})
	if draft.Code != 200 || !strings.Contains(draft.Body.String(), "regular-test") {
		t.Fatal("regular generation failed", draft.Body.String())
	}
	if names, err := store.List(); err != nil || len(names) != 0 {
		t.Fatal("regular generation should only return a draft", err)
	}
	generate := func() int {
		return adminRequest(t, r, "POST", "/api/v1/admin/apis/"+row.ID+"/skills/generate", map[string]string{"prompt": "GET /v1/find 搜索文章"}).Code
	}
	if code := generate(); code != 200 {
		t.Fatalf("generate: %d", code)
	}
	content, err := store.Read("find-articles", skills.MaxContent)
	if err != nil || !strings.Contains(content, row.ID) || !strings.Contains(content, "{KEY}") {
		t.Fatal("missing gateway credential", err)
	}
	if err := store.Save("find-articles", "edited"); err != nil {
		t.Fatal(err)
	}
	if generate() != 409 {
		t.Fatal("expected conflict")
	}
	if content, err := store.Read("find-articles", skills.MaxContent); err != nil || content != "edited" {
		t.Fatal("overwrote existing Skill")
	}
}
