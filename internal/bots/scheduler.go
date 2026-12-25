package bots

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"project/internal/attachments"
	"project/internal/llm"
	"project/internal/mcpregistry"
	"project/internal/models"

	"gorm.io/gorm"
)

type activeRun struct {
	mcpToken   string
	mcpHandler http.Handler
	run        models.BotRun
	token      string
	ctx        context.Context
	cancel     context.CancelFunc
}

type activeGroupRun struct {
	run    models.GroupRun
	ctx    context.Context
	cancel context.CancelFunc
}

type activeGroupTurn struct {
	ctx      context.Context
	token    string
	bot      models.Bot
	messages []llm.Message
	output   *replyOutput
	exec     *groupExecution
	files    []models.GroupAttachment
	kind     string
	turnID   string
	depth    int
	mu       sync.Mutex
	started  bool
	result   string
	usage    llm.Usage
	err      error
}

type Scheduler struct {
	Store            Store
	Files            attachments.Service
	MCP              *mcpregistry.Registry
	Model            ModelClient
	Runtime          Runtime
	MaxWorkers       int
	MaxUserWorkers   int
	Streams          *StreamHub
	groupStreams     *GroupStreamHub
	wake             chan struct{}
	mu               sync.Mutex
	active           map[string]activeRun
	groupActive      map[string]*activeGroupRun
	groupTurns       map[string]*activeGroupTurn
	recoveryRequired bool
	recoveryComplete bool
	schedulerIssue   string
	wg               sync.WaitGroup
	cancel           context.CancelFunc
	done             chan struct{}
}

func NewScheduler(store Store, model ModelClient, runtime Runtime, workers int) *Scheduler {
	if workers < 1 {
		workers = 2
	}
	return &Scheduler{Store: store, Files: attachments.Local(), Model: model, Runtime: runtime, MaxWorkers: workers, MaxUserWorkers: 1, Streams: NewStreamHub(), groupStreams: NewGroupStreamHub(), wake: make(chan struct{}, 1), active: map[string]activeRun{}, groupActive: map[string]*activeGroupRun{}, groupTurns: map[string]*activeGroupTurn{}, done: make(chan struct{})}
}

func (s *Scheduler) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	go s.loop(ctx)
}

func (s *Scheduler) Close() {
	if s.cancel != nil {
		s.cancel()
		<-s.done
	}
}

