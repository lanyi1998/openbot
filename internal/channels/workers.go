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
	for {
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
	m.db.Model(&models.ChannelBinding{}).Where("id = ? AND status = ?", id, "connected").Updates(map[string]any{"status": "expired", "secret": "", "cursor": ""})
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
				err = m.accept(b, events, next)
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
		wait(ctx, delay)
		delay = min(60*time.Second, delay*2)
	}
}

func (m *Manager) deliver(ctx context.Context, b models.ChannelBinding, p Plugin, state string) {
	for wait(ctx, 2*time.Second) {
		if err := m.sendNext(ctx, b, p, state); errors.Is(err, ErrExpired) {
			m.expire(b.ID)
			return
		}
	}
}

func (m *Manager) sendNext(ctx context.Context, b models.ChannelBinding, p Plugin, state string) error {
	var run models.BotRun
	active := m.db.Model(&models.ChannelBinding{}).Select("id").Where("id = ? AND status = ?", b.ID, "connected")
	err := m.db.Where("channel_id IN (?) AND delivery_at IS NOT NULL", active).Order("finished_at,id").Limit(1).Find(&run).Error
	if err != nil || run.DeliveryAt == nil {
		return err
	}
	if time.Now().Before(*run.DeliveryAt) || run.ChannelEvent == nil {
		return nil
	}
	// Lease the reply before network I/O. A crashed sender can be retried with the same client ID.
	lease := time.Now().Add(time.Minute)
	claim := m.db.Model(&models.BotRun{}).Where("id = ? AND channel_id IN (?) AND delivery_at <= ?", run.ID, active, time.Now()).Update("delivery_at", lease)
	if claim.Error != nil || claim.RowsAffected != 1 {
		return claim.Error
	}
	route, err := credentials.Decrypt(m.key, "route:"+*run.ChannelEvent, run.ChannelRoute)
	if err == nil {
		sendCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err = p.Send(sendCtx, state, route, run.ID, run.ChannelReply)
		cancel()
	}
	update := map[string]any{"delivery_at": nil, "channel_reply": "", "channel_route": ""}
	if err != nil {
		attempts := run.DeliveryAttempts + 1
		update = map[string]any{"delivery_attempts": attempts, "delivery_at": time.Now().Add(time.Second << attempts)}
		if attempts >= 5 || errors.Is(err, ErrExpired) {
			update["delivery_at"] = nil
			update["channel_route"] = ""
			update["channel_reply"] = ""
		}
	}
	if dbErr := m.db.Model(&models.BotRun{}).Where("id = ? AND delivery_at IS NOT NULL", run.ID).Updates(update).Error; dbErr != nil {
		return dbErr
	}
	return err
}
