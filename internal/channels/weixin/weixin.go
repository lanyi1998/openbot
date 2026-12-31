// Package weixin implements the personal iLink channel.
package weixin

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"project/internal/channels"

	"github.com/skip2/go-qrcode"
)

const origin = "https://ilinkai.weixin.qq.com"
const version = "2.4.10"

type Plugin struct{ client *http.Client }

func New() *Plugin {
	return &Plugin{client: &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (*Plugin) Name() string { return "微信" }

func (*Plugin) BindingStep(status, _ string) channels.BindingStep {
	switch status {
	case "off", "expired":
		return channels.BindingStep{Action: "扫码绑定"}
	case "waiting", "scanned":
		return channels.BindingStep{Poll: true, Help: "请仅用本人账号扫码。绑定后可访问此 Bot 的对话、文件和工具。"}
	case "verify":
		return channels.BindingStep{Input: "digits", Label: "验证码", Action: "确认"}
	}
	return channels.BindingStep{}
}

type session struct {
	Base  string
	QR    string
	Token string
	Owner string
}

type textItem struct {
	Content string `json:"text"`
}

type response struct {
	UploadParam string `json:"upload_param"`
	UploadURL   string `json:"upload_full_url"`
	Ret         int    `json:"ret"`
	Error       int    `json:"errcode"`
	QR          string `json:"qrcode"`
	Link        string `json:"qrcode_img_content"`
	Status      string `json:"status"`
	Host        string `json:"redirect_host"`
	Token       string `json:"bot_token"`
	Account     string `json:"ilink_bot_id"`
	Owner       string `json:"ilink_user_id"`
	Base        string `json:"baseurl"`
	Cursor      string `json:"get_updates_buf"`
	Messages    []struct {
		ID      json.Number `json:"message_id"`
		Sender  string      `json:"from_user_id"`
		Group   string      `json:"group_id"`
		Type    int         `json:"message_type"`
		Context string      `json:"context_token"`
		Items   []struct {
			Image mediaItem `json:"image_item"`
			Video mediaItem `json:"video_item"`
			File  mediaItem `json:"file_item"`
			Type  int       `json:"type"`
			Text  textItem  `json:"text_item"`
			Voice textItem  `json:"voice_item"`
		} `json:"item_list"`
	} `json:"msgs"`
}

func (p *Plugin) call(ctx context.Context, s session, path string, body map[string]any) (response, error) {
	var out response
	base, err := url.Parse(s.Base)
	if err != nil || base.Scheme != "https" || base.User != nil || !strings.HasSuffix(base.Hostname(), ".weixin.qq.com") || base.Port() != "" || base.RawQuery != "" || base.Fragment != "" {
		return out, errors.New("invalid iLink endpoint")
	}
	method := http.MethodGet
	var reader io.Reader
	if body != nil {
		method = http.MethodPost
		body["base_info"] = map[string]string{"channel_version": version, "bot_agent": "OpenBot/1.0"}
		data, err := json.Marshal(body)
		if err != nil {
			return out, err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(s.Base, "/")+"/ilink/bot/"+path, reader)
	if err != nil {
		return out, err
	}
	req.Header.Set("iLink-App-Id", "bot")
	req.Header.Set("iLink-App-ClientVersion", strconv.Itoa(2<<16|4<<8|10))
	if s.Token != "" {
		var buf [4]byte
		if _, err = rand.Read(buf[:]); err != nil {
			return out, err
		}
		uin := strconv.FormatUint(uint64(binary.BigEndian.Uint32(buf[:])), 10)
		req.Header.Set("X-WECHAT-UIN", base64.StdEncoding.EncodeToString([]byte(uin)))
		req.Header.Set("AuthorizationType", "ilink_bot_token")
		req.Header.Set("Authorization", "Bearer "+s.Token)
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := p.client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return out, context.DeadlineExceeded
		}
		return out, errors.New("iLink request failed")
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return out, channels.ErrExpired
	}
	if res.StatusCode != 200 {
		return out, fmt.Errorf("iLink HTTP %d", res.StatusCode)
	}
	if err = json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&out); err != nil {
		return out, err
	}
	if out.Ret == -14 || out.Error == -14 {
		return out, channels.ErrExpired
	}
	if out.Ret != 0 || out.Error != 0 {
		return out, fmt.Errorf("iLink error %d/%d", out.Ret, out.Error)
	}
	return out, nil
}

func (p *Plugin) Login(ctx context.Context, state, code string) (channels.Login, error) {
	s := session{Base: origin}
	v := channels.Login{Status: "waiting"}
	if state == "" {
		r, err := p.call(ctx, s, "get_bot_qrcode?bot_type=3", nil)
		if err != nil {
			return v, err
		}
		if r.QR == "" || r.Link == "" {
			return v, channels.ErrExpired
		}
		s.QR = r.QR
		png, err := qrcode.Encode(r.Link, qrcode.Medium, 256)
		if err != nil {
			return v, err
		}
		v.QR = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
	} else {
		if err := json.Unmarshal([]byte(state), &s); err != nil || s.QR == "" {
			return v, channels.ErrExpired
		}
		query := url.Values{"qrcode": {s.QR}}
		if code != "" {
			query.Set("verify_code", code)
		}
		r, err := p.call(ctx, s, "get_qrcode_status?"+query.Encode(), nil)
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			return channels.Login{Status: "waiting", State: state}, nil
		}
		if err != nil {
			return v, err
		}
		switch r.Status {
		case "wait":
		case "scaned":
			v.Status = "scanned"
		case "scaned_but_redirect":
			s.Base = "https://" + r.Host
			v.Status = "scanned"
		case "need_verifycode":
			v.Status = "verify"
		case "confirmed":
			if r.Owner == "" || r.Token == "" || r.Account == "" {
				return v, channels.ErrExpired
			}
			if r.Base != "" {
				s.Base = r.Base
			}
			s.Owner, s.Token, s.QR = r.Owner, r.Token, ""
			v.Account = r.Account
		default:
			return v, channels.ErrExpired
		}
	}
	data, err := json.Marshal(s)
	v.State = string(data)
	return v, err
}