func (s *Scheduler) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Scheduler) loop(ctx context.Context) {
	defer close(s.done)
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	recovered := false
	imageMaintainer, managesImage := s.Runtime.(interface{ EnsureRuntimeImage(context.Context) error })
	imageReady := !managesImage
	var nextImageCheck time.Time
	for {
		if ctx.Err() != nil {
			break
		}
		if !recovered {
			recovery, cancel := context.WithTimeout(ctx, 30*time.Second)
			err := s.Runtime.Recover(recovery)
			cancel()
			if err == nil {
				err = s.Store.DB.Transaction(func(tx *gorm.DB) error {
					runningIDs := tx.Model(&models.BotRun{}).Select("id").Where("status = ?", Running)
					for _, model := range []any{&models.BotToolEvent{}, &models.BotToolUsage{}} {
						if err := tx.Model(model).Where("status = ? AND run_id IN (?)", Running, runningIDs).Update("status", "interrupted").Error; err != nil {
							return err
						}
					}
					if err := tx.Model(&models.BotRun{}).Where("status = ?", Running).Updates(map[string]any{"status": Failed, "error": "Execution interrupted by server restart", "failure_stage": "Server recovery", "failure_detail": "The control process restarted while this run was active", "finished_at": time.Now()}).Error; err != nil {
						return err
					}
					if err := tx.Model(&models.GroupTurn{}).Where("status = ?", Running).Updates(map[string]any{"status": Failed, "error": "Execution interrupted by server restart", "failure_stage": "Server recovery", "failure_detail": "The control process restarted while this turn was active", "finished_at": time.Now()}).Error; err != nil {
						return err
					}
					return tx.Model(&models.GroupRun{}).Where("status = ?", Running).Updates(map[string]any{"status": Failed, "error": "Execution interrupted by server restart", "failure_stage": "Server recovery", "failure_detail": "The control process restarted while this run was active", "finished_at": time.Now()}).Error
				})
			}
			recovered = err == nil
			s.mu.Lock()
			s.recoveryComplete = recovered
			if err == nil {
				s.schedulerIssue = ""
			} else {
				s.schedulerIssue = "Docker recovery: " + describeFailure("Docker recovery", err).Detail
			}
			s.mu.Unlock()
			if err != nil {
				log.Printf("OpenBot runtime recovery: %s", describeFailure("Docker recovery", err).Detail)
			}
		}
		if recovered {
			s.mu.Lock()
			recovering := s.recoveryRequired
			idle := s.activeCountLocked() == 0
			s.mu.Unlock()
			if recovering && idle {
				recovery, cancel := context.WithTimeout(ctx, 30*time.Second)
				err := s.Runtime.Recover(recovery)
				cancel()
				if err == nil {
					s.mu.Lock()
					s.recoveryRequired = false
					s.schedulerIssue = ""
					s.mu.Unlock()
					recovering = false
				} else {
					s.mu.Lock()
					s.schedulerIssue = "Container cleanup: " + describeFailure("Docker recovery", err).Detail
					s.mu.Unlock()
					log.Printf("OpenBot is retrying container cleanup: %s", describeFailure("Docker recovery", err).Detail)
				}
			}
			if managesImage && idle && !recovering && !time.Now().Before(nextImageCheck) {
				err := imageMaintainer.EnsureRuntimeImage(ctx)
				imageReady = err == nil
				nextImageCheck = time.Now().Add(30 * time.Second)
				if err != nil && ctx.Err() == nil {
					log.Printf("OpenBot runtime image: %s", describeFailure("Docker runtime image", err).Detail)
				}
			}
			if err := s.Store.Schedule(time.Now()); err != nil {
				log.Print("OpenBot routine scheduling failed")
			}
			s.dispatch(ctx, imageReady)
		}
		select {
		case <-ctx.Done():
		case <-s.wake:
		case <-ticker.C:
		}
	}
	s.wg.Wait()
}

func (s *Scheduler) dispatch(ctx context.Context, imageReady bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recoveryRequired || s.activeCountLocked() >= s.MaxWorkers {
		return
	}
	s.schedulerIssue = ""
	var deleting []models.Bot
	if err := s.Store.DB.Where("deleting = ?", true).Limit(20).Find(&deleting).Error; err != nil {
		s.schedulerIssue = "Load pending Bot deletions: " + describeFailure("Scheduler", err).Detail
		return
	}
	for _, bot := range deleting {
		if s.activeCountLocked() >= s.MaxWorkers {
			return
		}
		if _, ok := s.active[bot.ID]; ok || s.userBusy(bot.UserID) {
			continue
		}
		job, cancel := context.WithTimeout(ctx, 45*time.Second)
		s.active[bot.ID] = activeRun{run: models.BotRun{UserID: bot.UserID}, ctx: job, cancel: cancel}
		s.wg.Add(1)
		go func(bot models.Bot) {
			defer s.release(bot.ID)
			if err := s.Runtime.Delete(job, bot); err != nil {
				log.Print("OpenBot container deletion will retry")
				return
			}
			if err := s.Files.DeleteBot(bot.UserID, bot.ID); err != nil {
				log.Print("OpenBot attachment deletion will retry")
				return
			}
			if err := s.Store.Remove(bot); err != nil {
				log.Print("OpenBot database deletion will retry")
			}
		}(bot)
	}
	if !imageReady || s.activeCountLocked() >= s.MaxWorkers {
		return
	}
	var queued []models.BotRun
	if err := s.Store.DB.Where("status = ?", Queued).Order("created_at, id").Limit(max(20, (s.MaxWorkers-s.activeCountLocked())*4)).Find(&queued).Error; err != nil {
		s.schedulerIssue = "Load queued runs: " + describeFailure("Scheduler", err).Detail
		return
	}
	for _, run := range queued {
		if s.activeCountLocked() >= s.MaxWorkers {
			return
		}
		if _, active := s.active[run.BotID]; active || s.userAtCapacityLocked(run.UserID) {
			continue
		}
		bot, err := s.Store.Bot(run.UserID, run.BotID)
		if err != nil {
			s.schedulerIssue = "Load queued Bot: " + describeFailure("Scheduler", err).Detail
			continue
		}
		// Only administrator-created active accounts may execute queued tasks.
		var count int64
		if err := s.Store.DB.Model(&models.User{}).Where("id = ? AND is_delete = ?", run.UserID, false).Count(&count).Error; err != nil {
			s.schedulerIssue = "Check queued run account: " + describeFailure("Scheduler", err).Detail
			continue
		}
		if count == 0 {
			s.fail(run, "User account is inactive", "Account validation", nil)
			continue
		}
		now := time.Now()
		result := s.Store.DB.Model(&models.BotRun{}).Where("id = ? AND status = ?", run.ID, Queued).Updates(map[string]any{"status": Running, "started_at": now})
		if result.Error != nil || result.RowsAffected != 1 {
			if result.Error != nil {
				s.schedulerIssue = "Claim queued run: " + describeFailure("Scheduler", result.Error).Detail
			}
			continue
		}
		run.Status = Running
		job, cancel := context.WithTimeout(ctx, 7*24*time.Hour)
		token := base64.RawURLEncoding.EncodeToString(randomToken())
		s.active[bot.ID] = activeRun{run: run, token: token, ctx: job, cancel: cancel}
		s.wg.Add(1)
		go s.executeContainer(job, bot, run, token)
	}
	s.dispatchGroupsLocked(ctx)
}

