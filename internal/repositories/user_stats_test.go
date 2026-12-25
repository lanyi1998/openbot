package repositories

import (
	"testing"
	"time"

	"project/internal/database"
	"project/internal/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestCountRegisteredBetween(t *testing.T) {
	db := setupUserStatsDB(t)
	start := time.Date(2026, 10, 27, 0, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*60*60))
	for index, createdAt := range []time.Time{
		start.Add(-time.Second), start, start.Add(12 * time.Hour), start.AddDate(0, 0, 1),
	} {
		user := models.User{Email: string(rune('a'+index)) + "@example.com", CreatedAt: createdAt}
		if err := db.Create(&user).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := NewUserRepository()
	count, err := repo.CountRegisteredBetween(start, start.AddDate(0, 0, 1))
	if err != nil || count != 2 {
		t.Fatalf("today count = %d, err = %v; want 2", count, err)
	}
	total, err := repo.Count()
	if err != nil || total != 4 {
		t.Fatalf("total count = %d, err = %v; want 4", total, err)
	}
}

func TestUserCreatedAtAutoPopulated(t *testing.T) {
	db := setupUserStatsDB(t)
	user := models.User{Email: "new@example.com"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	if user.CreatedAt.IsZero() {
		t.Fatal("new user has no registration time")
	}
}

func setupUserStatsDB(t *testing.T) *gorm.DB {
	t.Helper()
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
	return db
}
