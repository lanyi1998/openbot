package weixin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"project/internal/channels"
)

type transport func(*http.Request) (*http.Response, error)

func (fn transport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestPersonalText(t *testing.T) {
	ctx := context.Background()
	p := New()
	p.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "ilinkai.weixin.qq.com" || r.Header.Get("iLink-App-Id") != "bot" {
			t.Fatal("wrong endpoint or headers")
		}
		var raw string
		if r.Method == "POST" {
			if r.Header.Get("Authorization") != "Bearer secret" || r.Header.Get("X-WECHAT-UIN") == "" {
				t.Fatal("missing session")
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatal(err)
			}
			raw = string(body)
		}
		var response string
		switch r.URL.Path {
		case "/ilink/bot/get_bot_qrcode":
			response = `{"qrcode":"ticket","qrcode_img_content":"https://example.com/link"}`
		case "/ilink/bot/get_qrcode_status":
			if r.URL.Query().Get("qrcode") == "timeout" {
				return nil, context.DeadlineExceeded
			}
			if r.URL.Query().Get("qrcode") != "ticket" {
				t.Fatal("missing ticket")
			}
			if r.URL.Query().Get("verify_code") == "" {
				response = `{"status":"need_verifycode"}`
			} else {
				response = `{"status":"confirmed","ilink_user_id":"owner","ilink_bot_id":"abc","bot_token":"secret"}`
			}
		case "/ilink/bot/getupdates":
			if !strings.Contains(raw, `"get_updates_buf":"old"`) {
				t.Fatal(raw)
			}
			response = `{"get_updates_buf":"new","msgs":[
 {"message_id":1,"message_type":1,"from_user_id":"stranger","context_token":"other","item_list":[{"type":1,"text_item":{"text":"unsafe"}}]},
 {"message_id":"2","message_type":1,"from_user_id":"owner","group_id":"group","context_token":"other","item_list":[{"type":1,"text_item":{"text":"group"}}]},
 {"message_id":9007199254740993,"message_type":1,"from_user_id":"owner","context_token":"here","item_list":[{"type":1,"text_item":{"text":"hello"}}]}
 ]}`
		case "/ilink/bot/sendmessage":
			var body struct{ Msg map[string]any }
			if json.Unmarshal([]byte(raw), &body) != nil || body.Msg["context_token"] != "here" || body.Msg["to_user_id"] != "owner" || body.Msg["client_id"] != "openbot-run" {
				t.Fatal(raw)
			}
			response = `{"errcode":-14}`
		default:
			t.Fatal(r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response))}, nil
	})
	qr, err := p.Login(ctx, "", "")
	if err != nil || !strings.HasPrefix(qr.QR, "data:image/png;base64,") {
		t.Fatal("no QR", err)
	}
	timeout, err := p.Login(ctx, strings.Replace(qr.State, "ticket", "timeout", 1), "")
	if err != nil || timeout.Status != "waiting" || timeout.State == "" {
		t.Fatal("lost pending login after timeout", err)
	}
	verify, err := p.Login(ctx, qr.State, "")
	if err != nil || verify.Status != "verify" {
		t.Fatal("missing verification", err)
	}
	login, err := p.Login(ctx, verify.State, "123")
	if err != nil || login.Account != "abc" {
		t.Fatal("no account", err)
	}
	events, cursor, err := p.Receive(ctx, login.State, "old")
	if err != nil || cursor != "new" || len(events) != 1 || events[0].Text != "hello" || events[0].ID != "9007199254740993" {
		t.Fatal(events, cursor, err)
	}
	if err = p.Send(ctx, login.State, events[0].Route, "run", "answer"); !errors.Is(err, channels.ErrExpired) {
		t.Fatal("stale token", err)
	}
}

func TestVoiceTranscript(t *testing.T) {
	p := New()
	p.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/ilink/bot/getupdates" {
			t.Fatal("unexpected request", r.URL.Path)
		}
		body := `{"get_updates_buf":"next","msgs":[
 {"message_id":1,"message_type":1,"from_user_id":"owner","context_token":"a","item_list":[{"type":3,"voice_item":{"text":" 查询天气 "}}]},
 {"message_id":2,"message_type":1,"from_user_id":"owner","context_token":"b","item_list":[{"type":3,"voice_item":{}}]},
 {"message_id":3,"message_type":1,"from_user_id":"owner","context_token":"c","item_list":[{"type":1,"text_item":{"text":"查看"}},{"type":3,"voice_item":{"text":" "}},{"type":3,"voice_item":{"text":"图片"}},{"type":2,"image_item":{"media":{"encrypt_query_param":"ref"}}}]}
 ]}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	state, _ := json.Marshal(session{Base: origin, Owner: "owner", Token: "token"})
	events, cursor, err := p.Receive(context.Background(), string(state), "")
	if err != nil || cursor != "next" || len(events) != 2 {
		t.Fatal(events, cursor, err)
	}
	if events[0].Text != "查询天气" || events[0].Route != "a" || len(events[0].Files) != 0 {
		t.Fatal(events[0])
	}
	if events[1].Text != "查看\n图片" || len(events[1].Files) != 1 {
		t.Fatal(events[1])
	}
}

func TestProactiveMessageWithoutHistory(t *testing.T) {
	p := New()
	p.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		var body struct{ Msg map[string]any }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if _, present := body.Msg["context_token"]; present || body.Msg["to_user_id"] != "owner" || body.Msg["client_id"] != "openbot-scheduled" {
			t.Fatal("invalid proactive target", body)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ret":0}`))}, nil
	})
	state, _ := json.Marshal(session{Base: origin, Owner: "owner", Token: "token"})
	if err := p.Send(context.Background(), string(state), "", "scheduled", "report"); err != nil {
		t.Fatal(err)
	}
}
