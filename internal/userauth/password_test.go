package userauth

import (
	"errors"
	"testing"

	"project/internal/database"
	"project/internal/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAuthenticateRejectsAccountWithoutPassword(t *testing.T) {
	previous := database.DB
	t.Cleanup(func() { database.DB = previous })
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	database.DB = db
	if err := db.AutoMigrate(&models.User{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.User{Email: "nopassword@example.com"}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := Authenticate("nopassword@example.com", "anything"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("account without password accepted password login: %v", err)
	}
}