func (p *Plugin) Receive(ctx context.Context, state, cursor string) ([]channels.Message, string, error) {
	var s session
	if err := json.Unmarshal([]byte(state), &s); err != nil || s.Owner == "" || s.Token == "" {
		return nil, "", channels.ErrExpired
	}
	r, err := p.call(ctx, s, "getupdates", map[string]any{"get_updates_buf": cursor})
	if err != nil {
		return nil, "", err
	}
	var events []channels.Message
	for _, msg := range r.Messages {
		if msg.Sender != s.Owner || msg.Type != 1 || msg.Group != "" || msg.ID == "" || msg.Context == "" {
			continue
		}
		event := channels.Message{ID: msg.ID.String(), Route: msg.Context}
		var parts []string
		for _, item := range msg.Items {
			switch item.Type {
			case 1:
				parts = append(parts, item.Text.Content)
			case 2:
				event.Files = append(event.Files, p.attachment(item.Image, "", true))
			case 3:
				if transcript := strings.TrimSpace(item.Voice.Content); transcript != "" {
					parts = append(parts, transcript)
				}
			case 4:
				event.Files = append(event.Files, p.attachment(item.File, "file.bin", false))
			case 5:
				event.Files = append(event.Files, p.attachment(item.Video, "video.mp4", false))
			}
		}
		event.Text = strings.TrimSpace(strings.Join(parts, "\n"))
		if event.Text != "" || len(event.Files) > 0 {
			events = append(events, event)
		}
	}
	return events, r.Cursor, nil
}

func (p *Plugin) Send(ctx context.Context, state, route, id, content string) error {
	var s session
	if err := json.Unmarshal([]byte(state), &s); err != nil || s.Owner == "" || s.Token == "" {
		return channels.ErrExpired
	}
	return p.sendItem(ctx, s, route, id, map[string]any{"type": 1, "text_item": map[string]string{"text": content}})
}

func (p *Plugin) sendItem(ctx context.Context, s session, route, id string, item map[string]any) error {
	msg := map[string]any{
		"from_user_id": "", "to_user_id": s.Owner, "client_id": "openbot-" + id,
		"message_type": 2, "message_state": 2, "item_list": []any{item},
	}
	if route != "" {
		msg["context_token"] = route
	}
	_, err := p.call(ctx, s, "sendmessage", map[string]any{"msg": msg})
	return err
}
