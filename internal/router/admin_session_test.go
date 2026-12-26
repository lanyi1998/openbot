package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"project/internal/config"
	"project/internal/database"
	"project/internal/models"
	"project/pkg/jwt"
)

func TestAdminSessionRenewal(t *testing.T) {
	r := testRouter(t)
	db := database.DB
	if err := db.AutoMigrate(&models.AdminAccount{}); err != nil {
		t.Fatal(err)
	}
	account := models.AdminAccount{ID: 1, Username: "admin", Password: "unused"}
	if err := db.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	config.GlobalConfig.Jwt.Expiration = 30 * 86400
	secret := config.GlobalConfig.Jwt.Secret
	for _, tc := range []struct {
		name                  string
		seconds               int64
		change, accountChange bool
		status                int
		renew                 bool
	}{
		{"expired", -60, false, false, 401, false},
		{"outside window", 8 * 86400, false, false, 200, false},
		{"inside window", 6 * 86400, false, false, 200, true},
		{"restricted token", 600, true, false, 403, false},
		{"forced change in database", 600, false, true, 403, false},
		{"user token", 600, false, false, 401, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := db.Model(&account).Update("must_change_password", tc.accountChange).Error; err != nil {
				t.Fatal(err)
			}
			token, err := jwt.GenerateAdminTokenWithMustChange(secret, tc.seconds, tc.change)
			if tc.name == "user token" {
				token, err = jwt.GenerateToken(1, secret, tc.seconds)
			}
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/session/renew", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			var response struct {
				Data struct {
					Token string `json:"token"`
				} `json:"data"`
			}
			if w.Code != tc.status || json.Unmarshal(w.Body.Bytes(), &response) != nil || (response.Data.Token != "") != tc.renew {
				t.Fatalf("status %d, want %d, renewed %v", w.Code, tc.status, response.Data.Token != "")
			}
			if tc.renew {
				claims, err := jwt.ParseAdminTokenClaims(response.Data.Token, secret)
				if err != nil || claims.MustChangePassword || claims.ExpiresAt.Sub(claims.IssuedAt.Time) != 30*24*time.Hour {
					t.Fatal("expected 30-day admin session")
				}
			}
		})
	}
}
