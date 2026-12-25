package controllers

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// StripeWebhook acknowledges events until event handling is implemented.
func (ct *Ctx) StripeWebhook(c *gin.Context) {
	c.Status(http.StatusOK)
}
