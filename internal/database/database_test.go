package database

import (
	"testing"

	"project/internal/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestBackfillMessageTypes(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.BotMessage{}, &models.BotRun{}, &models.GroupMessage{}, &models.GroupRun{}); err != nil {
		t.Fatal(err)
	}
	messages := []models.BotMessage{
		{Role: "user", RunID: "scheduled"},
		{Role: "assistant", RunID: "scheduled"},
		{Role: "user", Content: "[Routine: Manual]"},
		{Role: "user", Type: "custom"},
	}
	if err := db.Create(&messages).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.BotRun{ID: "scheduled", RoutineID: "daily", MessageID: messages[0].ID}).Error; err != nil {
		t.Fatal(err)
	}
	group := []models.GroupMessage{
		{SenderType: models.GroupSenderSystem},
		{SenderType: models.GroupSenderSystem},
	}
	if err := db.Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.GroupRun{ID: "daily", RoutineID: "daily", TriggerMessageID: group[0].ID}).Error; err != nil {
		t.Fatal(err)
	}
	if err := backfillMessageTypes(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Order("id").Find(&group).Error; err != nil {
		t.Fatal(err)
	}
	if group[0].Type != "routine" || group[1].Type != "normal" {
		t.Fatalf("unexpected group types: %v", group)
	}
	var types []string
	if err := db.Model(&models.BotMessage{}).Order("id").Pluck("type", &types).Error; err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"routine", "normal", "normal", "custom"} {
		if types[i] != want {
			t.Fatalf("message %d: got %q, want %q", i, types[i], want)
		}
	}
}
