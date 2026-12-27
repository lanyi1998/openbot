package llm

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"project/internal/credentials"
	"project/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	userLLMScope = "openbot-user-llm-v1"
	maxUserLLMs  = 20
)

type UserLLMView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	APIFormat string `json:"apiFormat"`
	BaseURL   string `json:"baseUrl"`
	Model     string `json:"model"`
	HasKey    bool   `json:"hasKey"`
}

type UserLLMInput struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	APIFormat string `json:"apiFormat"`
	BaseURL   string `json:"baseUrl"`
	Model     string `json:"model"`
	APIKey    string `json:"apiKey"`
}

type BotModelView struct {
	LLMID string `json:"llmId"`
}

type BotModelInput struct {
	LLMID string `json:"llmId"`
}

func viewUserLLM(row models.UserLLM) UserLLMView {
	return UserLLMView{ID: row.ID, Name: row.Name, APIFormat: NormalizeAPIFormat(row.APIFormat), BaseURL: row.BaseURL, Model: row.Model, HasKey: row.Secret != ""}
}

func (c Client) ProfileLLMs(user uint64) ([]UserLLMView, error) {
	rows := []models.UserLLM{}
	if err := c.DB.Where("user_id = ?", user).Order("created_at, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]UserLLMView, 0, len(rows))
	for _, row := range rows {
		result = append(result, viewUserLLM(row))
	}
	return result, nil
}

type preparedLLM struct {
	existing models.UserLLM
	row      models.UserLLM
}

func (c Client) SaveProfileLLMs(user uint64, inputs []UserLLMInput) ([]UserLLMView, error) {
	if len(inputs) > maxUserLLMs {
		return nil, ErrSettings
	}
	existingRows := []models.UserLLM{}
	if err := c.DB.Where("user_id = ?", user).Find(&existingRows).Error; err != nil {
		return nil, err
	}
	existing := make(map[string]models.UserLLM, len(existingRows))
	for _, row := range existingRows {
		existing[row.ID] = row
	}
	seen := map[string]bool{}
	prepared := make([]preparedLLM, 0, len(inputs))
	kept := make([]string, 0, len(inputs))
	for _, input := range inputs {
		id := strings.TrimSpace(input.ID)
		if id != "" {
			if seen[id] {
				return nil, ErrSettings
			}
			if _, ok := existing[id]; !ok {
				return nil, ErrSettings
			}
			seen[id] = true
		}
		baseURL, model, key := strings.TrimSpace(input.BaseURL), strings.TrimSpace(input.Model), input.APIKey
		name := strings.TrimSpace(input.Name)
		if name == "" {
			name = model
		}
		if !validAPIFormat(input.APIFormat) || name == "" || len([]rune(name)) > 100 || len(baseURL) > 500 || len(model) > 200 || len(key) > 8192 {
			return nil, ErrSettings
		}
		format := NormalizeAPIFormat(input.APIFormat)
		if model == "" || validateEndpoint(baseURL, format) != nil {
			return nil, ErrSettings
		}
		row := models.UserLLM{ID: id, UserID: user, Name: name, APIFormat: format, BaseURL: baseURL, Model: model}
		if id != "" {
			old := existing[id]
			row.Secret = old.Secret
			if key == "" {
				if old.Secret == "" || old.BaseURL != baseURL || NormalizeAPIFormat(old.APIFormat) != format {
					return nil, ErrSettings
				}
			}
		}
		if key != "" {
			if c.Config == nil {
				return nil, ErrSettings
			}
			encrypted, err := credentials.Encrypt(c.Config.Jwt.Secret, userLLMScope, key)
			if err != nil {
				return nil, err
			}
			row.Secret = encrypted
		} else if row.Secret == "" {
			return nil, ErrSettings
		}
		if id != "" {
			kept = append(kept, id)
		}
		prepared = append(prepared, preparedLLM{existing: existing[id], row: row})
	}
	var removed []string
	for _, row := range existingRows {
		if !seen[row.ID] {
			removed = append(removed, row.ID)
		}
	}
	err := c.DB.Transaction(func(tx *gorm.DB) error {
		if len(removed) > 0 {
			if err := tx.Model(&models.Bot{}).Where("user_id = ? AND llm_id IN ?", user, removed).Update("llm_id", "").Error; err != nil {
				return err
			}
			if err := tx.Where("user_id = ? AND id IN ?", user, removed).Delete(&models.UserLLM{}).Error; err != nil {
				return err
			}
		}
		for i := range prepared {
			item := &prepared[i]
			if item.row.ID == "" {
				item.row.ID = uuid.NewString()
				if err := tx.Create(&item.row).Error; err != nil {
					return err
				}
				continue
			}
			result := tx.Model(&models.UserLLM{}).Where("user_id = ? AND id = ?", user, item.row.ID).Updates(map[string]any{
				"name": item.row.Name, "api_format": item.row.APIFormat, "base_url": item.row.BaseURL, "model": item.row.Model, "secret": item.row.Secret,
			})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return gorm.ErrRecordNotFound
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return c.ProfileLLMs(user)
}

func (c Client) BotModel(user uint64, botID string) (BotModelView, error) {
	var bot models.Bot
	if err := c.DB.Select("id", "llm_id").Where("user_id = ? AND id = ? AND deleting = ?", user, botID, false).First(&bot).Error; err != nil {
		return BotModelView{}, err
	}
	view := BotModelView{}
	if bot.LLMID != "" {
		var count int64
		if err := c.DB.Model(&models.UserLLM{}).Where("id = ? AND user_id = ?", bot.LLMID, user).Count(&count).Error; err != nil {
			return BotModelView{}, err
		}
		if count > 0 {
			view.LLMID = bot.LLMID
		}
	}
	return view, nil
}

func (c Client) SaveBotModel(user uint64, botID, llmID string) (BotModelView, error) {
	llmID = strings.TrimSpace(llmID)
	var bot models.Bot
	if err := c.DB.Select("id").Where("user_id = ? AND id = ? AND deleting = ?", user, botID, false).First(&bot).Error; err != nil {
		return BotModelView{}, err
	}
	if llmID != "" {
		var count int64
		if err := c.DB.Model(&models.UserLLM{}).Where("id = ? AND user_id = ?", llmID, user).Count(&count).Error; err != nil {
			return BotModelView{}, err
		}
		if count == 0 {
			return BotModelView{}, ErrSettings
		}
	}
	if err := c.DB.Model(&models.Bot{}).Where("user_id = ? AND id = ?", user, botID).Update("llm_id", llmID).Error; err != nil {
		return BotModelView{}, err
	}
	return BotModelView{LLMID: llmID}, nil
}

func (c Client) TestSettings(ctx context.Context, settings models.LLMSettings, key string) error {
	if !validAPIFormat(settings.APIFormat) || strings.TrimSpace(settings.BaseURL) == "" || strings.TrimSpace(settings.Model) == "" || strings.TrimSpace(key) == "" {
		return ErrSettings
	}
	format := NormalizeAPIFormat(settings.APIFormat)
	if validateEndpoint(settings.BaseURL, format) != nil {
		return ErrSettings
	}
	settings.APIFormat = format
	_, _, err := c.chatWithSettings(ctx, settings, key, []Message{{Role: "user", Content: "Reply with OK."}}, nil, 16)
	return err
}

func (c Client) TestUserLLM(ctx context.Context, user uint64, input UserLLMInput) error {
	if !validAPIFormat(input.APIFormat) {
		return ErrSettings
	}
	format := NormalizeAPIFormat(input.APIFormat)
	baseURL, model, key := strings.TrimSpace(input.BaseURL), strings.TrimSpace(input.Model), input.APIKey
	if baseURL == "" || model == "" || len(baseURL) > 500 || len(model) > 200 || len(key) > 8192 || validateEndpoint(baseURL, format) != nil {
		return ErrSettings
	}
	id := strings.TrimSpace(input.ID)
	if key == "" && id != "" {
		var row models.UserLLM
		if err := c.DB.Select("id", "user_id", "api_format", "base_url", "model", "secret").Where("id = ? AND user_id = ?", id, user).First(&row).Error; err == nil {
			if row.BaseURL == baseURL && NormalizeAPIFormat(row.APIFormat) == format && row.Secret != "" && c.Config != nil {
				var err error
				key, err = credentials.Decrypt(c.Config.Jwt.Secret, userLLMScope, row.Secret)
				if err != nil {
					return ErrSettings
				}
			}
		}
	}
	return c.TestSettings(ctx, models.LLMSettings{APIFormat: format, BaseURL: baseURL, Model: model}, key)
}

func (c Client) userLLMSettingsAndKey(user uint64, llmID string) (models.LLMSettings, string, error) {
	var row models.UserLLM
	if err := c.DB.Select("id", "user_id", "api_format", "base_url", "model", "secret").Where("id = ? AND user_id = ?", llmID, user).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return models.LLMSettings{}, "", ErrUnavailable
		}
		return models.LLMSettings{}, "", MarkRetryable(fmt.Errorf("%w: unable to load user model settings", ErrUnavailable))
	}
	if row.BaseURL == "" || row.Model == "" || row.Secret == "" || c.Config == nil {
		return models.LLMSettings{}, "", ErrUnavailable
	}
	key, err := credentials.Decrypt(c.Config.Jwt.Secret, userLLMScope, row.Secret)
	if err != nil {
		return models.LLMSettings{}, "", ErrUnavailable
	}
	format := NormalizeAPIFormat(row.APIFormat)
	if err := validateEndpoint(row.BaseURL, format); err != nil {
		return models.LLMSettings{}, "", ErrUnavailable
	}
	return models.LLMSettings{APIFormat: format, BaseURL: row.BaseURL, Model: row.Model}, key, nil
}
