package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"project/internal/attachments"
	"project/internal/bots"
	"project/internal/channels"
	"project/internal/credentials"
	"project/internal/models"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

const testToken = "123456:TEST_ONLY_NOT_A_REAL_BOT_TOKEN"

type roundTrip func(*http.Request) (*http.Response, error)

func (fn roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func mock(t *testing.T, fn func(string, *http.Request) string) *Plugin {
	t.Helper()
	p := New()
	p.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.telegram.org" || r.URL.Scheme != "https" || !strings.Contains(r.URL.Path, "bot"+testToken+"/") {
			t.Fatal("unexpected endpoint")
		}
		raw := fn(path.Base(r.URL.Path), r)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})
	return p
}

func TestTelegramOwnerPairing(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"))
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
	check(db.AutoMigrate(models.Models...))
	store := bots.Store{DB: db}
	bot, err := store.Create(1, bots.BotForm{Name: "owner"})
	check(err)
	other, err := store.Create(1, bots.BotForm{Name: "other"})
	check(err)
	var key string
	var polls int
	var sent []string
	p := mock(t, func(method string, r *http.Request) string {
		switch method {
		case "getMe":
			return `{"ok":true,"result":{"id":123456,"username":"TestBot","is_bot":true}}`
		case "getWebhookInfo":
			return `{"ok":true,"result":{"url":""}}`
		case "getUpdates":
			polls++
			var in struct {
				Offset int64 `json:"offset"`
			}
			check(json.NewDecoder(r.Body).Decode(&in))
			if polls == 1 {
				if in.Offset != 0 {
					t.Fatal(in)
				}
				return fmt.Sprintf(`{"ok":true,"result":[
 {"update_id":1,"message":{"chat":{"type":"group","id":-77},"from":{"id":77},"text":"/start %s"}},
 {"update_id":2,"message":{"chat":{"type":"private","id":20},"from":{"id":20},"text":"/start wrong"}},
 {"update_id":3,"message":{"chat":{"type":"private","id":42},"from":{"id":42,"first_name":"Owner","username":"personal"},"text":"/start %s"}},
 {"update_id":4,"message":{"chat":{"type":"private","id":77},"from":{"id":77},"text":"stranger"}}
 ]}`, key, key)
			}
			if in.Offset != 4 {
				t.Fatal("incorrect cursor", in.Offset)
			}
			return `{"ok":true,"result":[
 {"update_id":4,"message":{"chat":{"type":"private","id":77},"from":{"id":77},"text":"other"}},
 {"update_id":5,"message":{"chat":{"type":"private","id":42},"from":{"id":77},"text":"different sender"}},
 {"update_id":6,"message":{"chat":{"type":"group","id":-20},"from":{"id":42},"text":"group"}},
 {"update_id":7,"message":{"chat":{"type":"private","id":42},"from":{"id":42},"text":"hello"}},
 {"update_id":8,"message":{"chat":{"type":"private","id":42},"from":{"id":42},"sticker":{}}}
 ]}`
		case "sendMessage":
			var request struct {
				Chat int64  `json:"chat_id"`
				Text string `json:"text"`
			}
			check(json.NewDecoder(r.Body).Decode(&request))
			if request.Chat != 42 {
				t.Fatal("wrong chat")
			}
			sent = append(sent, request.Text)
			return `{"ok":true,"result":{}}`
		default:
			t.Fatal(method)
		}
		return ""
	})
	manager := channels.New(db, "key", func() {}, attachments.Service{}, map[string]channels.Plugin{"telegram": p})
	ctx := context.Background()
	views, err := manager.List(1, bot.ID)
	check(err)
	if len(views) != 1 || views[0].Step.Input != "secret" {
		t.Fatal("missing token prompt")
	}
	v, err := manager.Change(ctx, 1, bot.ID, "telegram", "", "bind", testToken)
	check(err)
	link, err := url.Parse(v.Step.Link)
	check(err)
	key = link.Query().Get("start")
	if !v.Step.Poll || link.Host != "t.me" || link.Path != "/TestBot" || len(key) < 24 || len(key) > 64 {
		t.Fatal("invalid deep link")
	}
	restored, err := manager.List(1, bot.ID)
	check(err)
	if restored[0].Step.Link != v.Step.Link || !restored[0].Step.Poll {
		t.Fatal("pending link lost when reopening")
	}
	if _, err = manager.Change(ctx, 1, other.ID, "telegram", "", "bind", testToken); !errors.Is(err, bots.ErrConflict) || polls != 0 {
		t.Fatal("second consumer", err)
	}
	if _, err = manager.Change(ctx, 2, bot.ID, "telegram", v.ID, "poll", ""); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatal("wrong tenant", err)
	}
	v, err = manager.Change(ctx, 1, bot.ID, "telegram", v.ID, "poll", "")
	check(err)
	if v.Status != "confirm" || !strings.Contains(v.Step.Detail, "42") || v.Step.Poll || v.Step.Link != "" {
		t.Fatal("missing account check")
	}
	listed, err := manager.List(1, bot.ID)
	check(err)
	if listed[0].Step.Detail != v.Step.Detail {
		t.Fatal("cannot reopen confirmation")
	}
	if _, err = manager.Change(ctx, 1, bot.ID, "telegram", v.ID, "poll", ""); err == nil {
		t.Fatal("automatic confirmation")
	}
	v, err = manager.Change(ctx, 1, bot.ID, "telegram", v.ID, "poll", "confirm")
	check(err)
	if v.Status != "connected" {
		t.Fatal(v.Status)
	}
	var row models.ChannelBinding
	check(db.First(&row).Error)
	public, _ := json.Marshal([]any{listed, v})
	if strings.Contains(string(public), testToken) || strings.Contains(row.Secret, testToken) || row.ExpiresAt != nil || row.Cursor != "4" {
		t.Fatal("credential or cursor failed")
	}
	state, err := credentials.Decrypt("key", "channel:"+v.ID, row.Secret)
	check(err)
	if strings.Contains(state, key) {
		t.Fatal("challenge still usable")
	}
	events, cursor, err := p.Receive(ctx, state, row.Cursor)
	check(err)
	if len(events) != 1 || events[0].Text != "hello" || events[0].ID != "7" || cursor != "9" {
		t.Fatal("owner isolation", events, cursor)
	}
	check(p.Send(ctx, state, events[0].Route, "run", "reply"))
	check(p.Send(ctx, state, "", "schedule", "notice"))
	if err = p.Send(ctx, state, "77", "run", "leak"); err == nil || strings.Join(sent, ",") != "reply,notice" {
		t.Fatal("recipient changed", sent)
	}
}

