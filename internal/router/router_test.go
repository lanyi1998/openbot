package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"project/internal/config"
	"project/internal/controllers"
	"project/internal/database"
	"project/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func testRouter(t *testing.T, allowedOrigins ...string) *gin.Engine {
	t.Helper()
	previousDB, previousConfig := database.DB, config.GlobalConfig
	t.Cleanup(func() { database.DB, config.GlobalConfig = previousDB, previousConfig })
	config.GlobalConfig = &config.Config{
		Jwt:  config.Jwt{Secret: "test-secret-123456", Expiration: 3600},
		CORS: config.CORSConfig{AllowedOrigins: allowedOrigins},
	}
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	database.DB = db
	t.Chdir(t.TempDir())
	if err := db.AutoMigrate(&models.User{}, &models.Bot{}, &models.BotRun{}, &models.BotToolUsage{}, &models.DeletedBotUsage{}); err != nil {
		t.Fatal(err)
	}
	return Setup(controllers.New())
}

func TestStripeWebhookRoute(t *testing.T) {
	r := gin.New()
	registerStripeWebhook(r.Group("/api/v1"), controllers.New())

	response := httptest.NewRecorder()
	r.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/stripe/webhook", strings.NewReader(`{"type":"ping"}`)))
	if response.Code != http.StatusOK || response.Body.Len() != 0 {
		t.Fatalf("webhook should acknowledge public POST with an empty response: status=%d body=%q", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	r.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/stripe/webhook", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("webhook should accept POST only: status=%d", response.Code)
	}
}
