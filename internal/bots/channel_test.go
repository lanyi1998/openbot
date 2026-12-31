package bots

import (
	"testing"
	"time"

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
	binding := models.ChannelBinding{ID: "binding", BotID: bot.ID, UserID: 1, Status: "connected"}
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
	var job models.ChannelDelivery
	if err = store.DB.Where("run_id = ?", run.ID).First(&job).Error; err != nil || job.ChannelReply != "phone reply" || job.ChannelID != binding.ID || job.ChannelRoute != "reply" {
		t.Fatal("missing or misrouted reply", job, err)
	}

	// A late completion after unbinding must not target a new account.
	if err = store.DB.Delete(&binding).Error; err != nil {
		t.Fatal(err)
	}
	if err = store.DB.Delete(&job).Error; err != nil {
		t.Fatal(err)
	}
	if err = store.DB.Model(&run).Update("status", Running).Error; err != nil {
		t.Fatal(err)
	}
	if err = NewScheduler(store, nil, nil, 1).finish(run, "late", llm.Usage{}); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err = store.DB.Model(&models.ChannelDelivery{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("restored delivery after unbind", err)
	}

}

func TestChannelFileOnlyReply(t *testing.T) {
	store := testStore(t)
	bot, err := store.Create(1, BotForm{Name: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	b := models.ChannelBinding{ID: "binding", BotID: bot.ID, UserID: 1, Status: "connected"}
	if err = store.DB.Create(&b).Error; err != nil {
		t.Fatal(err)
	}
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
	var job models.ChannelDelivery
	if err = store.DB.Where("run_id = ?", run.ID).First(&job).Error; err != nil || job.ChannelReply != "" {
		t.Fatal("file-only delivery lost", err)
	}
}

func TestRoutineChannelFanout(t *testing.T) {
	store := testStore(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	bot, err := store.Create(1, BotForm{Name: "owner"})
	check(err)
	routine, err := store.SaveRoutine(1, bot.ID, "", RoutineForm{Name: "Daily", Prompt: "Report", Cron: "*/5 * * * *", Enabled: true})
	check(err)
	check(store.Schedule(routine.NextRunAt.Add(time.Second)))
	var run models.BotRun
	check(store.DB.Where("routine_id = ?", routine.ID).First(&run).Error)
	check(store.DB.Model(&run).Update("status", Running).Error)
	// Resolve at completion, including connections created after the routine started.
	rows := []models.ChannelBinding{
		{ID: "wx", Kind: "weixin", UserID: 1, BotID: bot.ID, Status: "connected"},
		{ID: "tg", Kind: "telegram", UserID: 1, BotID: bot.ID, Status: "connected"},
		{ID: "paused", Kind: "paused", UserID: 1, BotID: bot.ID, Status: "paused"},
		{ID: "other", Kind: "weixin", UserID: 1, BotID: "other", Status: "connected"},
		{ID: "foreign", Kind: "foreign", UserID: 2, BotID: bot.ID, Status: "connected"},
	}
	check(store.DB.Create(&rows).Error)
	scheduler := NewScheduler(store, nil, nil, 1)
	check(scheduler.finish(run, "report", llm.Usage{}))
	var jobs []models.ChannelDelivery
	check(store.DB.Order("channel_id").Find(&jobs).Error)
	if len(jobs) != 2 || jobs[0].ChannelID != "tg" || jobs[1].ChannelID != "wx" {
		t.Fatal("wrong recipients", jobs)
	}
	for _, job := range jobs {
		if job.RunID != run.ID || job.ChannelReply != "report" || job.ChannelEvent != "" {
			t.Fatal("expected one proactive result per channel", job)
		}
	}
	var count int64
	check(store.DB.Model(&models.BotMessage{}).Where("run_id = ? AND role = ?", run.ID, "assistant").Count(&count).Error)
	if count != 1 {
		t.Fatal("unexpected number of timeline replies", count)
	}
	// A normal web message never broadcasts just because channels are enabled.
	web, err := store.Enqueue(1, bot.ID, "web")
	check(err)
	check(store.DB.Model(&web).Update("status", Running).Error)
	check(scheduler.finish(web, "private", llm.Usage{}))
	check(store.DB.Model(&models.ChannelDelivery{}).Count(&count).Error)
	if count != 2 {
		t.Fatal("web reply broadcast", count)
	}
	// Finishing while paused does not build a backlog for later resumption.
	check(store.DB.Model(&models.ChannelBinding{}).Where("user_id = ? AND bot_id = ?", 1, bot.ID).Update("status", "paused").Error)
	check(store.Schedule(routine.NextRunAt.Add(6 * time.Minute)))
	var next models.BotRun
	check(store.DB.Where("routine_id = ? AND status = ?", routine.ID, Queued).First(&next).Error)
	check(store.DB.Model(&next).Update("status", Running).Error)
	check(scheduler.finish(next, "web only", llm.Usage{}))
	check(store.DB.Model(&models.ChannelDelivery{}).Count(&count).Error)
	if count != 2 {
		t.Fatal("queued while paused", count)
	}
}
