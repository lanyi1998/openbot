package controllers

import (
	"project/internal/bots"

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
	if ct.Channels == nil || len(input.Code) > 16 {
		botResponse(c, nil, bots.ErrInvalid)
		return
	}
	c.Header("Cache-Control", "no-store")
	v, err := ct.Channels.Change(c.Request.Context(), user, bot, c.Param("kind"), input.ID, input.Action, input.Code)
	botResponse(c, v, err)
}
