package channels

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"project/internal/attachments"
	"project/internal/bots"
	"project/internal/models"
	"project/internal/storage/filestore"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type fakePlugin struct {
	sentFiles []string
	sends     int
	id        string
	proactive []string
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
	if text == "report" && state == "token" {
		p.proactive = append(p.proactive, route)
		return nil
	}
	if state != "token" || route != "context" || text != "answer" || id != p.id {
		return ErrExpired
	}
	p.sends++
	if p.sends == 1 {
		return errors.New("offline")
	}
	return nil
}

func (p *fakePlugin) SendFile(_ context.Context, state, route, id, name, mime string, data []byte) error {
	if state != "token" || route != "context" || string(data) != "result" || id == "" {
		return ErrExpired
	}
	p.sentFiles = append(p.sentFiles, name)
	if len(p.sentFiles) == 2 {
		return errors.New("retry")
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
	m := New(db, "key", func() {}, attachments.Service{Files: filestore.New(t.TempDir())}, map[string]Plugin{"test": p})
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
	push := func(id string) {
		t.Helper()
		job := models.ChannelDelivery{ChannelID: b.ID, RunID: id, UserID: b.UserID, BotID: b.BotID, ChannelReply: "report", DeliveryAt: time.Now()}
		check(db.Create(&job).Error)
		check(m.sendNext(ctx, b, p, "token"))
		check(m.sendNext(ctx, b, p, "token"))
	}
	push("before-first-chat")
	downloads := 0
	event := Message{ID: "e", Route: "context", Files: []Attachment{{Name: "input.pdf", Fetch: func(context.Context) ([]byte, error) { downloads++; return []byte("input"), nil }}}}
	check(m.accept(ctx, b, []Message{event, event}, "next"))
	if err = m.accept(ctx, b, []Message{{ID: "late", Text: "replay"}}, "old"); err == nil {
		t.Fatal("stale cursor accepted")
	}
	push("after-chat")
	if len(p.proactive) != 2 || p.proactive[0] != "" || p.proactive[1] != "context" {
		t.Fatal("wrong proactive contexts", p.proactive)
	}
	var runs []models.BotRun
	check(db.Find(&runs).Error)
	if len(runs) != 1 || runs[0].ChannelRoute == "context" {
		t.Fatal("wrong event count or exposed route")
	}
	run := runs[0]
	p.id = run.ID
	store := bots.Store{DB: db}
	inputs, err := store.RunAttachments(run)
	check(err)
	if downloads != 1 || len(inputs) != 1 || inputs[0].Name != "input.pdf" {
		t.Fatal("missing or duplicated inbound file", inputs)
	}
	check(db.Model(&run).Update("status", bots.Running).Error)
	for _, name := range []string{"first.pdf", "second.pdf"} {
		file, err := m.files.Save(ctx, 1, bot.ID, name, strings.NewReader("result"))
		check(err)
		check(store.PublishAttachment(run, file))
	}
	job := models.ChannelDelivery{ChannelID: b.ID, RunID: run.ID, UserID: b.UserID, BotID: b.BotID, ChannelEvent: *run.ChannelEvent, ChannelRoute: run.ChannelRoute, ChannelReply: "answer", DeliveryAt: time.Now()}
	check(db.Create(&job).Error)
	change("pause")
	check(m.sendNext(ctx, b, p, "token"))
	if p.sends != 0 {
		t.Fatal("delivered while paused")
	}
	change("resume")
	if err = m.sendNext(ctx, b, p, "token"); err == nil || p.sends != 0 {
		t.Fatalf("first delivery %v %d", err, p.sends)
	}
	check(db.Model(&job).Update("delivery_at", time.Now().Add(-time.Second)).Error)
	if err = m.sendNext(ctx, b, p, "token"); err == nil || p.sends != 1 {
		t.Fatal("expected text retry", err)
	}
	check(db.Model(&job).Update("delivery_at", time.Now().Add(-time.Second)).Error)
	check(m.sendNext(ctx, b, p, "token"))
	check(m.sendNext(ctx, b, p, "token"))
	if strings.Join(p.sentFiles, ",") != "first.pdf,second.pdf,second.pdf" {
		t.Fatal("incorrect attachment progress", p.sentFiles)
	}
	if p.sends != 2 {
		t.Fatal("reply was lost or duplicated")
	}
	check(db.First(&b).Error)
	bad := Message{ID: "invalid", Text: "do not run", Route: "context", Files: []Attachment{
		{Name: "bad.pdf", Fetch: func(context.Context) ([]byte, error) { return nil, attachments.ErrInvalid }},
	}}
	good := Message{ID: "later", Text: "next", Route: "context", Files: []Attachment{{Fetch: func(context.Context) ([]byte, error) { return []byte("\x89PNG\r\n\x1a\n"), nil }}}}
	check(m.accept(ctx, b, []Message{bad, good}, "after"))
	var rejected, queued models.BotRun
	check(db.Where("channel_event = ?", digest(b.ID, bad.ID)).First(&rejected).Error)
	check(db.Where("channel_event = ?", digest(b.ID, good.ID)).First(&queued).Error)
	if rejected.Status != bots.Failed || db.Where("run_id = ?", rejected.ID).First(&models.ChannelDelivery{}).Error != nil || queued.Status != bots.Queued {
		t.Fatal("invalid media blocked subsequent messages or started inference")
	}
	received, err := store.RunAttachments(queued)
	check(err)
	if len(received) != 1 || received[0].Name != "image.png" || received[0].ContentType != "image/png" {
		t.Fatal("image type not preserved", received)
	}
	change("unbind")
	var pendingCount int64
	check(db.Model(&models.ChannelDelivery{}).Count(&pendingCount).Error)
	if pendingCount != 0 {
		t.Fatal("delivery retained after unbind")
	}

	var count int64
	check(db.Model(&models.ChannelBinding{}).Count(&count).Error)
	if count != 0 {
		t.Fatal("credential retained")
	}
}

type chunkPlugin struct {
	fakePlugin
	calls []string
}

func (*chunkPlugin) SplitText(content string) []string { return strings.Split(content, "|") }

func (p *chunkPlugin) Send(_ context.Context, _, _, id, text string) error {
	p.calls = append(p.calls, id+":"+text)
	if len(p.calls) == 2 {
		return &RetryAfter{Delay: time.Minute}
	}
	return nil
}

func TestMultipartTextRetry(t *testing.T) {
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
	defer sql.Close()
	sql.SetMaxOpenConns(1)
	check(db.AutoMigrate(&models.ChannelBinding{}, &models.ChannelDelivery{}, &models.BotMessage{}, &models.BotAttachment{}))
	b := models.ChannelBinding{ID: "bound", Kind: "test", UserID: 1, BotID: "bot", Status: "connected"}
	check(db.Create(&b).Error)
	job := models.ChannelDelivery{ChannelID: b.ID, RunID: "run", UserID: 1, BotID: b.BotID, ChannelReply: "one|two|three", DeliveryAt: time.Now()}
	check(db.Create(&job).Error)
	p := &chunkPlugin{}
	m := New(db, "key", func() {}, attachments.Service{}, map[string]Plugin{"test": p})
	ctx := context.Background()
	start := time.Now()
	var retry *RetryAfter
	if err = m.sendNext(ctx, b, p, "state"); !errors.As(err, &retry) {
		t.Fatal("not rate limited", err)
	}
	check(db.First(&job).Error)
	if job.DeliveryPart != 1 || job.DeliveryAt.Before(start.Add(time.Minute)) {
		t.Fatal("missing retry checkpoint", job)
	}
	check(m.sendNext(ctx, b, p, "state"))
	check(db.Model(&job).Update("delivery_at", time.Now().Add(-time.Second)).Error)
	check(m.sendNext(ctx, b, p, "state"))
	if strings.Join(p.calls, ",") != "run-0:one,run-1:two,run-1:two,run-2:three" {
		t.Fatal(p.calls)
	}
}

func TestPendingCredentialsExpire(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sql.Close()
	if err = db.AutoMigrate(&models.ChannelBinding{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old := now.Add(-time.Minute)
	fresh := now.Add(time.Minute)
	first, second := "first", "second"
	records := []models.ChannelBinding{
		{ID: "expired", BotID: "first", Kind: "test", Status: "confirm", ExpiresAt: &old, Secret: "pending", Account: &first},
		{ID: "waiting", BotID: "second", Kind: "test", Status: "waiting", ExpiresAt: &fresh, Secret: "pending", Account: &second},
		{ID: "live", BotID: "third", Kind: "test", Status: "connected", Secret: "session"},
	}
	if err = db.Create(&records).Error; err != nil {
		t.Fatal(err)
	}
	if err = expireChallenges(db, now); err != nil {
		t.Fatal(err)
	}
	var rows []models.ChannelBinding
	if err = db.Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].Secret != "" || rows[0].Account != nil || rows[0].Status != "expired" || rows[1].Secret != "session" || rows[2].Secret != "pending" {
		t.Fatal("incorrect challenge cleanup")
	}
}
