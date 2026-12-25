package controllers

import (
	"project/internal/llm"

	"github.com/gin-gonic/gin"
)

func (ct *Ctx) BotLLMSettings(c *gin.Context) {
	user, id := botRequest(c)
	settings, err := llmClient().BotModel(user, id)
	botResponse(c, settings, err)
}

func (ct *Ctx) BotLLMSave(c *gin.Context) {
	var input llm.BotModelInput
	if !bindBotJSON(c, &input) {
		return
	}
	user, id := botRequest(c)
	settings, err := llmClient().SaveBotModel(user, id, input.LLMID)
	botResponse(c, settings, err)
}
