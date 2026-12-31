package telegram

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"project/internal/channels"
)

var tokenPattern = regexp.MustCompile(`^[0-9]{1,20}:[A-Za-z0-9_-]{20,256}$`)
var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

type session struct {
	Token     string
	BotID     int64
	Username  string `json:",omitempty"`
	Challenge string `json:",omitempty"`
	Deadline  time.Time
	Offset    int64 `json:",omitempty"`
	Owner     int64
	ChatID    int64
	Identity  string `json:",omitempty"`
}

func (p *Plugin) BindingStep(status, state string) channels.BindingStep {
	var s session
	switch status {
	case "off", "expired":
		return channels.BindingStep{Input: "secret", Label: "Bot Token", Action: "绑定", Help: "请通过 @BotFather 创建专用机器人，粘贴 Bot Token。", Link: "https://t.me/BotFather", LinkLabel: "打开 BotFather"}
	case "waiting":
		if json.Unmarshal([]byte(state), &s) != nil || s.Challenge == "" || !usernamePattern.MatchString(s.Username) {
			return channels.BindingStep{}
		}
		return channels.BindingStep{Poll: true, Action: "等待私聊", Help: "请在本人账号的私聊中点击 Start。链接 5 分钟内有效，请勿转发。", Link: "https://t.me/" + s.Username + "?start=" + s.Challenge, LinkLabel: "打开 Telegram", Detail: "@" + s.Username}
	case "confirm":
		if json.Unmarshal([]byte(state), &s) != nil {
			return channels.BindingStep{}
		}
		return channels.BindingStep{Input: "confirm", Action: "确认绑定", Help: "请核对以下账号。确认后，此账号可访问 Bot 的对话、文件和工具。", Detail: s.Identity}
	}
	return channels.BindingStep{}
}

func (p *Plugin) start(ctx context.Context, code string) (session, error) {
	s := session{Token: strings.TrimSpace(code)}
	const invalid = channels.LoginError("Bot Token 无效，请从 BotFather 重新复制。")
	if !tokenPattern.MatchString(s.Token) {
		return s, invalid
	}
	var me user
	if err := p.call(ctx, s.Token, "getMe", nil, &me); err != nil {
		if errors.Is(err, channels.ErrExpired) || errors.Is(err, errInvalid) {
			return s, invalid
		}
		return s, err
	}
	if !me.Bot || me.ID <= 0 || !usernamePattern.MatchString(me.Username) {
		return s, invalid
	}
	var hook struct {
		URL string `json:"url"`
	}
	if err := p.call(ctx, s.Token, "getWebhookInfo", nil, &hook); err != nil {
		if errors.Is(err, channels.ErrExpired) {
			return s, invalid
		}
		return s, err
	}
	if hook.URL != "" {
		return s, channels.LoginError("此机器人已配置 Webhook，请使用未接入其他服务的机器人。")
	}
	var nonce [24]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return s, err
	}
	s.Username, s.BotID = me.Username, me.ID
	s.Challenge = base64.RawURLEncoding.EncodeToString(nonce[:])
	s.Deadline = time.Now().Add(5 * time.Minute)
	return s, nil
}

func (p *Plugin) Login(ctx context.Context, state, code string) (channels.Login, error) {
	v, err := p.login(ctx, state, code)
	if errors.Is(err, errRequest) {
		return v, channels.LoginError("无法连接 Telegram，请检查控制端网络后重试。")
	}
	return v, err
}

func (p *Plugin) login(ctx context.Context, state, code string) (channels.Login, error) {
	var s session
	if state == "" {
		var err error
		s, err = p.start(ctx, code)
		if err != nil {
			return channels.Login{}, err
		}
	} else {
		if json.Unmarshal([]byte(state), &s) != nil || s.Challenge == "" || !time.Now().Before(s.Deadline) {
			return channels.Login{}, channels.ErrExpired
		}
		if s.Owner != 0 {
			if code != "confirm" {
				return channels.Login{}, channels.LoginError("请确认绑定账号。")
			}
			// Only the owner, bot identity and token survive confirmation.
			data, err := json.Marshal(session{Token: s.Token, BotID: s.BotID, Owner: s.Owner, ChatID: s.ChatID})
			return channels.Login{State: string(data), Account: strconv.FormatInt(s.BotID, 10), Cursor: strconv.FormatInt(s.Offset, 10)}, err
		}
		if code != "" {
			return channels.Login{}, channels.LoginError("请先在私聊中点击 Start。")
		}
		updates, err := p.updates(ctx, s.Token, s.Offset, 4)
		if errors.Is(err, errConflict) {
			return channels.Login{}, channels.LoginError("此机器人正在由其他服务接收消息，请使用专用机器人。")
		}
		if err != nil {
			return channels.Login{}, err
		}
		if !time.Now().Before(s.Deadline) {
			return channels.Login{}, channels.ErrExpired
		}
		for _, u := range updates {
			s.Offset = u.ID + 1
			msg := u.Message
			if !msg.private() || msg.Text != "/start "+s.Challenge || msg.Forward != nil {
				continue
			}
			s.Owner, s.ChatID = msg.From.ID, msg.Chat.ID
			identity := strings.TrimSpace(msg.From.First + " " + msg.From.Last)
			if msg.From.Username != "" {
				identity += " @" + msg.From.Username
			}
			identity = strings.Map(func(r rune) rune {
				if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
					return -1
				}
				return r
			}, identity)
			s.Identity = fmt.Sprintf("ID %d · %s", s.Owner, strings.TrimSpace(identity))
			break
		}
	}
	data, err := json.Marshal(s)
	v := channels.Login{Status: "waiting", Reserve: strconv.FormatInt(s.BotID, 10), State: string(data), Expires: &s.Deadline}
	if s.Owner != 0 {
		v.Status = "confirm"
	}
	return v, err
}

func account(state string) (session, error) {
	var s session
	if json.Unmarshal([]byte(state), &s) != nil || s.Owner <= 0 || s.ChatID <= 0 || s.Challenge != "" || !tokenPattern.MatchString(s.Token) {
		return session{}, channels.ErrExpired
	}
	return s, nil
}
