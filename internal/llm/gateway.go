package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"project/internal/credentials"
	"project/internal/models"

	"gorm.io/gorm"
)

const (
	llmSettingsScope = "openbot-llm-settings-v1"
	maxGatewayModels = 50
)

// GatewayModelView is the administrator-facing representation of a gateway model.
type GatewayModelView struct {
	ID           uint      `json:"id"`
	Name         string    `json:"name"`
	APIFormat    string    `json:"apiFormat"`
	BaseURL      string    `json:"baseUrl"`
	Model        string    `json:"model"`
	HasKey       bool      `json:"hasKey"`
	EnableTools  bool      `json:"enableTools"`
	EnableVision bool      `json:"enableVision"`
	ContextChars int       `json:"contextChars"`
	Enabled      bool      `json:"enabled"`
	IsDefault    bool      `json:"isDefault"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// GatewayModelInput is submitted by the administrator when creating or updating a model.
type GatewayModelInput struct {
	Name         string `json:"name"`
	APIFormat    string `json:"apiFormat"`
	BaseURL      string `json:"baseUrl"`
	Model        string `json:"model"`
	APIKey       string `json:"apiKey"`
	ContextChars int    `json:"contextChars"`
	EnableTools  bool   `json:"enableTools"`
	EnableVision bool   `json:"enableVision"`
	Enabled      bool   `json:"enabled"`
	IsDefault    bool   `json:"isDefault"`
}

func enabledValue(value *bool) bool { return value == nil || *value }

func gatewayModelView(row models.LLMSettings) GatewayModelView {
	name := strings.TrimSpace(row.Name)
	if name == "" {
		name = row.Model
	}
	contextChars := row.ContextChars
	if contextChars <= 0 {
		contextChars = DefaultContextChars
	}
	return GatewayModelView{
		ID:           row.ID,
		Name:         name,
		APIFormat:    NormalizeAPIFormat(row.APIFormat),
		BaseURL:      row.BaseURL,
		Model:        row.Model,
		HasKey:       row.Secret != "",
		EnableTools:  enabledValue(row.EnableTools),
		EnableVision: enabledValue(row.EnableVision),
		ContextChars: contextChars,
		Enabled:      enabledValue(row.Enabled),
		IsDefault:    row.IsDefault,
		CreatedAt:    row.CreatedAt,
		UpdatedAt:    row.UpdatedAt,
	}
}

// loadDefaultModel returns the enabled default gateway model, falling back to the
// first enabled model. An empty table reports gorm.ErrRecordNotFound while a table
// with no enabled models reports ErrUnavailable.
func (c Client) loadDefaultModel() (models.LLMSettings, error) {
	var rows []models.LLMSettings
	if err := c.DB.Order("id").Find(&rows).Error; err != nil {
		return models.LLMSettings{}, err
	}
	if len(rows) == 0 {
		return models.LLMSettings{}, gorm.ErrRecordNotFound
	}
	for i := range rows {
		if rows[i].IsDefault && enabledValue(rows[i].Enabled) {
			return rows[i], nil
		}
	}
	return models.LLMSettings{}, ErrUnavailable
}

func validateGatewayInput(input GatewayModelInput) (name, format, baseURL, model string, contextChars int, err error) {
	if !validAPIFormat(input.APIFormat) {
		return "", "", "", "", 0, ErrSettings
	}
	format = NormalizeAPIFormat(input.APIFormat)
	baseURL, model = strings.TrimSpace(input.BaseURL), strings.TrimSpace(input.Model)
	name = strings.TrimSpace(input.Name)
	if name == "" {
		name = model
	}
	contextChars = input.ContextChars
	if contextChars == 0 {
		contextChars = DefaultContextChars
	}
	if name == "" || len([]rune(name)) > 100 || len(baseURL) > 500 || len(model) > 200 || len(input.APIKey) > 8192 || model == "" || contextChars < 0 {
		return "", "", "", "", 0, ErrSettings
	}
	if validateEndpoint(baseURL, format) != nil {
		return "", "", "", "", 0, ErrSettings
	}
	return name, format, baseURL, model, contextChars, nil
}

func reconcileGatewayDefault(tx *gorm.DB, preferID uint, forcePrefer bool) error {
	var rows []models.LLMSettings
	if err := tx.Order("id").Find(&rows).Error; err != nil {
		return err
	}
	var chosenID uint
	if forcePrefer {
		for _, row := range rows {
			if row.ID == preferID {
				chosenID = row.ID
				break
			}
		}
	}
	if chosenID == 0 {
		for _, row := range rows {
			if row.IsDefault && enabledValue(row.Enabled) {
				chosenID = row.ID
				break
			}
		}
	}
	if chosenID == 0 {
		for _, row := range rows {
			if enabledValue(row.Enabled) {
				chosenID = row.ID
				break
			}
		}
	}
	if chosenID == 0 {
		for _, row := range rows {
			if row.ID == preferID {
				chosenID = row.ID
				break
			}
		}
	}
	if chosenID == 0 && len(rows) > 0 {
		chosenID = rows[0].ID
	}
	for _, row := range rows {
		wantDefault := row.ID == chosenID
		wantEnabled := wantDefault
		if row.IsDefault != wantDefault || enabledValue(row.Enabled) != wantEnabled {
			if err := tx.Model(&models.LLMSettings{}).Where("id = ?", row.ID).Updates(map[string]any{"is_default": wantDefault, "enabled": wantEnabled}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func (c Client) GatewayModels() ([]GatewayModelView, error) {
	var rows []models.LLMSettings
	if err := c.DB.Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	views := make([]GatewayModelView, len(rows))
	for i, row := range rows {
		views[i] = gatewayModelView(row)
	}
	return views, nil
}

func (c Client) SaveGatewayModel(id uint, input GatewayModelInput) (GatewayModelView, error) {
	name, format, baseURL, model, contextChars, err := validateGatewayInput(input)
	if err != nil {
		return GatewayModelView{}, err
	}
	var saved models.LLMSettings
	err = c.DB.Transaction(func(tx *gorm.DB) error {
		if id == 0 {
			var count int64
			if err := tx.Model(&models.LLMSettings{}).Count(&count).Error; err != nil {
				return err
			}
			if count >= maxGatewayModels {
				return ErrSettings
			}
		} else if err := tx.First(&saved, id).Error; err != nil {
			return err
		}
		secret := saved.Secret
		if input.APIKey != "" {
			if c.Config == nil {
				return ErrSettings
			}
			encrypted, err := credentials.Encrypt(c.Config.Jwt.Secret, llmSettingsScope, input.APIKey)
			if err != nil {
				return err
			}
			secret = encrypted
		} else if saved.ID != 0 && (saved.BaseURL != baseURL || NormalizeAPIFormat(saved.APIFormat) != format) {
			secret = ""
		}
		enableTools, enableVision, enabled := input.EnableTools, input.EnableVision, input.Enabled
		isDefault := input.IsDefault && enabled
		var toolPtr, visionPtr, enabledPtr = &enableTools, &enableVision, &enabled
		if saved.ID == 0 {
			saved = models.LLMSettings{
				Name: name, APIFormat: format, BaseURL: baseURL, Model: model, Secret: secret,
				ContextChars: contextChars, EnableTools: toolPtr, EnableVision: visionPtr, Enabled: enabledPtr, IsDefault: isDefault,
			}
			if err := tx.Create(&saved).Error; err != nil {
				return err
			}
		} else {
			saved.Name, saved.APIFormat, saved.BaseURL, saved.Model, saved.Secret = name, format, baseURL, model, secret
			saved.ContextChars, saved.EnableTools, saved.EnableVision, saved.Enabled, saved.IsDefault = contextChars, toolPtr, visionPtr, enabledPtr, isDefault
			if err := tx.Save(&saved).Error; err != nil {
				return err
			}
		}
		if isDefault {
			if err := tx.Model(&models.LLMSettings{}).Where("id <> ?", saved.ID).Update("is_default", false).Error; err != nil {
				return err
			}
		}
		return reconcileGatewayDefault(tx, saved.ID, isDefault)
	})
	if err != nil {
		return GatewayModelView{}, err
	}
	view := gatewayModelView(saved)
	view.IsDefault = input.IsDefault && input.Enabled
	views, err := c.GatewayModels()
	if err != nil {
		return view, nil
	}
	for _, item := range views {
		if item.ID == saved.ID {
			return item, nil
		}
	}
	return view, nil
}

func (c Client) DeleteGatewayModel(id uint) error {
	return c.DB.Transaction(func(tx *gorm.DB) error {
		var row models.LLMSettings
		if err := tx.First(&row, id).Error; err != nil {
			return err
		}
		if err := tx.Delete(&models.LLMSettings{}, id).Error; err != nil {
			return err
		}
		return reconcileGatewayDefault(tx, 0, false)
	})
}

func (c Client) TestGatewayModel(ctx context.Context, id uint, input GatewayModelInput) error {
	if !validAPIFormat(input.APIFormat) {
		return ErrSettings
	}
	format := NormalizeAPIFormat(input.APIFormat)
	baseURL, model, key := strings.TrimSpace(input.BaseURL), strings.TrimSpace(input.Model), strings.TrimSpace(input.APIKey)
	if baseURL == "" || model == "" || len(baseURL) > 500 || len(model) > 200 || len(key) > 8192 || validateEndpoint(baseURL, format) != nil {
		return ErrSettings
	}
	if key == "" && id > 0 {
		var row models.LLMSettings
		if err := c.DB.First(&row, id).Error; err == nil && row.BaseURL == baseURL && NormalizeAPIFormat(row.APIFormat) == format && row.Secret != "" && c.Config != nil {
			decrypted, err := credentials.Decrypt(c.Config.Jwt.Secret, llmSettingsScope, row.Secret)
			if err != nil {
				return ErrSettings
			}
			key = decrypted
		}
	}
	return c.TestSettings(ctx, models.LLMSettings{APIFormat: format, BaseURL: baseURL, Model: model}, key)
}

// fetchModels queries a model endpoint and returns available model IDs.
func (c Client) fetchModels(ctx context.Context, format, baseURL, key string) ([]string, error) {
	var target string
	if format == APIFormatAnthropic {
		base, err := anthropicBaseURL(baseURL)
		if err != nil {
			return nil, ErrSettings
		}
		target = strings.TrimRight(base, "/") + "/v1/models"
	} else {
		u, err := url.Parse(baseURL)
		if err != nil {
			return nil, ErrSettings
		}
		target = u.JoinPath("models").String()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, ErrSettings
	}
	if format == APIFormatAnthropic {
		if key != "" {
			req.Header.Set("x-api-key", key)
		}
		req.Header.Set("anthropic-version", "2023-06-01")
	} else if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, transportError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, statusError(resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: unable to read model list", ErrUnavailable)
	}
	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("%w: model list response is invalid", ErrUnavailable)
	}
	seen := map[string]struct{}{}
	result := make([]string, 0, len(payload.Data))
	for _, item := range payload.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" || len(id) > 200 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
		if len(result) >= 500 {
			break
		}
	}
	sort.Strings(result)
	return result, nil
}

// FetchGatewayModels asks the configured endpoint for its available model IDs.
func (c Client) FetchGatewayModels(ctx context.Context, id uint, input GatewayModelInput) ([]string, error) {
	if !validAPIFormat(input.APIFormat) {
		return nil, ErrSettings
	}
	format := NormalizeAPIFormat(input.APIFormat)
	baseURL, key := strings.TrimSpace(input.BaseURL), strings.TrimSpace(input.APIKey)
	if baseURL == "" || len(baseURL) > 500 || len(key) > 8192 || validateEndpoint(baseURL, format) != nil {
		return nil, ErrSettings
	}
	if key == "" && id > 0 {
		var row models.LLMSettings
		if err := c.DB.First(&row, id).Error; err == nil && row.BaseURL == baseURL && NormalizeAPIFormat(row.APIFormat) == format && row.Secret != "" && c.Config != nil {
			decrypted, err := credentials.Decrypt(c.Config.Jwt.Secret, llmSettingsScope, row.Secret)
			if err != nil {
				return nil, ErrSettings
			}
			key = decrypted
		}
	}
	return c.fetchModels(ctx, format, baseURL, key)
}

// FetchUserLLMModels lists models for a user's custom LLM configuration.
func (c Client) FetchUserLLMModels(ctx context.Context, user uint64, input UserLLMInput) ([]string, error) {
	if !validAPIFormat(input.APIFormat) {
		return nil, ErrSettings
	}
	format := NormalizeAPIFormat(input.APIFormat)
	baseURL, key := strings.TrimSpace(input.BaseURL), strings.TrimSpace(input.APIKey)
	if baseURL == "" || len(baseURL) > 500 || len(key) > 8192 || validateEndpoint(baseURL, format) != nil {
		return nil, ErrSettings
	}
	if key == "" {
		id := strings.TrimSpace(input.ID)
		if id != "" {
			var row models.UserLLM
			if err := c.DB.Select("id", "user_id", "api_format", "base_url", "secret").Where("id = ? AND user_id = ?", id, user).First(&row).Error; err == nil && row.BaseURL == baseURL && NormalizeAPIFormat(row.APIFormat) == format && row.Secret != "" && c.Config != nil {
				decrypted, err := credentials.Decrypt(c.Config.Jwt.Secret, userLLMScope, row.Secret)
				if err != nil {
					return nil, ErrSettings
				}
				key = decrypted
			}
		}
	}
	return c.fetchModels(ctx, format, baseURL, key)
}
