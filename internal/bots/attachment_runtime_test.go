package bots

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"io"
	"strings"
	"testing"
	"time"

	"project/internal/attachments"
	"project/internal/llm"
	"project/internal/models"
	"project/internal/storage/filestore"
)

type attachmentTestRuntime struct {
	scheduler *Scheduler
	files     map[string][]byte
	done      chan error
}

func (r *attachmentTestRuntime) Recover(context.Context) error            { return nil }
func (r *attachmentTestRuntime) Delete(context.Context, models.Bot) error { return nil }
func (r *attachmentTestRuntime) Run(ctx context.Context, _ models.Bot, boot Bootstrap) error {
	runID := strings.Split(boot.URL, "/")[5]
	err := r.scheduler.Execute(ctx, runID, boot.Token, nil)
	r.done <- err
	return err
}
func (r *attachmentTestRuntime) ImportAttachment(_ context.Context, _ models.Bot, name string, size int64, source io.Reader) error {
	data, err := io.ReadAll(source)
	if err != nil || int64(len(data)) != size {
		return errors.New("invalid import")
	}
	r.files[name] = data
	return nil
}
func (r *attachmentTestRuntime) ExportAttachment(_ context.Context, _ models.Bot, _, name string, out io.Writer) error {
	data, ok := r.files[name]
	if !ok {
		return errors.New("file does not exist")
	}
	_, err := out.Write(data)
	return err
}

type attachmentTestModel struct {
	t     *testing.T
	image []byte
	calls int
}

func (*attachmentTestModel) VisionEnabled() bool { return true }
func (*attachmentTestModel) Complete(context.Context, []llm.Message, int) (string, llm.Usage, error) {
	return "summary", llm.Usage{}, nil
}
func (m *attachmentTestModel) Chat(_ context.Context, messages []llm.Message, tools []llm.Tool, _ int) (llm.Message, llm.Usage, error) {
	m.calls++
	if m.calls == 1 {
		last := messages[len(messages)-1]
		if !strings.Contains(last.Content, "note.txt") || !strings.Contains(last.Content, "attachment text") || len(last.Images) != 1 {
			m.t.Error("model did not receive file references, text preview and image")
			return llm.Message{}, llm.Usage{}, errors.New("missing attachment context")
		}
		data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(last.Images[0], "data:image/png;base64,"))
		if err != nil || !bytes.Equal(data, m.image) {
			m.t.Error("incorrect model image")
			return llm.Message{}, llm.Usage{}, errors.New("invalid image")
		}
		found := false
		for _, tool := range tools {
			if tool.Function.Name == "send_file" {
				found = true
			}
		}
		if !found {
			return llm.Message{}, llm.Usage{}, errors.New("send_file unavailable")
		}
		var call llm.ToolCall
		call.ID = "deliver-image"
		call.Type = "function"
		call.Function.Name = "send_file"
		call.Function.Arguments = `{"scope":"private","path":"result.png"}`
		return llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{call}}, llm.Usage{Input: 10, Output: 4}, nil
	}
	if !strings.Contains(messages[len(messages)-1].Content, "Sent") {
		return llm.Message{}, llm.Usage{}, errors.New("attachment not published")
	}
	return llm.Message{Role: "assistant", Content: "Here is the image."}, llm.Usage{Input: 8, Output: 4}, nil
}

func TestUserAndBotAttachmentRoundTrip(t *testing.T) {
	store := testStore(t)
	user := models.User{Username: "attachments", Email: "attachments@test.invalid"}
	if err := store.DB.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	bot, err := store.Create(user.ID, BotForm{Name: "Attachment worker"})
	if err != nil {
		t.Fatal(err)
	}
	files := attachments.Service{Files: filestore.New(t.TempDir())}
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	imageFile, err := files.Save(context.Background(), user.ID, bot.ID, "picture.png", bytes.NewReader(picture.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	textFile, err := files.Save(context.Background(), user.ID, bot.ID, "note.txt", strings.NewReader("attachment text"))
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.EnqueueWithAttachments(user.ID, bot.ID, "Analyze and return an image", []models.BotAttachment{imageFile, textFile})
	if err != nil {
		t.Fatal(err)
	}
	runtime := &attachmentTestRuntime{files: map[string][]byte{"result.png": picture.Bytes()}, done: make(chan error, 1)}
	model := &attachmentTestModel{t: t, image: picture.Bytes()}
	scheduler := NewScheduler(store, model, runtime, 1)
	scheduler.Files = files
	runtime.scheduler = scheduler
	scheduler.Start()
	defer scheduler.Close()
	select {
	case err := <-runtime.done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("attachment run did not finish")
	}
	if !bytes.Equal(runtime.files[attachments.WorkspacePath(imageFile)], picture.Bytes()) || string(runtime.files[attachments.WorkspacePath(textFile)]) != "attachment text" {
		t.Fatal("runtime did not receive original file bytes")
	}
	timeline, err := store.Timeline(user.ID, bot.ID, 0)
	if err != nil || len(timeline) != 3 {
		t.Fatalf("timeline: %+v %v", timeline, err)
	}
	if len(timeline[0].Attachments) != 2 || len(timeline[1].Attachments) != 1 || timeline[1].Role != "assistant" || timeline[1].Attachments[0].Name != "result.png" {
		t.Fatalf("attachments not delivered: %+v", timeline)
	}
	result := timeline[1].Attachments[0]
	stored, err := files.Open(result)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(stored)
	stored.Close()
	if err != nil || !bytes.Equal(data, picture.Bytes()) {
		t.Fatal("published image bytes changed")
	}
	latest, err := store.Run(user.ID, bot.ID, run.ID)
	if err != nil || latest.Status != Completed {
		t.Fatalf("run %+v %v", latest, err)
	}
	if _, err := store.Attachment(user.ID+1, bot.ID, result.ID); err == nil {
		t.Fatal("cross-user download allowed")
	}
	if err := scheduler.Delete(user.ID, bot.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		var count int64
		if err := store.DB.Model(&models.Bot{}).Where("id = ?", bot.ID).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count == 0 {
			if f, err := files.Open(result); err == nil {
				f.Close()
				t.Fatal("attachment remained after Bot deletion")
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("Bot deletion did not clean up")
}