func randomToken() []byte {
	data := make([]byte, 32)
	if _, err := rand.Read(data); err != nil {
		panic(err)
	}
	return data
}

func (s *Scheduler) activeCountLocked() int {
	return len(s.active) + len(s.groupActive)
}

func (s *Scheduler) userWorkersLocked() int {
	if s.MaxUserWorkers < 1 {
		return 1
	}
	return s.MaxUserWorkers
}

func (s *Scheduler) userActiveCountLocked(user uint64) int {
	count := 0
	for _, active := range s.active {
		if active.run.UserID == user {
			count++
		}
	}
	for _, active := range s.groupActive {
		if active.run.UserID == user {
			count++
		}
	}
	return count
}

func (s *Scheduler) userAtCapacityLocked(user uint64) bool {
	return s.userActiveCountLocked(user) >= s.userWorkersLocked()
}

func (s *Scheduler) saturatedUsersLocked() []uint64 {
	result := []uint64{}
	seen := map[uint64]bool{}
	for _, active := range s.active {
		if !seen[active.run.UserID] && s.userAtCapacityLocked(active.run.UserID) {
			seen[active.run.UserID] = true
			result = append(result, active.run.UserID)
		}
	}
	for _, active := range s.groupActive {
		if !seen[active.run.UserID] && s.userAtCapacityLocked(active.run.UserID) {
			seen[active.run.UserID] = true
			result = append(result, active.run.UserID)
		}
	}
	return result
}

func (s *Scheduler) groupBusyLocked(groupID string) bool {
	for _, active := range s.groupActive {
		if active.run.GroupID == groupID {
			return true
		}
	}
	var external int64
	if err := s.Store.DB.Model(&models.GroupRun{}).Where("group_id = ? AND status = ? AND parent_run_id <> ''", groupID, Running).Count(&external).Error; err == nil && external > 0 {
		return true
	}
	return false
}

func (s *Scheduler) userBusy(user uint64) bool {
	for _, active := range s.active {
		if active.run.UserID == user {
			return true
		}
	}
	for _, active := range s.groupActive {
		if active.run.UserID == user {
			return true
		}
	}
	return false
}

