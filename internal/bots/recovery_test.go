package bots

import (
	"context"
	"testing"
	"time"

	"project/internal/models"
)

type shutdownRuntime struct {
	testRuntime
	started chan struct{}
}

func (r *shutdownRuntime) Run(ctx context.Context, _ models.Bot, _ Bootstrap) error {
	close(r.started)
	<-ctx.Done()
	return ctx.Err()
}

func TestShutdownAndRestartSameRun(t *testing.T) {
	store := testStore(t)
	user := models.User{Username: "restart", Email: "restart@example.invalid"}
	if err := store.DB.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	bot, err := store.Create(user.ID, BotForm{Name: "Assistant"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.Enqueue(user.ID, bot.ID, "hello")
	if err != nil {
		t.Fatal(err)
	}
	first := &shutdownRuntime{started: make(chan struct{})}
	before := NewScheduler(store, &testModel{}, first, 1)
	before.Start()
	select {
	case <-first.started:
	case <-time.After(5 * time.Second):
		before.Close()
		t.Fatal("run did not start")
	}
	before.Close()
	next := &testRuntime{replayRejected: make(chan bool, 1)}
	after := NewScheduler(store, &testModel{}, next, 1)
	next.scheduler = after
	after.Start()
	defer after.Close()
	select {
	case <-next.replayRejected:
	case <-time.After(5 * time.Second):
		t.Fatal("run did not resume")
	}
	saved, err := store.Run(user.ID, bot.ID, run.ID)
	if err != nil || saved.Status != Completed || saved.RestartCount != 1 || saved.MessageID != run.MessageID {
		t.Fatalf("unexpected restarted run: %+v %v", saved, err)
	}
}

func TestRestartRecovery(t *testing.T) {
	store := testStore(t)
	db := store.DB
	bot := models.BotRun{ID: "bot", Status: Running, Claimed: true}
	group := models.GroupRun{ID: "group", Status: Running}
	child := models.GroupRun{ID: "linked", ParentRunID: bot.ID, Status: Running}
	cancelled := models.BotRun{ID: "stopped", Status: Cancelled}
	turn := models.GroupTurn{ID: "turn", RunID: group.ID, Status: Running}
	for _, row := range []any{&bot, &group, &child, &cancelled, &turn} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= maxRestartRetries+1; i++ {
		if err := db.Transaction(recoverRuns); err != nil {
			t.Fatal(err)
		}
		for _, row := range []any{&bot, &group, &child, &cancelled, &turn} {
			if err := db.First(row).Error; err != nil {
				t.Fatal(err)
			}
		}
		if cancelled.Status != Cancelled || turn.Status != Failed {
			t.Fatal("cancelled run or interrupted turn was replayed")
		}
		if i > maxRestartRetries {
			if bot.Status != Failed || group.Status != Failed || child.Status != Failed {
				t.Fatal("restart limit not enforced")
			}
			break
		}
		if bot.Status != Queued || bot.Claimed || group.Status != Queued || child.Status != Running || bot.RestartCount != i || group.RestartCount != i {
			t.Fatalf("unexpected recovery: %+v %+v %+v", bot, group, child)
		}
		for _, row := range []any{&bot, &group} {
			if err := db.Model(row).Update("status", Running).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
}
