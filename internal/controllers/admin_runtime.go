package controllers

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"project/internal/bots"
	"project/internal/database"
	"project/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type adminRuntimeCheck struct {
	Name    string `json:"name"`
	Ready   bool   `json:"ready"`
	Pending bool   `json:"pending"`
	Detail  string `json:"detail"`
}

type adminRuntimeRun struct {
	ID            string     `json:"id"`
	UserID        uint64     `json:"userId"`
	BotID         string     `json:"botId"`
	BotName       string     `json:"botName"`
	Status        string     `json:"status"`
	Error         string     `json:"error"`
	FailureStage  string     `json:"failureStage"`
	FailureDetail string     `json:"failureDetail"`
	Claimed       bool       `json:"claimed"`
	CreatedAt     time.Time  `json:"createdAt"`
	StartedAt     *time.Time `json:"startedAt,omitempty"`
	FinishedAt    *time.Time `json:"finishedAt,omitempty"`
	Duration      string     `json:"duration"`
}

func (ct *Ctx) AdminRuntime(c *gin.Context) {
	search := strings.TrimSpace(c.Query("q"))
	state := c.DefaultQuery("status", bots.Failed)
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 || page > math.MaxInt/adminPageSize || len(search) > 200 {
		adminFail(c, http.StatusBadRequest, "筛选条件无效")
		return
	}
	if !validRuntimeStatus(state) {
		adminFail(c, http.StatusBadRequest, "运行状态无效")
		return
	}
	query := runtimeRunQuery(state, search)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		adminFail(c, http.StatusInternalServerError, "加载运行记录失败，请重试")
		return
	}
	pages := int((total + adminPageSize - 1) / adminPageSize)
	if pages < 1 {
		pages = 1
	}
	if page > pages {
		adminFail(c, http.StatusNotFound, "页码超出范围")
		return
	}
	var rows []adminRuntimeRun
	if err := query.Select("r.id, r.user_id, r.bot_id, COALESCE(b.name, '') AS bot_name, r.status, COALESCE(r.error, '') AS error, COALESCE(r.failure_stage, '') AS failure_stage, COALESCE(r.failure_detail, '') AS failure_detail, COALESCE(r.claimed, false) AS claimed, r.created_at, r.started_at, r.finished_at").
		Order("r.created_at DESC, r.id DESC").Offset((page - 1) * adminPageSize).Limit(adminPageSize).Scan(&rows).Error; err != nil {
		adminFail(c, http.StatusInternalServerError, "加载运行记录失败，请重试")
		return
	}
	for i := range rows {
		if rows[i].StartedAt != nil && rows[i].FinishedAt != nil {
			rows[i].Duration = rows[i].FinishedAt.Sub(*rows[i].StartedAt).Round(time.Millisecond).String()
		}
	}
	if rows == nil {
		rows = []adminRuntimeRun{}
	}
	checks := []bots.RuntimeCheck{{Name: "Scheduler", Detail: "Scheduler is unavailable"}}
	if ct.BotScheduler != nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		checks = ct.BotScheduler.RuntimeChecks(ctx)
		cancel()
	}
	adminChecks := make([]adminRuntimeCheck, len(checks))
	for i, check := range checks {
		adminChecks[i] = adminRuntimeCheck{Name: check.Name, Ready: check.Ready, Pending: check.Pending, Detail: check.Detail}
	}
	adminJSON(c, gin.H{"checks": adminChecks, "runs": rows, "total": total, "page": page, "pages": pages})
}

func validRuntimeStatus(state string) bool {
	switch state {
	case "all", bots.Queued, bots.Running, bots.Completed, bots.Failed, bots.Cancelled:
		return true
	default:
		return false
	}
}

func runtimeRunQuery(state, search string) *gorm.DB {
	query := database.GetDB().Table("bot_runs AS r").Joins("LEFT JOIN bots AS b ON b.id = r.bot_id AND b.user_id = r.user_id")
	if state != "all" {
		query = query.Where("r.status = ?", state)
	}
	if search != "" {
		query = query.Where("(r.id = ? OR r.bot_id = ? OR CAST(r.user_id AS TEXT) = ? OR LOWER(b.name) LIKE ?)", search, search, search, "%"+strings.ToLower(search)+"%")
	}
	return query
}

// AdminClearRuntime deletes execution history matching the current filter.
func (ct *Ctx) AdminClearRuntime(c *gin.Context) {
	search := strings.TrimSpace(c.Query("q"))
	state := c.DefaultQuery("status", bots.Failed)
	if len(search) > 200 {
		adminFail(c, http.StatusBadRequest, "筛选条件无效")
		return
	}
	if !validRuntimeStatus(state) {
		adminFail(c, http.StatusBadRequest, "运行状态无效")
		return
	}
	var rows []struct {
		ID string
	}
	if err := runtimeRunQuery(state, search).Select("r.id").Scan(&rows).Error; err != nil {
		adminFail(c, http.StatusInternalServerError, "清除运行记录失败，请重试")
		return
	}
	deleted := 0
	for start := 0; start < len(rows); start += 500 {
		end := min(start+500, len(rows))
		batch := make([]string, 0, end-start)
		for _, row := range rows[start:end] {
			batch = append(batch, row.ID)
		}
		err := database.GetDB().Transaction(func(tx *gorm.DB) error {
			if err := tx.Where("run_id IN ?", batch).Delete(&models.ChannelDelivery{}).Error; err != nil {
				return err
			}
			if err := tx.Where("run_id IN ?", batch).Delete(&models.BotToolEvent{}).Error; err != nil {
				return err
			}
			return tx.Where("id IN ?", batch).Delete(&models.BotRun{}).Error
		})
		if err != nil {
			adminFail(c, http.StatusInternalServerError, "清除运行记录失败，请重试")
			return
		}
		deleted += len(batch)
	}
	adminJSON(c, gin.H{"deleted": deleted})
}
