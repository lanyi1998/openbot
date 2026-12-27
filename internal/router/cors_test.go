package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicAPICORS(t *testing.T) {
	const frontend = "https://frontend.example"
	r := testRouter(t, frontend, "capacitor://localhost", "https://localhost")
	request := func(method, path, origin, requestedMethod, requestedHeaders string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if requestedMethod != "" {
			req.Header.Set("Access-Control-Request-Method", requestedMethod)
		}
		if requestedHeaders != "" {
			req.Header.Set("Access-Control-Request-Headers", requestedHeaders)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	for _, origin := range []string{"capacitor://localhost", "https://localhost"} {
		login := request(http.MethodOptions, "/api/v1/login", origin, http.MethodPost, "content-type")
		if login.Code != http.StatusNoContent || login.Header().Get("Access-Control-Allow-Origin") != origin {
			t.Fatalf("mobile login preflight for %s: %d", origin, login.Code)
		}
	}

	preflight := request(http.MethodOptions, "/api/v1/bots", frontend, http.MethodPost, "authorization, content-type")
	if preflight.Code != http.StatusNoContent || preflight.Header().Get("Access-Control-Allow-Origin") != frontend {
		t.Fatalf("allowed preflight: status=%d headers=%v", preflight.Code, preflight.Header())
	}
	if !strings.Contains(preflight.Header().Get("Access-Control-Allow-Headers"), "Authorization") ||
		!strings.Contains(preflight.Header().Get("Access-Control-Allow-Methods"), http.MethodDelete) {
		t.Fatal("preflight missing required methods or headers")
	}
	if preflight.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatal("credentialed cookie access must not be enabled for this API")
	}
	vary := strings.Join(preflight.Header().Values("Vary"), ",")
	for _, value := range []string{"Origin", "Access-Control-Request-Method", "Access-Control-Request-Headers"} {
		if !strings.Contains(vary, value) {
			t.Fatalf("preflight missing Vary: %s", value)
		}
	}

	for _, tc := range []struct {
		name, method, path, origin, requestedMethod, requestedHeaders, allowOrigin string
		status                                                                     int
	}{
		{name: "allowed public request", method: http.MethodGet, path: "/api/v1/ping", origin: frontend, allowOrigin: frontend, status: http.StatusOK},
		{name: "authentication preserved", method: http.MethodGet, path: "/api/v1/bots", origin: frontend, allowOrigin: frontend, status: http.StatusUnauthorized},
		{name: "other origin", method: http.MethodOptions, path: "/api/v1/bots", origin: "https://other.example", requestedMethod: http.MethodPost, requestedHeaders: "authorization", status: http.StatusForbidden},
		{name: "origin suffix mismatch", method: http.MethodOptions, path: "/api/v1/bots", origin: frontend + ".other.example", requestedMethod: http.MethodPost, status: http.StatusForbidden},
		{name: "unsupported header", method: http.MethodOptions, path: "/api/v1/bots", origin: frontend, requestedMethod: http.MethodPost, requestedHeaders: "x-unknown-header", status: http.StatusForbidden},
		{name: "unsupported method", method: http.MethodOptions, path: "/api/v1/bots", origin: frontend, requestedMethod: http.MethodTrace, status: http.StatusForbidden},
		{name: "native client", method: http.MethodGet, path: "/api/v1/ping", status: http.StatusOK},
		{name: "unlisted origin request", method: http.MethodGet, path: "/api/v1/ping", origin: "https://other.example", status: http.StatusOK},
		{name: "admin UI served same origin", method: http.MethodGet, path: "/admin/", origin: frontend, status: http.StatusOK},
		{name: "admin API remains same origin", method: http.MethodGet, path: "/api/v1/admin/overview", origin: frontend, status: http.StatusUnauthorized},
		{name: "internal API excluded", method: http.MethodOptions, path: "/api/v1/internal/mcp", origin: frontend, requestedMethod: http.MethodPost, status: http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := request(tc.method, tc.path, tc.origin, tc.requestedMethod, tc.requestedHeaders)
			if w.Code != tc.status || w.Header().Get("Access-Control-Allow-Origin") != tc.allowOrigin {
				t.Fatalf("status=%d headers=%v", w.Code, w.Header())
			}
		})
	}
}
