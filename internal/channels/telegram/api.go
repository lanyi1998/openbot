// Package telegram implements the owner-only Telegram Bot API channel.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"project/internal/channels"
)

const apiBase = "https://api.telegram.org"

type Plugin struct{ client *http.Client }

func New() *Plugin {
	return &Plugin{client: &http.Client{
		Timeout:       65 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (*Plugin) Name() string { return "Telegram" }

// The Bot API embeds the token in the path. Never return URL errors or
// upstream bodies to callers, even when the request could not be sent.
var errRequest = errors.New("Telegram request failed")
var errConflict = errors.New("Telegram update consumer conflict")
var errInvalid = errors.New("Telegram request rejected")

func (p *Plugin) request(ctx context.Context, token, method, contentType string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiBase+"/bot"+token+"/"+method, body)
	if err != nil {
		return errRequest
	}
	req.Header.Set("Content-Type", contentType)
	res, err := p.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errRequest
	}
	defer res.Body.Close()
	var envelope struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
		Code   int             `json:"error_code"`
		Params struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&envelope)
	if res.StatusCode != http.StatusOK || !envelope.OK || err != nil {
		code := res.StatusCode
		if envelope.Code != 0 {
			code = envelope.Code
		}
		switch code {
		case 401, 403:
			return channels.ErrExpired
		case 404, 400:
			return errInvalid
		case 409:
			return errConflict
		case 429:
			return &channels.RetryAfter{Delay: time.Duration(max(1, envelope.Params.RetryAfter)) * time.Second}
		}
		return errRequest
	}
	if out != nil {
		if err = json.Unmarshal(envelope.Result, out); err != nil {
			return errRequest
		}
	}
	return nil
}

func (p *Plugin) call(ctx context.Context, token, method string, body any, out any) error {
	if body == nil {
		body = struct{}{}
	}
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return p.request(ctx, token, method, "application/json", bytes.NewReader(data), out)
}
