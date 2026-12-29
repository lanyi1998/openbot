package bots

import (
	"context"
	"errors"
	"testing"

	"project/internal/llm"
)

type progressiveModel struct {
	t     *testing.T
	sub   *StreamSubscription
	calls int
}

func (m *progressiveModel) Complete(context.Context, []llm.Message, int) (string, llm.Usage, error) {
	return "", llm.Usage{}, errors.New("unexpected completion")
}

func (m *progressiveModel) Chat(context.Context, []llm.Message, []llm.Tool, int) (llm.Message, llm.Usage, error) {
	return llm.Message{}, llm.Usage{}, errors.New("unexpected non-streaming reply")
}

func (m *progressiveModel) ChatStream(_ context.Context, _ []llm.Message, _ []llm.Tool, _ int, onDelta func(string)) (llm.Message, llm.Usage, error) {
	m.calls++
	usage := llm.Usage{Input: 1, Output: 1}
	checkText := func(want string) {
		m.t.Helper()
		text, done, _ := m.sub.Snapshot()
		if done || text != want {
			m.t.Fatalf("stream text = %q, done = %t; want %q", text, done, want)
		}
	}
	switch m.calls {
	case 1:
		onDelta("I'll check ")
		onDelta("the details.")
		checkText("I'll check the details.")
		var call llm.ToolCall
		call.ID, call.Type = "stream-tool", "function"
		call.Function.Name = "save_memory"
		call.Function.Arguments = `{"topic":"format","content":"Concise replies"}`
		return llm.Message{Role: "assistant", Content: "I'll check the details.", ToolCalls: []llm.ToolCall{call}}, usage, nil
	case 2:
		checkText("I'll check the details.")
		onDelta("Working on it.")
		return llm.Message{}, usage, llm.MarkRetryable(errors.New("interrupted stream"))
	case 3:
		checkText("I'll check the details.\n\nWorking on it.")
		onDelta("Done.")
		return llm.Message{Role: "assistant", Content: "Done."}, usage, nil
	default:
		m.t.Fatal("unexpected extra model request")
		return llm.Message{}, llm.Usage{}, nil
	}
}

