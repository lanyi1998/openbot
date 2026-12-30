package controllers

import (
	"project/internal/attachments"
	"project/internal/bots"
	"project/internal/channels"
)

type Ctx struct {
	Channels     *channels.Manager
	BotScheduler *bots.Scheduler
	Files        attachments.Service
}

func New() *Ctx {
	return &Ctx{Files: attachments.Local()}
}
