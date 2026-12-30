package channels

import (
	"context"
	"errors"
	"testing"
	"time"

	"project/internal/bots"
	"project/internal/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type fakePlugin struct {
	sends int
	id    string
}

func (*fakePlugin) Name() string { return "test" }
func (*fakePlugin) Login(_ context.Context, state, code string) (Login, error) {
	if state == "" {
		return Login{Status: "waiting", QR: "qr", State: "ticket"}, nil
	}
	if state != "ticket" {
		return Login{}, ErrExpired
	}
	return Login{Account: "account", State: "token"}, nil
}
func (*fakePlugin) Receive(context.Context, string, string) ([]Message, string, error) {
	return nil, "", nil
}
func (p *fakePlugin) Send(_ context.Context, state, route, id, text string) error {
	if state != "token" || route != "context" || text != "answer" || id != p.id {
		return ErrExpired
	}
	p.sends++
	if p.sends == 1 {
		return errors.New("offline")
	}
	return nil
}

func TestChannelLifecycle(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(err)
	sql, err := db.DB()
	check(err)
	sql.SetMaxOpenConns(1)
	defer sql.Close()
	check(db.AutoMigrate(models.Models...))
	bot, err := (bots.Store{DB: db}).Create(1, bots.BotForm{Name: "personal"})
	check(err)
	p := &fakePlugin{}
	m := New(db, "key", func() {}, map[string]Plugin{"test": p})
	ctx := context.Background()
	v, err := m.Change(ctx, 1, bot.ID, "test", "", "bind", "")
	check(err)
	if v.QR != "qr" {
		t.Fatal(v)
	}
	if _, err = m.Change(ctx, 2, bot.ID, "test", v.ID, "poll", ""); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("wrong owner: %v", err)
	}
	change := func(action string) {
		t.Helper()
		v, err = m.Change(ctx, 1, bot.ID, "test", v.ID, action, "")
		check(err)
	}
	change("poll")
	listed, err := m.List(1, bot.ID)
	check(err)
	if len(listed) != 1 || listed[0].ID != v.ID || listed[0].Status != "connected" {
		t.Fatalf("unexpected status: %+v", listed)
	}
	other, err := (bots.Store{DB: db}).Create(1, bots.BotForm{Name: "second"})
	check(err)
	pending, err := m.Change(ctx, 1, other.ID, "test", "", "bind", "")
	check(err)
	if _, err = m.Change(ctx, 1, other.ID, "test", pending.ID, "poll", ""); !errors.Is(err, bots.ErrConflict) {
		t.Fatal("same account linked twice", err)
	}
	_, err = m.Change(ctx, 1, other.ID, "test", pending.ID, "unbind", "")
	check(err)
	var b models.ChannelBinding
	check(db.First(&b).Error)
	if b.Secret == "token" || b.Status != "connected" {
		t.Fatal("invalid binding")
	}
	event := Message{ID: "e", Text: "question", Route: "context"}
	check(m.accept(b, []Message{event, event}, "next"))
	if err = m.accept(b, []Message{{ID: "late", Text: "replay"}}, "old"); err == nil {
		t.Fatal("stale cursor accepted")
	}
	var runs []models.BotRun
	check(db.Find(&runs).Error)
	if len(runs) != 1 || runs[0].ChannelRoute == "context" {
		t.Fatal("wrong event count or exposed route")
	}
	run := runs[0]
	p.id = run.ID
	now := time.Now()
	check(db.Model(&run).Updates(map[string]any{"status": bots.Completed, "finished_at": now, "delivery_at": now, "channel_reply": "answer"}).Error)
	change("pause")
	check(m.sendNext(ctx, b, p, "token"))
	if p.sends != 0 {
		t.Fatal("delivered while paused")
	}
	change("resume")
	if err = m.sendNext(ctx, b, p, "token"); err == nil || p.sends != 1 {
		t.Fatalf("first delivery %v %d", err, p.sends)
	}
	check(db.Model(&run).Update("delivery_at", time.Now().Add(-time.Second)).Error)
	check(m.sendNext(ctx, b, p, "token"))
	check(m.sendNext(ctx, b, p, "token"))
	if p.sends != 2 {
		t.Fatal("reply was lost or duplicated")
	}
	change("unbind")

	var count int64
	check(db.Model(&models.ChannelBinding{}).Count(&count).Error)
	if count != 0 {
		t.Fatal("credential retained")
	}
}
