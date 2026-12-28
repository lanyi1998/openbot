package middleware

import (
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
)

var apiCORSMethods = []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions}
var apiCORSHeaders = []string{"Authorization", "Content-Type", "Accept", "Range", "Last-Event-ID", "X-Time-Zone"}

func publicAPIPath(path string) bool {
	endpoint, ok := strings.CutPrefix(path, "/api/v1/")
	if !ok {
		return false
	}
	group, _, _ := strings.Cut(endpoint, "/")
	return group != "auth" && group != "admin" && group != "internal"
}

func allowedPreflight(method, headers string) bool {
	if !slices.Contains(apiCORSMethods, method) {
		return false
	}
	for _, header := range strings.Split(headers, ",") {
		header = strings.TrimSpace(header)
		if header != "" && !slices.ContainsFunc(apiCORSHeaders, func(allowed string) bool {
			return strings.EqualFold(allowed, header)
		}) {
			return false
		}
	}
	return true
}

// APICORS handles browser access to the public API before route authentication,
// including preflight requests that do not carry a user token.
func APICORS(allowedOrigins []string) gin.HandlerFunc {
	origins := make(map[string]struct{}, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		origins[origin] = struct{}{}
	}
	return func(c *gin.Context) {
		if len(origins) == 0 || !publicAPIPath(c.Request.URL.Path) {
			c.Next()
			return
		}
		header := c.Writer.Header()
		header.Add("Vary", "Origin")
		origin := c.GetHeader("Origin")
		if origin == "" {
			c.Next()
			return
		}
		_, allowed := origins[origin]
		requestedMethod := c.GetHeader("Access-Control-Request-Method")
		if c.Request.Method == http.MethodOptions && requestedMethod != "" {
			header.Add("Vary", "Access-Control-Request-Method")
			header.Add("Vary", "Access-Control-Request-Headers")
			requestedHeaders := strings.Join(c.Request.Header.Values("Access-Control-Request-Headers"), ",")
			if !allowed || !allowedPreflight(requestedMethod, requestedHeaders) {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
			header.Set("Access-Control-Allow-Origin", origin)
			header.Set("Access-Control-Allow-Methods", strings.Join(apiCORSMethods, ", "))
			header.Set("Access-Control-Allow-Headers", strings.Join(apiCORSHeaders, ", "))
			header.Set("Access-Control-Max-Age", "600")
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		if allowed {
			header.Set("Access-Control-Allow-Origin", origin)
			header.Set("Access-Control-Expose-Headers", "Content-Disposition, Content-Range")
		}
		c.Next()
	}
}