func (s *Scheduler) dispatchGroupsLocked(ctx context.Context) {
	for attempt := 0; attempt < 100 && s.activeCountLocked() < s.MaxWorkers; attempt++ {
		var candidates []models.GroupRun
		query := s.Store.DB.Where("status = ?", Queued)
		if busyUsers := s.saturatedUsersLocked(); len(busyUsers) > 0 {
			query = query.Where("user_id NOT IN ?", busyUsers)
		}
		if err := query.Order("created_at, id").Limit(50).Find(&candidates).Error; err != nil {
			log.Printf("OpenBot group queue unavailable: %s", describeFailure("Scheduler", err).Detail)
			return
		}
		if len(candidates) == 0 {
			return
		}
		claimed := false
		for _, run := range candidates {
			if s.activeCountLocked() >= s.MaxWorkers {
				return
			}
			if s.userAtCapacityLocked(run.UserID) || s.groupBusyLocked(run.GroupID) {
				continue
			}
			var count int64
			if err := s.Store.DB.Model(&models.User{}).Where("id = ? AND is_delete = ?", run.UserID, false).Count(&count).Error; err != nil {
				log.Printf("OpenBot group account check failed: %s", describeFailure("Scheduler", err).Detail)
				return
			}
			if count == 0 {
				s.failGroupRun(run, "User account is inactive", "Account validation", nil)
				continue
			}
			now := time.Now()
			result := s.Store.DB.Model(&models.GroupRun{}).Where("id = ? AND status = ?", run.ID, Queued).Updates(map[string]any{"status": Running, "started_at": now})
			if result.Error != nil {
				log.Printf("OpenBot group claim failed: %s", describeFailure("Scheduler", result.Error).Detail)
				return
			}
			if result.RowsAffected != 1 {
				continue
			}
			run.Status = Running
			run.StartedAt = &now
			job, cancel := context.WithTimeout(ctx, 7*24*time.Hour)
			s.groupActive[run.ID] = &activeGroupRun{run: run, ctx: job, cancel: cancel}
			s.wg.Add(1)
			go s.executeGroupRun(job, run)
			claimed = true
			break
		}
		if !claimed {
			return
		}
	}
}

func (s *Scheduler) releaseGroupRun(runID string) {
	s.mu.Lock()
	if active, ok := s.groupActive[runID]; ok {
		active.cancel()
		delete(s.groupActive, runID)
	}
	s.mu.Unlock()
	s.wg.Done()
	s.Wake()
}

func (s *Scheduler) release(botID string) {
	s.mu.Lock()
	if active, ok := s.active[botID]; ok {
		active.cancel()
		delete(s.active, botID)
	}
	s.mu.Unlock()
	s.wg.Done()
	// The next dispatch tick also retries failed deletion and avoids a tight retry loop.
}

func (s *Scheduler) executeContainer(ctx context.Context, bot models.Bot, run models.BotRun, token string) {
	defer s.release(bot.ID)
	ctx = withRuntimeKey(ctx, run.ID)
	err := s.Runtime.Run(ctx, bot, Bootstrap{URL: "/api/v1/internal/runs/" + run.ID + "/execute", Token: token})
	if err != nil {
		if errors.Is(err, ErrCleanupPending) {
			s.mu.Lock()
			s.recoveryRequired = true
			s.schedulerIssue = "Container cleanup is pending"
			s.mu.Unlock()
		}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = stageError("Runtime execution timeout", "Run exceeded its execution time limit", err)
	}
	s.fail(run, "Bot execution did not complete", "Runtime execution", err)
}

func (s *Scheduler) fail(run models.BotRun, message, stage string, cause error) {
	s.failWithUsage(run, message, stage, cause, llm.Usage{})
}

