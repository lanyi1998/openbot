package telegram

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf16"

	"project/internal/channels"
)

type user struct {
	ID       int64  `json:"id"`
	Bot      bool   `json:"is_bot"`
	Username string `json:"username"`
	First    string `json:"first_name"`
	Last     string `json:"last_name"`
}

type message struct {
	From user `json:"from"`
	Chat struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	} `json:"chat"`
	Forward  any    `json:"forward_origin"`
	Text     string `json:"text"`
	Caption  string `json:"caption"`
	Photos   []file `json:"photo"`
	Document *file  `json:"document"`
	Video    *file  `json:"video"`
}

func (m *message) private() bool {
	return m != nil && m.Chat.Type == "private" && m.Chat.ID > 0 && m.From.ID > 0 && !m.From.Bot
}

type update struct {
	ID      int64    `json:"update_id"`
	Message *message `json:"message"`
}

func (p *Plugin) updates(ctx context.Context, token string, offset int64, timeout int) ([]update, error) {
	var batch []update
	err := p.call(ctx, token, "getUpdates", map[string]any{
		"offset": offset, "timeout": timeout, "allowed_updates": []string{"message"},
	}, &batch)
	return batch, err
}

func (p *Plugin) Receive(ctx context.Context, state, cursor string) ([]channels.Message, string, error) {
	s, err := account(state)
	if err != nil {
		return nil, cursor, err
	}
	var offset int64
	if cursor != "" {
		offset, err = strconv.ParseInt(cursor, 10, 64)
		if err != nil {
			return nil, cursor, err
		}
	}
	batch, err := p.updates(ctx, s.Token, offset, 30)
	if err != nil {
		return nil, cursor, err
	}
	var messages []channels.Message
	for _, u := range batch {
		// Advance past unauthorized and unsupported messages as well.
		cursor = strconv.FormatInt(u.ID+1, 10)
		msg := u.Message
		if !msg.private() || msg.From.ID != s.Owner || msg.Chat.ID != s.ChatID {
			continue
		}
		body := strings.TrimSpace(msg.Text)
		if body == "/start" || strings.HasPrefix(body, "/start ") {
			continue
		}
		event := channels.Message{ID: strconv.FormatInt(u.ID, 10), Route: strconv.FormatInt(s.ChatID, 10), Text: body}
		if f, name := msg.attachment(); f != nil {
			event.Files = []channels.Attachment{p.attachment(s.Token, *f, name)}
			event.Text = strings.TrimSpace(msg.Caption)
		}
		if event.Text != "" || len(event.Files) > 0 {
			messages = append(messages, event)
		}
	}
	return messages, cursor, nil
}

func destination(state, route string) (session, error) {
	s, err := account(state)
	if err != nil {
		return s, err
	}
	if route != "" && route != strconv.FormatInt(s.ChatID, 10) {
		return session{}, errInvalid
	}
	return s, nil
}

// SplitText conservatively counts UTF-16 units and never splits a rune.
func (*Plugin) SplitText(text string) []string {
	var parts []string
	start, units := 0, 0
	for i, r := range text {
		n := utf16.RuneLen(r)
		if units+n > 4096 {
			parts = append(parts, text[start:i])
			start, units = i, 0
		}
		units += n
	}
	return append(parts, text[start:])
}

func (p *Plugin) Send(ctx context.Context, state, route, id, text string) error {
	s, err := destination(state, route)
	if err != nil {
		return err
	}
	return p.call(ctx, s.Token, "sendMessage", map[string]any{"chat_id": s.ChatID, "text": text}, nil)
}
