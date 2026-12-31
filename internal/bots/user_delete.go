package bots

import (
	"context"
	"time"

	"project/internal/models"

	"gorm.io/gorm"
)

// DeleteUser removes a user along with all Bots, groups, messages, files and workspace data.
func (s *Scheduler) DeleteUser(ctx context.Context, user uint64) error {
	if err := s.Store.DB.Model(&models.User{}).Where("id = ?", user).Update("is_delete", true).Error; err != nil {
		return err
	}
	revert := func(err error) error {
		_ = s.Store.DB.Model(&models.User{}).Where("id = ?", user).Update("is_delete", false).Error
		return err
	}
	s.mu.Lock()
	for _, active := range s.active {
		if active.run.UserID == user && active.cancel != nil {
			active.cancel()
		}
	}
	for _, active := range s.groupActive {
		if active.run.UserID == user && active.cancel != nil {
			active.cancel()
		}
	}
	s.mu.Unlock()
	deadline := time.Now().Add(30 * time.Second)
	for {
		s.mu.Lock()
		busy := s.userBusy(user)
		s.mu.Unlock()
		if !busy || time.Now().After(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return revert(ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
	var bots []models.Bot
	if err := s.Store.DB.Where("user_id = ?", user).Find(&bots).Error; err != nil {
		return revert(err)
	}
	for _, bot := range bots {
		if err := s.Runtime.Delete(ctx, bot); err != nil {
			return revert(err)
		}
	}
	if err := s.Files.DeleteUser(user); err != nil {
		return revert(err)
	}
	if storage, ok := s.Runtime.(interface{ DeleteUserStorage(uint64) error }); ok {
		if err := storage.DeleteUserStorage(user); err != nil {
			return revert(err)
		}
	}
	if err := s.Store.DeleteUser(user); err != nil {
		return revert(err)
	}
	return nil
}

func (s Store) DeleteUser(user uint64) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		var groupIDs []string
		if err := tx.Model(&models.GroupChat{}).Where("user_id = ?", user).Pluck("id", &groupIDs).Error; err != nil {
			return err
		}
		if len(groupIDs) > 0 {
			if err := tx.Where("group_id IN ?", groupIDs).Delete(&models.GroupMember{}).Error; err != nil {
				return err
			}
		}
		for _, model := range []any{&models.GroupRoutine{}, &models.GroupTurn{}, &models.GroupRun{}, &models.GroupAttachment{}, &models.GroupMessage{}, &models.GroupChat{}} {
			if err := tx.Where("user_id = ?", user).Delete(model).Error; err != nil {
				return err
			}
		}
		for _, model := range []any{&models.ChannelDelivery{}, &models.ChannelBinding{}, &models.BotAttachment{}, &models.BotMessage{}, &models.BotRun{}, &models.BotToolEvent{}, &models.BotToolUsage{}, &models.DeletedBotUsage{}, &models.BotMemory{}, &models.BotRoutine{}, &models.Bot{}} {
			if err := tx.Where("user_id = ?", user).Delete(model).Error; err != nil {
				return err
			}
		}
		for _, model := range []any{&models.SubscriptionTransaction{}, &models.Subscription{}, &models.UserLLM{}, &models.ChatShare{}} {
			if err := tx.Where("user_id = ?", user).Delete(model).Error; err != nil {
				return err
			}
		}
		return tx.Where("id = ?", user).Delete(&models.User{}).Error
	})
}

// ClearWorkspace removes all Bots, groups, messages, routines, shares and storage for a user
// while keeping the account and profile settings.
func (s *Scheduler) ClearWorkspace(ctx context.Context, user uint64) error {
	s.mu.Lock()
	for _, active := range s.active {
		if active.run.UserID == user && active.cancel != nil {
			active.cancel()
		}
	}
	for _, active := range s.groupActive {
		if active.run.UserID == user && active.cancel != nil {
			active.cancel()
		}
	}
	s.mu.Unlock()
	deadline := time.Now().Add(30 * time.Second)
	for {
		s.mu.Lock()
		busy := s.userBusy(user)
		s.mu.Unlock()
		if !busy || time.Now().After(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	var bots []models.Bot
	if err := s.Store.DB.Where("user_id = ?", user).Find(&bots).Error; err != nil {
		return err
	}
	for _, bot := range bots {
		if err := s.Runtime.Delete(ctx, bot); err != nil {
			return err
		}
	}
	if err := s.Files.DeleteUser(user); err != nil {
		return err
	}
	if storage, ok := s.Runtime.(interface{ DeleteUserStorage(uint64) error }); ok {
		if err := storage.DeleteUserStorage(user); err != nil {
			return err
		}
	}
	return s.Store.ClearWorkspace(user)
}

func (s Store) ClearWorkspace(user uint64) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		var groupIDs []string
		if err := tx.Model(&models.GroupChat{}).Where("user_id = ?", user).Pluck("id", &groupIDs).Error; err != nil {
			return err
		}
		if len(groupIDs) > 0 {
			if err := tx.Where("group_id IN ?", groupIDs).Delete(&models.GroupMember{}).Error; err != nil {
				return err
			}
		}
		for _, model := range []any{&models.GroupRoutine{}, &models.GroupTurn{}, &models.GroupRun{}, &models.GroupAttachment{}, &models.GroupMessage{}, &models.GroupChat{}} {
			if err := tx.Where("user_id = ?", user).Delete(model).Error; err != nil {
				return err
			}
		}
		for _, model := range []any{&models.ChannelDelivery{}, &models.ChannelBinding{}, &models.BotAttachment{}, &models.BotMessage{}, &models.BotRun{}, &models.BotToolEvent{}, &models.BotToolUsage{}, &models.DeletedBotUsage{}, &models.BotMemory{}, &models.BotRoutine{}, &models.Bot{}} {
			if err := tx.Where("user_id = ?", user).Delete(model).Error; err != nil {
				return err
			}
		}
		return tx.Where("user_id = ?", user).Delete(&models.ChatShare{}).Error
	})
}