func (s *Scheduler) failWithUsage(run models.BotRun, message, stage string, cause error, usage llm.Usage) {
	failure := describeFailure(stage, cause)
	if cause == nil {
		failure.Detail = message
	}
	userMessage := friendlyFailureMessage(run.ID, stage, message, cause, failure)
	failed := false
	err := s.finalizeStreamSegments(run.ID, Failed, func(segments []string) error {
		return s.Store.DB.Transaction(func(tx *gorm.DB) error {
			result := tx.Model(&models.BotRun{}).Where("id = ? AND user_id = ? AND bot_id = ? AND status IN ?", run.ID, run.UserID, run.BotID, []string{Running, Queued}).
				Updates(map[string]any{"status": Failed, "error": userMessage, "failure_stage": clip(failure.Stage, 80), "failure_detail": clip(failure.Detail, 1000), "finished_at": time.Now(), "input_tokens": usage.Input, "output_tokens": usage.Output})
			if result.Error != nil || result.RowsAffected == 0 {
				return result.Error
			}
			failed = true
			if err := saveAssistantReplies(tx, run, segments); err != nil {
				return err
			}
			return tx.Create(&models.BotMessage{UserID: run.UserID, BotID: run.BotID, RunID: run.ID, Role: "event", Content: userMessage}).Error
		})
	})
	if err != nil {
		log.Printf("OpenBot run %s failure could not be persisted: %s — %s", run.ID, failure.Stage, clip(failure.Detail, 1000))
	} else if failed {
		log.Printf("OpenBot run %s failed: %s — %s", run.ID, failure.Stage, clip(failure.Detail, 1000))
		s.finishParentGroupRuns(run.ID, Failed, userMessage)
	}
}

func (s *Scheduler) Cancel(user uint64, botID, runID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.finalizeStreamSegments(runID, Cancelled, func(segments []string) error {
		return s.Store.cancelWithReplies(user, botID, runID, segments)
	}); err != nil {
		return err
	}
	if active, ok := s.active[botID]; ok && active.run.ID == runID && active.run.UserID == user {
		active.cancel()
	}
	s.finishParentGroupRuns(runID, Cancelled, "")
	return nil
}

func (s *Scheduler) Delete(user uint64, botID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.Store.MarkDeleting(user, botID); err != nil {
		return err
	}
	if active, ok := s.active[botID]; ok && active.run.UserID == user {
		active.cancel()
	}
	s.Wake()
	return nil
}

func (s *Scheduler) CancelGroup(user uint64, groupID, runID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if active, ok := s.groupActive[runID]; ok && active.run.UserID == user && active.run.GroupID == groupID {
		active.cancel()
		return nil
	}
	var external models.GroupRun
	if err := s.Store.DB.Where("id = ? AND user_id = ? AND group_id = ? AND status = ? AND parent_run_id <> ''", runID, user, groupID, Running).First(&external).Error; err == nil {
		now := time.Now()
		if err := s.Store.DB.Model(&models.BotRun{}).Where("id = ? AND user_id = ? AND status IN ?", external.ParentRunID, user, []string{Running, Queued}).Updates(map[string]any{"status": Cancelled, "finished_at": now}).Error; err != nil {
			return err
		}
		for _, active := range s.active {
			if active.run.ID == external.ParentRunID && active.run.UserID == user {
				active.cancel()
				break
			}
		}
		if err := s.Store.DB.Model(&models.GroupRun{}).Where("id = ? AND status = ?", runID, Running).Updates(map[string]any{"status": Cancelled, "finished_at": now}).Error; err != nil {
			return err
		}
		_ = s.Store.DB.Model(&models.GroupTurn{}).Where("run_id = ? AND status = ?", runID, Running).Updates(map[string]any{"status": Cancelled, "error": "Bot turn was cancelled", "finished_at": now}).Error
		s.groupStream().Finish(runID, Cancelled, "")
		return nil
	}
	return s.Store.cancelQueuedGroupRun(user, groupID, runID)
}

func (s *Scheduler) DeleteGroup(user uint64, groupID string) error {
	var count int64
	if err := s.Store.DB.Model(&models.GroupRun{}).Where("user_id = ? AND group_id = ? AND status IN ?", user, groupID, []string{Queued, Running}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrConflict
	}
	if err := s.Store.DeleteGroup(user, groupID); err != nil {
		return err
	}
	if err := s.Files.DeleteGroup(user, groupID); err != nil {
		log.Printf("OpenBot group attachments cleanup failed: %s", describeFailure("Group deletion", err).Detail)
	}
	return nil
}

var ErrUnauthorized = errors.New("invalid runtime credential")

