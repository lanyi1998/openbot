package channels

import (
	"context"
	"errors"
	"sync"
	"time"

	"project/internal/credentials"
	"project/internal/models"
)

// Run follows the control server lifetime, independently of idle Bot containers.
func (m *Manager) Run(ctx context.Context) {
	workers := map[string]context.CancelFunc{}
	var wg sync.WaitGroup
	defer func() {
		for _, stop := range workers {
			stop()
		}
		wg.Wait()
	}()
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	var nextCleanup time.Time
	for {
		if now := time.Now(); !now.Before(nextCleanup) {
			if err := expireChallenges(m.db, now); err == nil {
				nextCleanup = now.Add(time.Minute)
			}
		}
		var bindings []models.ChannelBinding
		activeBots := m.db.Model(&models.Bot{}).Select("id").Where("deleting = ?", false)
		if err := m.db.Where("status = ? AND bot_id IN (?)", "connected", activeBots).Find(&bindings).Error; err == nil {
			live := map[string]bool{}
			for _, b := range bindings {
				p := m.plugins[b.Kind]
				if p == nil {
					continue
				}
				live[b.ID] = true
				if workers[b.ID] != nil {
					continue
				}
				secret, err := credentials.Decrypt(m.key, "channel:"+b.ID, b.Secret)
				if err != nil {
					m.expire(b.ID)
					continue
				}
				job, stop := context.WithCancel(ctx)
				workers[b.ID] = stop
				wg.Go(func() { m.receive(job, b, p, secret) })
				wg.Go(func() { m.deliver(job, b, p, secret) })
			}
			for id, stop := range workers {
				if !live[id] {
					stop()
					delete(workers, id)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (m *Manager) expire(id string) {
	m.db.Model(&models.ChannelBinding{}).Where("id = ? AND status = ?", id, "connected").Updates(map[string]any{"status": "expired", "secret": "", "cursor": "", "last_route": "", "last_event": ""})
}

// RetryAfter is the minimum delay returned by a rate-limited provider.
type RetryAfter struct{ Delay time.Duration }

func (*RetryAfter) Error() string { return "channel rate limited" }

func retryDelay(err error, defaultDelay time.Duration) time.Duration {
	var limited *RetryAfter
	if errors.As(err, &limited) {
		return max(defaultDelay, limited.Delay)
	}
	return defaultDelay
}

func wait(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func (m *Manager) receive(ctx context.Context, b models.ChannelBinding, p Plugin, state string) {
	delay := time.Second
	for ctx.Err() == nil {
		events, next, err := p.Receive(ctx, state, b.Cursor)
		if errors.Is(err, ErrExpired) {
			m.expire(b.ID)
			return
		}
		if err == nil {
			if next == "" {
				next = b.Cursor
			}
			progressed := next != b.Cursor
			if len(events) > 0 || progressed {
				err = m.accept(ctx, b, events, next)
			}
			if err == nil {
				b.Cursor = next
				delay = time.Second
				if !progressed || len(events) == 0 {
					wait(ctx, time.Second)
				}
				continue
			}
		}
		if errors.Is(err, ErrExpired) {
			m.expire(b.ID)
			return
		}
		wait(ctx, retryDelay(err, delay))
		delay = min(60*time.Second, delay*2)
	}
}

func (m *Manager) deliver(ctx context.Context, b models.ChannelBinding, p Plugin, state string) {
	for wait(ctx, 2*time.Second) {
		err := m.sendNext(ctx, b, p, state)
		if d := retryDelay(err, 0); d > 0 {
			wait(ctx, d)
		}
		if errors.Is(err, ErrExpired) {
			m.expire(b.ID)
			return
		}
	}
}

func (m *Manager) sendNext(ctx context.Context, b models.ChannelBinding, p Plugin, state string) error {
	var job models.ChannelDelivery
	active := m.db.Model(&models.ChannelBinding{}).Select("id").Where("id = ? AND user_id = ? AND bot_id = ? AND status = ?", b.ID, b.UserID, b.BotID, "connected")
	now := time.Now()
	result := m.db.Where("channel_id IN (?) AND delivery_at <= ?", active, now).Order("created_at,run_id").Limit(1).Find(&job)
	if result.Error != nil || result.RowsAffected == 0 {
		return result.Error
	}
	// Lease this destination only. All retries keep the original client ID.
	claim := m.db.Model(&job).Where("channel_id IN (?) AND delivery_at <= ?", active, now).Update("delivery_at", now.Add(2*time.Minute))
	if claim.Error != nil || claim.RowsAffected != 1 {
		return claim.Error
	}
	// An unsolicited delivery uses the latest owner route for this login.
	// A conversational reply always uses its own event, even after newer input.
	var current models.ChannelBinding
	result = m.db.Select("last_event", "last_route").Where("id IN (?)", active).Limit(1).Find(&current)
	if result.Error != nil || result.RowsAffected == 0 {
		return result.Error
	}
	event, route := job.ChannelEvent, job.ChannelRoute
	if event == "" {
		event, route = current.LastEvent, current.LastRoute
	}
	var err error
	if route != "" {
		route, err = credentials.Decrypt(m.key, "route:"+event, route)
	}
	if err == nil {
		err = m.sendReply(ctx, p, state, route, &job)
	}
	if err == nil || job.DeliveryAttempts >= 4 || errors.Is(err, ErrExpired) {
		if dbErr := m.db.Delete(&job).Error; dbErr != nil {
			return dbErr
		}
		return err
	}
	attempts := job.DeliveryAttempts + 1
	if dbErr := m.db.Model(&job).Updates(map[string]any{"delivery_attempts": attempts, "delivery_at": time.Now().Add(retryDelay(err, time.Second<<attempts))}).Error; dbErr != nil {
		return dbErr
	}
	return err
}