func TestReplyRetainsTextAcrossToolsAndRetries(t *testing.T) {
	store := testStore(t)
	bot, err := store.Create(10, BotForm{Name: "Progress Bot"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.Enqueue(10, bot.ID, "Please check")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.DB.Model(&run).Update("status", Running).Error; err != nil {
		t.Fatal(err)
	}
	model := &progressiveModel{t: t}
	scheduler := NewScheduler(store, model, nil, 1)
	model.sub = scheduler.Subscribe(run.ID)
	defer model.sub.Close()
	reply, usage, err := scheduler.reply(context.Background(), run, []llm.Message{{Role: "user", Content: "Please check"}})
	want := "I'll check the details.\n\nWorking on it.\n\nDone."
	if err != nil || reply != want || model.calls != 3 || usage.Output != 3 {
		t.Fatalf("reply %q, usage %+v, calls %d, err %v", reply, usage, model.calls, err)
	}
	if err := scheduler.finish(run, reply, usage); err != nil {
		t.Fatal(err)
	}
	text, done, status := model.sub.Snapshot()
	if text != want || !done || status != Completed {
		t.Fatalf("final stream %q, %t, %s", text, done, status)
	}
	messages, err := store.Timeline(run.UserID, run.BotID, 0)
	if err != nil || len(messages) != 2 || messages[1].Content != want {
		t.Fatalf("persisted messages: %+v, %v", messages, err)
	}
}

func TestTerminalRunPreservesVisibleText(t *testing.T) {
	for _, status := range []string{Failed, Cancelled} {
		t.Run(status, func(t *testing.T) {
			store := testStore(t)
			bot, err := store.Create(10, BotForm{Name: "Progress Bot"})
			if err != nil {
				t.Fatal(err)
			}
			run, err := store.Enqueue(10, bot.ID, "Please check")
			if err != nil {
				t.Fatal(err)
			}
			if err := store.DB.Model(&run).Update("status", Running).Error; err != nil {
				t.Fatal(err)
			}
			scheduler := NewScheduler(store, nil, nil, 1)
			sub := scheduler.Subscribe(run.ID)
			defer sub.Close()
			write := scheduler.Streams.Writer(run.ID)
			write("Visible progress")
			if status == Failed {
				scheduler.failWithUsage(run, "LLM request failed", "Model request", llm.ErrUnavailable, llm.Usage{})
			} else if err := scheduler.Cancel(run.UserID, run.BotID, run.ID); err != nil {
				t.Fatal(err)
			}
			write("late delta")
			text, done, streamStatus := sub.Snapshot()
			if text != "Visible progress" || !done || streamStatus != status {
				t.Fatalf("terminal stream %q, %t, %s", text, done, streamStatus)
			}
			messages, err := store.Timeline(run.UserID, run.BotID, 0)
			if err != nil || len(messages) < 2 || messages[1].Role != "assistant" || messages[1].Content != text {
				t.Fatalf("persisted messages: %+v, %v", messages, err)
			}
			next, err := store.Enqueue(bot.UserID, bot.ID, "Discuss the plan first")
			if err != nil {
				t.Fatal(err)
			}
			history, _, err := store.context(context.Background(), &budgetModel{}, bot, next, nil)
			if err != nil {
				t.Fatal(err)
			}
			if status == Failed {
				if len(history) != 2 {
					t.Fatalf("failed run in context: %+v", history)
				}
				return
			}
			if len(history) != 4 || history[1].Role != "user" || history[1].Content != "Please check" ||
				history[2].Role != "assistant" || history[2].Content != text+stoppedTurnNote ||
				history[3].Content != "Discuss the plan first" {
				t.Fatalf("unexpected context after stop: %+v", history)
			}
			older, err := store.historyBatch(bot, next, next.MessageID, false)
			if err != nil || len(older) != 2 || older[0].Content != history[1].Content || older[1].Content != history[2].Content {
				t.Fatalf("unexpected summary input after stop: %+v, %v", older, err)
			}
		})
	}
}

func TestReplyOrderAcrossUserInterjection(t *testing.T) {
	store := testStore(t)
	bot, err := store.Create(10, BotForm{Name: "Progress Bot"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.Enqueue(10, bot.ID, "first")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.DB.Model(&run).Update("status", Running).Error; err != nil {
		t.Fatal(err)
	}
	scheduler := NewScheduler(store, nil, nil, 1)
	sub := scheduler.Subscribe(run.ID)
	defer sub.Close()
	scheduler.Streams.Write(run.ID, 0, "one")
	scheduler.Streams.Write(run.ID, 1, " ")
	scheduler.Streams.Write(run.ID, 2, "two")
	active, err := store.Enqueue(10, bot.ID, "second")
	if err != nil || active.ID != run.ID {
		t.Fatalf("expected same run: %+v %v", active, err)
	}
	scheduler.Streams.Write(run.ID, 2, "!")
	scheduler.Streams.Write(run.ID, 3, "three")
	parts, _, _ := sub.SnapshotSegments()
	if err := scheduler.finishSegments(run, []string{"one", " ", "two!", "three"}, llm.Usage{}); err != nil {
		t.Fatal(err)
	}
	messages, err := store.Timeline(10, bot.ID, 0)
	if err != nil || len(messages) != 5 {
		t.Fatalf("timeline: %+v %v", messages, err)
	}
	if !parts[2].CreatedAt.Equal(messages[3].CreatedAt) || !parts[3].CreatedAt.Equal(messages[4].CreatedAt) {
		t.Fatal("stream timestamps changed on save")
	}
	if !messages[3].CreatedAt.Before(messages[1].CreatedAt) || !messages[4].CreatedAt.After(messages[1].CreatedAt) {
		t.Fatalf("incorrect reply times: %+v", messages)
	}
}
