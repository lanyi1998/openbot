package controllers

import (
	"errors"
	"project/internal/bots"
	"project/internal/channels"

	"github.com/gin-gonic/gin"
)

func (ct *Ctx) BotChannels(c *gin.Context) {
	user, bot := botRequest(c)
	if _, err := botStore().Bot(user, bot); err != nil {
		botResponse(c, nil, err)
		return
	}
	if ct.Channels == nil {
		botResponse(c, nil, bots.ErrConflict)
		return
	}
	c.Header("Cache-Control", "no-store")
	views, err := ct.Channels.List(user, bot)
	botResponse(c, views, err)
}

func (ct *Ctx) BotChannelChange(c *gin.Context) {
	user, bot := botRequest(c)
	if _, err := botStore().Bot(user, bot); err != nil {
		botResponse(c, nil, err)
		return
	}
	var input struct {
		ID     string `json:"id"`
		Action string `json:"action"`
		Code   string `json:"code"`
	}
	if !bindBotJSON(c, &input) {
		return
	}
	if ct.Channels == nil || len(input.Code) > 512 {
		botResponse(c, nil, bots.ErrInvalid)
		return
	}
	c.Header("Cache-Control", "no-store")
	v, err := ct.Channels.Change(c.Request.Context(), user, bot, c.Param("kind"), input.ID, input.Action, input.Code)
	var issue channels.LoginError
	if errors.Is(err, bots.ErrConflict) && input.Action == "bind" {
		v.Error = "该账号或渠道已绑定，请先解除原绑定。"
		err = nil
	} else if errors.As(err, &issue) {
		v.Error = issue.Error()
		err = nil
	}
	botResponse(c, v, err)
}