func TestTelegramBindingErrors(t *testing.T) {
	var polls int
	p := mock(t, func(method string, r *http.Request) string {
		switch method {
		case "getMe":
			return `{"ok":true,"result":{"id":123456,"username":"TestBot","is_bot":true}}`
		case "getWebhookInfo":
			return `{"ok":true,"result":{"url":"https://example.org/hook"}}`
		default:
			polls++
		}
		return ""
	})
	_, err := p.Login(context.Background(), "", testToken)
	var problem channels.LoginError
	if !errors.As(err, &problem) || polls != 0 {
		t.Fatal("webhook ignored", err)
	}
	s, _ := json.Marshal(session{Challenge: "expired", Deadline: time.Now().Add(-time.Second), Token: testToken})
	if _, err = p.Login(context.Background(), string(s), "confirm"); !errors.Is(err, channels.ErrExpired) {
		t.Fatal(err)
	}
	p.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) { return nil, fmt.Errorf("network failed %s", r.URL) })
	if _, err = p.Login(context.Background(), "", testToken); err == nil || strings.Contains(err.Error(), testToken) {
		t.Fatal("token in error")
	}
}

func TestTelegramMedia(t *testing.T) {
	p := mock(t, func(method string, r *http.Request) string {
		switch method {
		case "getUpdates":
			return `{"ok":true,"result":[
 {"update_id":1,"message":{"from":{"id":42},"chat":{"type":"private","id":42},"caption":"photo","photo":[{"file_id":"small"},{"file_id":"large"}]}},
 {"update_id":2,"message":{"from":{"id":42},"chat":{"type":"private","id":42},"document":{"file_id":"pdf","file_name":"资料.pdf"}}},
 {"update_id":3,"message":{"from":{"id":42},"chat":{"type":"private","id":42},"video":{"file_id":"vid","file_size":30000000}}}
 ]}`
		case "getFile":
			body, _ := io.ReadAll(r.Body)
			if !bytes.Contains(body, []byte("large")) {
				t.Fatal("wrong photo size", string(body))
			}
			return `{"ok":true,"result":{"file_path":"photos/file.jpg"}}`
		case "file.jpg":
			return "photo"
		case "sendPhoto", "sendDocument", "sendVideo":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Fatal(err)
			}
			defer r.MultipartForm.RemoveAll()
			field := strings.ToLower(strings.TrimPrefix(method, "send"))
			f, _, err := r.FormFile(field)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			data, _ := io.ReadAll(f)
			if string(data) != "data" || r.FormValue("chat_id") != "42" {
				t.Fatal("bad upload")
			}
			return `{"ok":true,"result":{}}`
		default:
			t.Fatal(method)
		}
		return ""
	})
	ctx := context.Background()
	s, _ := json.Marshal(session{Owner: 42, ChatID: 42, Token: testToken})
	events, _, err := p.Receive(ctx, string(s), "")
	if err != nil || len(events) != 3 || events[0].Text != "photo" || events[1].Files[0].Name != "资料.pdf" {
		t.Fatal(err, events)
	}
	body, err := events[0].Files[0].Fetch(ctx)
	if err != nil || string(body) != "photo" {
		t.Fatal(err)
	}
	if _, err = events[2].Files[0].Fetch(ctx); !errors.Is(err, attachments.ErrInvalid) {
		t.Fatal(err)
	}
	for _, kind := range []string{"image/png", "video/mp4", "application/pdf"} {
		if err = p.SendFile(ctx, string(s), "", "run", "file", kind, []byte("data")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTelegramLimits(t *testing.T) {
	p := mock(t, func(_ string, _ *http.Request) string {
		return `{"ok":false,"error_code":429,"parameters":{"retry_after":18}}`
	})
	text := strings.Repeat("a", 4095) + "🌳" + strings.Repeat("文", 4200)
	parts := p.SplitText(text)
	if len(parts) != 3 || strings.Join(parts, "") != text {
		t.Fatal("text lost")
	}
	for _, part := range parts {
		if len(utf16.Encode([]rune(part))) > 4096 {
			t.Fatal("chunk too large")
		}
	}
	state, _ := json.Marshal(session{Owner: 42, ChatID: 42, Token: testToken})
	var wait *channels.RetryAfter
	if err := p.Send(context.Background(), string(state), "", "id", "text"); !errors.As(err, &wait) || wait.Delay != 18*time.Second {
		t.Fatal("missing throttle", err)
	}
}
