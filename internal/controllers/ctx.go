package controllers

import (
	"project/internal/attachments"
	"project/internal/bots"
)

type Ctx struct {
	BotScheduler *bots.Scheduler
	Files        attachments.Service
}

func New() *Ctx {
	return &Ctx{Files: attachments.Local()}
}
