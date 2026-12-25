package bots

import (
	"crypto/rand"
	"encoding/base64"
	"strings"

	"project/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (s Store) Shares(user uint64) ([]models.ChatShare, error) {
	result := []models.ChatShare{}
	err := s.DB.Where("user_id = ?", user).Order("created_at DESC").Find(&result).Error
	return result, err
}

func (s Store) CreateShare(user uint64, targetType, targetID string) (models.ChatShare, error) {
	targetType = strings.TrimSpace(targetType)
	targetID = strings.TrimSpace(targetID)
	var name string
	switch targetType {
	case models.ShareTargetBot:
		bot, err := s.Bot(user, targetID)
		if err != nil {
			return models.ChatShare{}, err
		}
		name = bot.Name
	case models.ShareTargetGroup:
		group, err := s.Group(user, targetID)
		if err != nil {
			return models.ChatShare{}, err
		}
		name = group.Name
	default:
		return models.ChatShare{}, ErrInvalid
	}
	var existing models.ChatShare
	err := s.DB.Where("user_id = ? AND target_type = ? AND target_id = ?", user, targetType, targetID).First(&existing).Error
	if err == nil {
		if existing.TargetName != name {
			_ = s.DB.Model(&existing).Update("target_name", name).Error
			existing.TargetName = name
		}
		return existing, nil
	}
	if err != gorm.ErrRecordNotFound {
		return models.ChatShare{}, err
	}
	for attempt := 0; attempt < 5; attempt++ {
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return models.ChatShare{}, err
		}
		share := models.ChatShare{ID: uuid.NewString(), UserID: user, Token: base64.RawURLEncoding.EncodeToString(raw), TargetType: targetType, TargetID: targetID, TargetName: name}
		if err := s.DB.Create(&share).Error; err != nil {
			return models.ChatShare{}, err
		}
		return share, nil
	}
	return models.ChatShare{}, ErrConflict
}

func (s Store) DeleteShare(user uint64, shareID string) error {
	result := s.DB.Where("user_id = ? AND id = ?", user, shareID).Delete(&models.ChatShare{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (s Store) ShareByToken(token string) (models.ChatShare, error) {
	var share models.ChatShare
	if strings.TrimSpace(token) == "" {
		return share, gorm.ErrRecordNotFound
	}
	err := s.DB.Where("token = ?", token).First(&share).Error
	return share, err
}
