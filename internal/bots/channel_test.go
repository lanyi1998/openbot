package bots

import (
	"testing"

	"project/internal/llm"
	"project/internal/models"

	"gorm.io/gorm"
)

func TestChannelReplyIsolation(t *testing.T) {
	store := testStore(t)
	bot, err := store.Create(1, BotForm{Name: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	binding := models.ChannelBinding{ID: "binding", BotID: bot.ID, UserID: 1}
	if err = store.DB.Create(&binding).Error; err != nil {
		t.Fatal(err)
	}
	if err = store.DB.Transaction(func(tx *gorm.DB) error {
		return EnqueueChannel(tx, binding, ChannelInput{Event: "event", Route: "reply", Text: "phone"})
	}); err != nil {
		t.Fatal(err)
	}
	var run models.BotRun
	if err = store.DB.Where("channel_id = ?", binding.ID).First(&run).Error; err != nil {
		t.Fatal(err)
	}
	if err = store.DB.Model(&run).Update("status", Running).Error; err != nil {
		t.Fatal(err)
	}
	web, err := store.Enqueue(1, bot.ID, "web")
	if err != nil || web.ID == run.ID || web.ChannelID != "" {
		t.Fatalf("mixed delivery: %v %v", web, err)
	}
	if err = NewScheduler(store, nil, nil, 1).finish(run, "phone reply", llm.Usage{}); err != nil {
		t.Fatal(err)
	}
	result, err := store.Run(1, bot.ID, run.ID)
	if err != nil || result.ChannelReply != "phone reply" || result.DeliveryAt == nil {
		t.Fatalf("missing delivery: %v %v", result, err)
	}

	// Unbinding a running job erases its route before completion.
	if err = store.DB.Model(&result).Updates(map[string]any{"status": Running, "channel_route": "", "channel_reply": "", "delivery_at": nil}).Error; err != nil {
		t.Fatal(err)
	}
	if err = NewScheduler(store, nil, nil, 1).finish(run, "late", llm.Usage{}); err != nil {
		t.Fatal(err)
	}
	late, err := store.Run(1, bot.ID, run.ID)
	if err != nil || late.DeliveryAt != nil || late.ChannelReply != "" {
		t.Fatal("delivery restored after unbind", err)
	}
}

func TestChannelFileOnlyReply(t *testing.T) {
	store := testStore(t)
	bot, err := store.Create(1, BotForm{Name: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	b := models.ChannelBinding{ID: "binding", BotID: bot.ID, UserID: 1}
	if err = store.DB.Transaction(func(tx *gorm.DB) error {
		return EnqueueChannel(tx, b, ChannelInput{Event: "event", Route: "route", Text: "send file"})
	}); err != nil {
		t.Fatal(err)
	}
	var run models.BotRun
	if err = store.DB.Where("channel_id = ?", b.ID).First(&run).Error; err != nil {
		t.Fatal(err)
	}
	if err = store.DB.Model(&run).Update("status", Running).Error; err != nil {
		t.Fatal(err)
	}
	if err = store.PublishAttachment(run, models.BotAttachment{ID: "doc", Name: "output.pdf", BotID: bot.ID, UserID: 1, ContentType: "application/pdf"}); err != nil {
		t.Fatal(err)
	}
	if err = NewScheduler(store, nil, nil, 1).finish(run, "", llm.Usage{}); err != nil {
		t.Fatal(err)
	}
	result, err := store.Run(1, bot.ID, run.ID)
	if err != nil || result.DeliveryAt == nil || result.ChannelReply != "" {
		t.Fatal("file-only reply was dropped", err)
	}
}