func (s *Scheduler) Execute(ctx context.Context, runID, token string, skills []string) error {
	s.mu.Lock()
	var active activeRun
	for _, item := range s.active {
		if item.run.ID == runID && item.token != "" && subtle.ConstantTimeCompare([]byte(item.token), []byte(token)) == 1 {
			active = item
			break
		}
	}
	s.mu.Unlock()
	if active.token == "" || active.ctx.Err() != nil {
		return ErrUnauthorized
	}
	run := active.run
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ctx = withRuntimeKey(ctx, run.ID)
	stop := context.AfterFunc(active.ctx, cancel)
	defer stop()
	// A run can incur one inference sequence, even if a credential is replayed.
	result := s.Store.DB.Model(&models.BotRun{}).Where("id = ? AND status = ? AND claimed = ?", run.ID, Running, false).Update("claimed", true)
	if result.Error != nil {
		s.fail(run, "Bot execution did not complete", "Run claim", result.Error)
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrUnauthorized
	}
	bot, err := s.Store.Bot(run.UserID, run.BotID)
	if err != nil {
		s.fail(run, "Bot execution did not complete", "Load Bot", err)
		return err
	}
	ctx = llm.WithSessionID(ctx, bot.ID)
	ctx = llm.WithBotID(ctx, bot.ID)
	files, err := s.importAttachments(ctx, bot, run)
	if err != nil {
		s.fail(run, "Unable to transfer attachments to the Bot", "Attachment transfer", err)
		return err
	}
	attachmentText, images, err := s.inputAttachmentContext(files)
	if err != nil {
		s.fail(run, "Unable to read attachments", "Attachment input", err)
		return err
	}
	messages, usage, err := s.Store.contextWithAttachments(ctx, s.Model, bot, run, skills, attachmentText)
	if err == nil && len(images) > 0 {
		messages[len(messages)-1].Images = images
	}
	if err != nil {
		s.failWithUsage(run, "Unable to prepare conversation context", "Conversation context", err, usage)
		return err
	}

	output := s.replyOutput(run.ID)
	_, turnUsage, err := s.replyWithOutput(ctx, run, messages, output, true)
	usage.Input += turnUsage.Input
	usage.Output += turnUsage.Output
	if err != nil {
		message := "LLM request failed"
		stage := "Model request"
		if errors.Is(err, ErrContextBudget) {
			message = "Conversation exceeds the configured model context budget"
			stage = "Conversation context"
		}
		s.failWithUsage(run, message, stage, err, usage)
		return err
	}
	if err := s.finishSegments(run, output.visibleSegments(), usage); err != nil {
		s.failWithUsage(run, "Bot execution did not complete", "Persist response", err, usage)
		return err
	}
	return nil
}

func (s *Scheduler) finish(run models.BotRun, reply string, usage llm.Usage) error {
	return s.finishSegments(run, []string{reply}, usage)
}

func (s *Scheduler) finishSegments(run models.BotRun, segments []string, usage llm.Usage) error {
	err := s.finalizeStreamSegments(run.ID, Completed, func(_ []string) error {
		return s.Store.DB.Transaction(func(tx *gorm.DB) error {
			result := tx.Model(&models.BotRun{}).Where("id = ? AND user_id = ? AND bot_id = ? AND status = ?", run.ID, run.UserID, run.BotID, Running).
				Updates(map[string]any{"status": Completed, "finished_at": time.Now(), "input_tokens": usage.Input, "output_tokens": usage.Output})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrConflict
			}
			if err := saveAssistantReplies(tx, run, segments); err != nil {
				return err
			}
			return tx.Model(&models.Bot{}).Where("user_id = ? AND id = ?", run.UserID, run.BotID).Update("updated_at", time.Now()).Error
		})
	})
	if err == nil {
		s.finishParentGroupRuns(run.ID, Completed, "")
	}
	return err
}

func (s *Scheduler) finalizeStreamSegments(runID, status string, persist func([]string) error) error {
	if s.Streams == nil {
		return persist(nil)
	}
	return s.Streams.FinalizeSegments(runID, status, persist)
}

// Subscribe attaches a client to a run's live reply stream.
func (s *Scheduler) Subscribe(runID string) *StreamSubscription {
	if s.Streams == nil {
		s.Streams = NewStreamHub()
	}
	return s.Streams.Subscribe(runID)
}
