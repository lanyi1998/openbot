package bots

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"project/internal/llm"
	"project/internal/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func testStore(t *testing.T) Store {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(models.Models...); err != nil {
		t.Fatal(err)
	}
	return Store{DB: db}
}

func TestRoutineUserTimeZone(t *testing.T) {
	store := testStore(t)
	user := models.User{Email: "timezone@example.invalid", TimeZone: "Asia/Shanghai"}
	if err := store.DB.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		id, cron string
		hour     int
	}{
		{"", "0 9 * * *", 1},
		{"", "CRON_TZ=Asia/Tokyo 0 10 * * *", 1},
		{"existing", "0 9 * * *", 9},
	} {
		expression, err := store.routineCron(user.ID, test.id, test.cron)
		if err != nil {
			t.Fatal(err)
		}
		next, err := nextRoutineTime(expression, 0, now)
		if err != nil || !next.Equal(now.Add(time.Duration(test.hour)*time.Hour)) {
			t.Fatalf("%s: unexpected next run %v, %v", expression, next, err)
		}
	}
}

func TestGroupRoutineMessageType(t *testing.T) {
	store := testStore(t)
	group := models.GroupChat{ID: "team", UserID: 10, Name: "Team"}
	if err := store.DB.Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	routine := models.GroupRoutine{ID: "daily", UserID: group.UserID, GroupID: group.ID, Name: "Daily", Prompt: "Report", Enabled: true, IntervalMinutes: 5, NextRunAt: time.Now()}
	if err := store.DB.Create(&routine).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Schedule(routine.NextRunAt.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	messages, err := store.GroupMessages(group.UserID, group.ID, 0)
	if err != nil || len(messages) != 1 || messages[0].Type != models.MessageTypeRoutine {
		t.Fatalf("unexpected scheduled group messages: %v %v", messages, err)
	}
}

func TestTenantIsolationAndDurableRoutine(t *testing.T) {
	store := testStore(t)
	bot, err := store.Create(10, BotForm{Name: "Research"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.Create(20, BotForm{Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	if bots, err := store.List(20); err != nil || len(bots) != 1 || bots[0].ID != other.ID {
		t.Fatalf("unexpected user bots: %v %v", bots, err)
	}
	if _, err := store.Bot(20, bot.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross tenant Get: %v", err)
	}
	if _, err := store.Enqueue(20, bot.ID, "cross tenant request"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross tenant enqueue: %v", err)
	}
	run, err := store.Enqueue(10, bot.ID, "[Routine: Daily]\nReport")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Run(20, bot.ID, run.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross tenant run: %v", err)
	}
	if err := store.Remember(10, bot.ID, "format", "Concise"); err != nil {
		t.Fatal(err)
	}
	if err := store.Remember(10, bot.ID, "format", "Detailed"); err != nil {
		t.Fatal(err)
	}
	memories, err := store.Memories(10, bot.ID)
	if err != nil || len(memories) != 1 || memories[0].Content != "Detailed" {
		t.Fatalf("memory: %v %v", memories, err)
	}
	if err := store.Forget(20, bot.ID, memories[0].ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross tenant forget: %v", err)
	}
	routine, err := store.SaveRoutine(10, bot.ID, "", RoutineForm{Name: "Daily", Prompt: "Report", Cron: "*/5 * * * *", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Schedule(routine.NextRunAt.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := store.Schedule(routine.NextRunAt.Add(6 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	runs, err := store.Runs(10, bot.ID)
	if err != nil || len(runs) != 2 {
		t.Fatalf("routine duplicate: %v %v", runs, err)
	}
	messages, err := store.Timeline(10, bot.ID, 0)
	if err != nil || len(messages) != 2 || messages[0].Type != models.MessageTypeNormal || messages[1].Type != models.MessageTypeRoutine {
		t.Fatalf("unexpected message types: %v %v", messages, err)
	}
	if err := store.MarkDeleting(20, bot.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross tenant delete: %v", err)
	}
	if err := store.MarkDeleting(10, bot.ID); err != nil {
		t.Fatal(err)
	}
	service := models.MCPServer{ID: "shared-service", Name: "Shared service"}
	if err := store.DB.Create(&service).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.Remove(bot); err != nil {
		t.Fatal(err)
	}
	if err := store.DB.First(&service, "id = ?", service.ID).Error; err != nil {
		t.Fatal("deleting a Bot removed a shared service", err)
	}
	var count int64
	if err := store.DB.Model(&models.BotRun{}).Where("bot_id = ?", bot.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("run cleanup: %d %v", count, err)
	}
	if _, err := store.Bot(20, other.ID); err != nil {
		t.Fatal(err)
	}
}

type testModel struct {
	inputs     [][]llm.Message
	sessionIDs []string
	maxTokens  []int
}

func (m *testModel) Complete(ctx context.Context, in []llm.Message, maxTokens int) (string, llm.Usage, error) {
	m.inputs = append(m.inputs, in)
	m.sessionIDs = append(m.sessionIDs, llm.SessionID(ctx))
	m.maxTokens = append(m.maxTokens, maxTokens)
	return "answer", llm.Usage{Input: 4, Output: 2}, nil
}

type testRuntime struct {
	scheduler      *Scheduler
	replayRejected chan bool
}

func (r *testRuntime) Recover(context.Context) error            { return nil }
func (r *testRuntime) Delete(context.Context, models.Bot) error { return nil }
func (r *testRuntime) Run(ctx context.Context, _ models.Bot, boot Bootstrap) error {
	runID := strings.Split(boot.URL, "/")[5]
	if err := r.scheduler.Execute(ctx, runID, boot.Token, nil); err != nil {
		return err
	}
	r.replayRejected <- errors.Is(r.scheduler.Execute(ctx, runID, boot.Token, nil), ErrUnauthorized)
	return nil
}

func TestSchedulerPersistsReplyAndRevokesRunCredential(t *testing.T) {
	store := testStore(t)
	user := models.User{Username: "tester", Email: "tester@example.invalid"}
	if err := store.DB.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	bot, err := store.Create(user.ID, BotForm{Name: "Assistant"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.Enqueue(user.ID, bot.ID, "first")
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Enqueue(user.ID, bot.ID, "second")
	if err != nil {
		t.Fatal(err)
	}
	model := &testModel{}
	runtime := &testRuntime{replayRejected: make(chan bool, 2)}
	scheduler := NewScheduler(store, model, runtime, 2)
	runtime.scheduler = scheduler
	scheduler.Start()
	defer scheduler.Close()
	for i := 0; i < 2; i++ {
		select {
		case rejected := <-runtime.replayRejected:
			if !rejected {
				t.Fatal("replayed run token accepted")
			}
		case <-time.After(6 * time.Second):
			t.Fatal("run did not complete")
		}
		scheduler.Wake()
	}
	for _, id := range []string{first.ID, second.ID} {
		run, err := store.Run(user.ID, bot.ID, id)
		if err != nil || run.Status != Completed || run.InputTokens != 4 || run.OutputTokens != 2 {
			t.Fatalf("run result: %+v %v", run, err)
		}
	}
	input := model.inputs[1]
	if len(input) != 4 || input[1].Content != "first" || input[2].Content != "answer" || input[3].Content != "second" {
		t.Fatalf("unexpected context order: %+v", input)
	}
	if len(model.sessionIDs) != 2 || model.sessionIDs[0] != bot.ID || model.sessionIDs[1] != bot.ID {
		t.Fatalf("session ID changed between Bot runs: %v", model.sessionIDs)
	}
	if len(model.maxTokens) != 2 || model.maxTokens[0] != 65536 || model.maxTokens[1] != 65536 {
		t.Fatalf("unexpected model output limits: %v", model.maxTokens)
	}
}

type memoryModel struct{ calls int }

func (m *memoryModel) Complete(context.Context, []llm.Message, int) (string, llm.Usage, error) {
	return "", llm.Usage{}, errors.New("unexpected plain completion")
}
func (m *memoryModel) Chat(_ context.Context, messages []llm.Message, tools []llm.Tool, maxTokens int) (llm.Message, llm.Usage, error) {
	if maxTokens != 65536 {
		return llm.Message{}, llm.Usage{}, fmt.Errorf("unexpected model output limit: %d", maxTokens)
	}
	m.calls++
	if m.calls == 1 {
		var call llm.ToolCall
		call.ID = "remember-1"
		call.Type = "function"
		call.Function.Name = "save_memory"
		call.Function.Arguments = `{"topic":"format","content":"Use concise reports"}`
		return llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{call}}, llm.Usage{Input: 1, Output: 1}, nil
	}
	return llm.Message{Role: "assistant", Content: "Remembered."}, llm.Usage{Input: 1, Output: 1}, nil
}

func TestMemoryToolPersistsAndRecordsCall(t *testing.T) {
	store := testStore(t)
	bot, err := store.Create(10, BotForm{Name: "Reporter"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.Enqueue(10, bot.ID, "Remember to use concise reports")
	if err != nil {
		t.Fatal(err)
	}
	scheduler := NewScheduler(store, &memoryModel{}, nil, 1)
	reply, usage, err := scheduler.reply(context.Background(), run, []llm.Message{{Role: "user", Content: "Remember to use concise reports"}})
	if err != nil || reply != "Remembered." || usage.Input != 2 {
		t.Fatalf("reply %q %+v %v", reply, usage, err)
	}
	memories, err := store.Memories(10, bot.ID)
	if err != nil || len(memories) != 1 || memories[0].Topic != "format" {
		t.Fatalf("memory: %v %v", memories, err)
	}
	events, err := store.ToolEvents(10, bot.ID, run.ID)
	if err != nil || len(events) != 1 || events[0].Status != Completed {
		t.Fatalf("tool events: %v %v", events, err)
	}
	if _, err := store.ToolEvents(20, bot.ID, run.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross tenant tool events: %v", err)
	}
}

func TestRecallFindsOlderRelevantChineseMemory(t *testing.T) {
	store := testStore(t)
	bot, err := store.Create(10, BotForm{Name: "Researcher"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Remember(10, bot.ID, "报告格式", "行业情报需要中文摘要"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 15; i++ {
		if err := store.Remember(10, bot.ID, fmt.Sprintf("unrelated-%d", i), "general information"); err != nil {
			t.Fatal(err)
		}
	}
	memories, err := store.recall(10, bot.ID, "准备行业情报报告")
	if err != nil || len(memories) != 12 || memories[0].Topic != "报告格式" {
		t.Fatalf("recall: %v %v", memories, err)
	}
	memories, err = store.recall(20, bot.ID, "行业情报")
	if err != nil || len(memories) != 0 {
		t.Fatalf("cross-tenant recall: %v %v", memories, err)
	}
}

func TestModelBudgetSupports512K(t *testing.T) {
	store := testStore(t)
	if err := store.DB.Create(&models.LLMSettings{ID: 1, IsDefault: true, ContextChars: llm.DefaultContextChars}).Error; err != nil {
		t.Fatal(err)
	}
	model := llm.Client{DB: store.DB}
	if got := modelBudget(model); got != llm.DefaultContextChars {
		t.Fatalf("configured default context budget = %d", got)
	}
	if got := modelBudget(&testModel{}); got != llm.DefaultContextChars {
		t.Fatalf("fallback context budget = %d", got)
	}
}

type budgetModel struct{ summaries int }

func (*budgetModel) ContextBudget() int { return 8000 }
func (m *budgetModel) Complete(_ context.Context, messages []llm.Message, _ int) (string, llm.Usage, error) {
	m.summaries++
	return "Previous conversations summarized", llm.Usage{Input: 20, Output: 5}, nil
}
func TestConversationCompactsToConfiguredBudget(t *testing.T) {
	store := testStore(t)
	bot, err := store.Create(10, BotForm{Name: "Long running"})
	if err != nil {
		t.Fatal(err)
	}
	scheduler := NewScheduler(store, nil, nil, 1)
	for i := 0; i < 6; i++ {
		run, err := store.Enqueue(10, bot.ID, strings.Repeat("长对话", 1000))
		if err != nil {
			t.Fatal(err)
		}
		if err := store.DB.Model(&run).Update("status", Running).Error; err != nil {
			t.Fatal(err)
		}
		if err := scheduler.finish(run, strings.Repeat("处理结果", 600), llm.Usage{}); err != nil {
			t.Fatal(err)
		}
	}
	run, err := store.Enqueue(10, bot.ID, "现在继续执行任务")
	if err != nil {
		t.Fatal(err)
	}
	model := &budgetModel{}
	context, usage, err := store.context(context.Background(), model, bot, run, nil)
	if err != nil || model.summaries == 0 || usage.Input == 0 {
		t.Fatalf("compaction: %v %d %+v", err, model.summaries, usage)
	}
	if messageChars(context) > model.ContextBudget() || context[len(context)-1].Content != "现在继续执行任务" {
		t.Fatal("context budget or current input lost")
	}
	fresh, err := store.Bot(10, bot.ID)
	if err != nil || fresh.SummaryThrough == 0 || fresh.Summary == "" {
		t.Fatal("summary not persisted")
	}
}

type summaryModel struct {
	budgetModel
	response llm.Message
}

func (m *summaryModel) Chat(_ context.Context, _ []llm.Message, tools []llm.Tool, limit int) (llm.Message, llm.Usage, error) {
	m.summaries++
	if limit != 0 || len(tools) != 0 {
		return llm.Message{}, llm.Usage{}, fmt.Errorf("unexpected summary limit=%d tools=%d", limit, len(tools))
	}
	return m.response, llm.Usage{Input: 1946, Output: 1500}, nil
}

func TestSummaryRequiresCompleteText(t *testing.T) {
	store := testStore(t)
	bot, err := store.Create(10, BotForm{Name: "Summary"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.Enqueue(10, bot.ID, "prior question")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.DB.Model(&run).Update("status", Running).Error; err != nil {
		t.Fatal(err)
	}
	if err := NewScheduler(store, nil, nil, 1).finish(run, "answer", llm.Usage{}); err != nil {
		t.Fatal(err)
	}
	next, err := store.Enqueue(10, bot.ID, "continue")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		message llm.Message
		want    string
	}{
		{llm.Message{FinishReason: "length"}, "incomplete"},
		{llm.Message{FinishReason: "length", Content: "partial"}, "incomplete"},
		{llm.Message{FinishReason: "stop", Content: "  "}, "empty response"},
		{llm.Message{FinishReason: "stop", Content: "text", ToolCalls: []llm.ToolCall{{}}}, "invalid conversation summary"},
		{llm.Message{Content: "text"}, "invalid conversation summary"},
	} {
		model := &summaryModel{response: tc.message}
		_, _, usage, err := store.compact(context.Background(), model, bot, next, nil, 8000, 6000)
		if err == nil || !strings.Contains(err.Error(), tc.want) || model.summaries != 1 || usage.Output != 1500 {
			t.Fatalf("summary failure: %v calls=%d usage=%+v", err, model.summaries, usage)
		}
		fresh, err := store.Bot(10, bot.ID)
		if err != nil || fresh.SummaryThrough != 0 || fresh.Summary != "" {
			t.Fatalf("failed summary advanced history: %v", err)
		}
	}
	full := strings.Repeat("摘", 4100) + "结尾"
	model := &summaryModel{response: llm.Message{FinishReason: "stop", Content: full}}
	if err := store.DB.Model(&next).Update("status", Running).Error; err != nil {
		t.Fatal(err)
	}
	if err := NewScheduler(store, nil, nil, 1).finish(next, "second answer", llm.Usage{}); err != nil {
		t.Fatal(err)
	}
	current, err := store.Enqueue(10, bot.ID, "third question")
	if err != nil {
		t.Fatal(err)
	}
	// The second turn fits until the first summary is generated.
	recent := []transcriptEntry{{MessageID: next.MessageID, Content: strings.Repeat("x", 2000)}}
	fresh, selected, _, err := store.compact(context.Background(), model, bot, current, recent, 8000, 6000)
	if err != nil || fresh.Summary != full || fresh.SummaryThrough != next.MessageID || len(selected) != 0 || model.summaries != 2 {
		t.Fatalf("summary lost or skipped displaced turn: %v", err)
	}
	messages, _, err := store.context(context.Background(), model, fresh, current, nil)
	if err != nil || !strings.Contains(messages[0].Content, full) || messageChars(messages) > 8000 {
		t.Fatalf("summary context: %v", err)
	}
}
