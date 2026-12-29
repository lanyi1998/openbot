package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"syscall"
	"time"

	"project/internal/config"
	"project/internal/credentials"
	"project/internal/models"

	"gorm.io/gorm"
)

var ErrSettings = errors.New("invalid LLM settings")
var ErrUnavailable = errors.New("LLM is not configured or unavailable")

const (
	DefaultContextChars    = 131072
	DefaultReplyTokens     = 65536
	APIFormatOpenAI        = "openai"
	APIFormatAnthropic     = "anthropic"
	defaultOpenCodeSession = "openbot"
)

// NormalizeAPIFormat maps stored values to a supported provider format.
func NormalizeAPIFormat(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case APIFormatAnthropic:
		return APIFormatAnthropic
	default:
		return APIFormatOpenAI
	}
}

func validAPIFormat(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", APIFormatOpenAI, APIFormatAnthropic:
		return true
	default:
		return false
	}
}

type sessionIDKey struct{}

func WithSessionID(ctx context.Context, sessionID string) context.Context {
	return context.WithValue(ctx, sessionIDKey{}, sessionID)
}

func SessionID(ctx context.Context) string {
	id, _ := ctx.Value(sessionIDKey{}).(string)
	return id
}

type botIDKey struct{}

// WithBotID selects the Bot-specific model configuration for model requests.
func WithBotID(ctx context.Context, botID string) context.Context {
	return context.WithValue(ctx, botIDKey{}, botID)
}

func BotID(ctx context.Context) string {
	id, _ := ctx.Value(botIDKey{}).(string)
	return id
}

type Message struct {
	Role         string     `json:"role"`
	Content      string     `json:"content"`
	ToolCalls    []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID   string     `json:"tool_call_id,omitempty"`
	Images       []string   `json:"-"`
	FinishReason string     `json:"-"`
}

// FinishReasonLabel keeps provider-controlled values safe for diagnostics.
func FinishReasonLabel(reason string) string {
	switch reason {
	case "stop", "length", "tool_calls", "function_call", "content_filter", "insufficient_system_resource", "aborted":
		return reason
	case "":
		return "missing"
	default:
		return "unknown"
	}
}

type EmptyResponseError struct {
	FinishReason string
}

func (e EmptyResponseError) Detail() string {
	return fmt.Sprintf("Model returned an empty response (finish_reason=%s)", FinishReasonLabel(e.FinishReason))
}

func (e EmptyResponseError) Error() string { return fmt.Sprintf("%s: %s", ErrUnavailable, e.Detail()) }
func (e EmptyResponseError) Unwrap() error { return ErrUnavailable }

// MarshalJSON uses OpenAI-compatible content parts for messages with image input.
func (m Message) MarshalJSON() ([]byte, error) {
	type plain Message
	if len(m.Images) == 0 {
		return json.Marshal(plain(m))
	}
	parts := []map[string]any{{"type": "text", "text": m.Content}}
	for _, image := range m.Images {
		parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": image}})
	}
	return json.Marshal(struct {
		Role    string           `json:"role"`
		Content []map[string]any `json:"content"`
	}{Role: m.Role, Content: parts})
}

type Function struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Parameters  any    `json:"parameters,omitempty"`
}
type Tool struct {
	Type     string   `json:"type"`
	Function Function `json:"function"`
}
type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}
type Usage struct {
	Input  int64 `json:"prompt_tokens"`
	Output int64 `json:"completion_tokens"`
}

type Client struct {
	DB     *gorm.DB
	Config *config.Config
}

type SettingsView struct {
	APIFormat    string
	BaseURL      string
	Model        string
	HasKey       bool
	EnableTools  bool
	ContextChars int
	EnableVision bool
}

func (c Client) View() (SettingsView, error) {
	settings, err := c.loadDefaultModel()
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return SettingsView{APIFormat: APIFormatOpenAI, EnableTools: true, ContextChars: DefaultContextChars, EnableVision: true}, nil
	}
	if err != nil {
		return SettingsView{}, err
	}
	return settingsView(settings), nil
}

func settingsView(settings models.LLMSettings) SettingsView {
	contextChars := settings.ContextChars
	if contextChars <= 0 {
		contextChars = DefaultContextChars
	}
	return SettingsView{
		APIFormat:    NormalizeAPIFormat(settings.APIFormat),
		BaseURL:      settings.BaseURL,
		Model:        settings.Model,
		HasKey:       settings.Secret != "",
		EnableTools:  enabledValue(settings.EnableTools),
		ContextChars: contextChars,
		EnableVision: enabledValue(settings.EnableVision),
	}
}

func (c Client) ContextBudget() int {
	settings, err := c.View()
	if err != nil || settings.ContextChars <= 0 {
		return DefaultContextChars
	}
	return settings.ContextChars
}

func (c Client) VisionEnabled() bool {
	settings, err := c.View()
	return err == nil && settings.EnableVision
}

func (c Client) ToolsEnabled() bool {
	settings, err := c.View()
	return err == nil && settings.EnableTools
}

func endpoint(base string) (string, error) {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", ErrSettings
	}
	return u.JoinPath("chat/completions").String(), nil
}

func validateEndpoint(base, format string) error {
	if NormalizeAPIFormat(format) == APIFormatAnthropic {
		_, err := anthropicBaseURL(base)
		return err
	}
	_, err := endpoint(base)
	return err
}

func (c Client) Complete(ctx context.Context, messages []Message, maxTokens int) (string, Usage, error) {
	message, usage, err := c.Chat(ctx, messages, nil, maxTokens)
	if err != nil {
		return "", usage, err
	}
	if strings.TrimSpace(message.Content) == "" {
		return "", usage, EmptyResponseError{FinishReason: message.FinishReason}
	}
	return message.Content, usage, nil
}

func (c Client) settingsAndKey(ctx context.Context) (models.LLMSettings, string, error) {
	if botID := BotID(ctx); botID != "" {
		var bot models.Bot
		err := c.DB.Select("id", "user_id", "llm_id").Where("id = ?", botID).First(&bot).Error
		if err == nil && bot.LLMID != "" {
			settings, key, err := c.userLLMSettingsAndKey(bot.UserID, bot.LLMID)
			if err != nil {
				wrapped := fmt.Errorf("%w: user model settings are incomplete or unavailable", ErrUnavailable)
				if Retryable(err) {
					return models.LLMSettings{}, "", MarkRetryable(wrapped)
				}
				return models.LLMSettings{}, "", wrapped
			}
			return settings, key, nil
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return models.LLMSettings{}, "", MarkRetryable(fmt.Errorf("%w: unable to load Bot model settings", ErrUnavailable))
		}
	}
	settings, err := c.loadDefaultModel()
	var key string
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return settings, "", fmt.Errorf("%w: model settings are missing", ErrUnavailable)
	case errors.Is(err, ErrUnavailable):
		return settings, "", fmt.Errorf("%w: model settings are unavailable", ErrUnavailable)
	case err != nil:
		return settings, "", MarkRetryable(fmt.Errorf("%w: unable to load model settings", ErrUnavailable))
	default:
		if c.Config == nil {
			return settings, "", fmt.Errorf("%w: credential configuration is missing", ErrUnavailable)
		}
		key, err = credentials.Decrypt(c.Config.Jwt.Secret, llmSettingsScope, settings.Secret)
		if err != nil {
			return settings, "", fmt.Errorf("%w: unable to decrypt model credentials", ErrUnavailable)
		}
		settings.APIFormat = NormalizeAPIFormat(settings.APIFormat)
	}
	if err := validateEndpoint(settings.BaseURL, settings.APIFormat); err != nil || settings.Model == "" {
		return settings, "", fmt.Errorf("%w: model name or API base URL is invalid or missing", ErrUnavailable)
	}
	return settings, key, nil
}

func postModel(ctx context.Context, target, key string, body []byte) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: unable to create model request", ErrUnavailable)
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.EqualFold(req.URL.Hostname(), "opencode.ai") {
		sessionID := SessionID(ctx)
		if sessionID == "" {
			sessionID = defaultOpenCodeSession
		}
		req.Header.Set("x-opencode-session", sessionID)
		req.Header.Set("User-Agent", "OpenBot/1.0")
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	return req, nil
}

type retryableError struct{ err error }

func (e retryableError) Error() string { return e.err.Error() }
func (e retryableError) Unwrap() error { return e.err }

// MarkRetryable marks an error as safe to retry without repeating side effects.
func MarkRetryable(err error) error {
	if err == nil {
		return nil
	}
	return retryableError{err: err}
}

// Retryable reports whether a model request failed transiently.
func Retryable(err error) bool {
	var target retryableError
	return errors.As(err, &target)
}

// interruptedError keeps context.Canceled in the error chain so callers can tell a
// cancellation apart from a real model failure.
type interruptedError struct{ err error }

func (e interruptedError) Error() string { return e.err.Error() }

func (e interruptedError) Unwrap() []error { return []error{e.err, context.Canceled} }

func transportError(err error) error {
	var dns *net.DNSError
	var network net.Error
	reason := "unable to reach the model service"
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &network) && network.Timeout():
		reason = "model request timed out"
	case errors.Is(err, context.Canceled):
		reason = "model request was interrupted"
	case errors.Is(err, syscall.ECONNREFUSED):
		reason = "model service refused the connection"
	case errors.As(err, &dns):
		reason = "model service DNS lookup failed"
	}
	result := fmt.Errorf("%w: %s", ErrUnavailable, reason)
	if errors.Is(err, context.Canceled) {
		return interruptedError{result}
	}
	return MarkRetryable(result)
}

func statusError(status int) error {
	result := fmt.Errorf("%w: model service returned HTTP %d %s", ErrUnavailable, status, http.StatusText(status))
	if status >= 500 || status == 408 || status == 429 {
		return MarkRetryable(result)
	}
	return result
}

type chatRequest struct {
	Model         string         `json:"model"`
	Messages      []Message      `json:"messages"`
	MaxTokens     int            `json:"max_tokens,omitempty"`
	Tools         []Tool         `json:"tools,omitempty"`
	Stream        bool           `json:"stream,omitempty"`
	StreamOptions *streamOptions `json:"stream_options,omitempty"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type chatResponse struct {
	Choices []struct {
		Message      Message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
	Usage Usage `json:"usage"`
}

// Chat uses the provider default when maxTokens is zero. Anthropic requires
// an explicit limit, so it falls back to the normal reply budget.
func (c Client) Chat(ctx context.Context, messages []Message, tools []Tool, maxTokens int) (Message, Usage, error) {
	settings, key, err := c.settingsAndKey(ctx)
	if err != nil {
		return Message{}, Usage{}, err
	}
	return c.chatWithSettings(ctx, settings, key, messages, tools, maxTokens)
}

func (c Client) chatWithSettings(ctx context.Context, settings models.LLMSettings, key string, messages []Message, tools []Tool, maxTokens int) (Message, Usage, error) {
	if NormalizeAPIFormat(settings.APIFormat) == APIFormatAnthropic {
		return c.anthropicChat(ctx, settings, key, messages, tools, maxTokens)
	}
	target, err := endpoint(settings.BaseURL)
	if err != nil {
		return Message{}, Usage{}, fmt.Errorf("%w: model name or API base URL is invalid or missing", ErrUnavailable)
	}
	body, err := json.Marshal(chatRequest{Model: settings.Model, Messages: messages, MaxTokens: maxTokens, Tools: tools})
	if err != nil {
		return Message{}, Usage{}, err
	}
	req, err := postModel(ctx, target, key, body)
	if err != nil {
		return Message{}, Usage{}, err
	}
	client := &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		return Message{}, Usage{}, transportError(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Message{}, Usage{}, statusError(response.StatusCode)
	}
	var result chatResponse
	if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&result); err != nil {
		return Message{}, Usage{}, MarkRetryable(fmt.Errorf("%w: model response could not be decoded", ErrUnavailable))
	}
	if len(result.Choices) == 0 {
		return Message{}, Usage{}, fmt.Errorf("%w: model response contained no choices", ErrUnavailable)
	}
	message := result.Choices[0].Message
	message.FinishReason = result.Choices[0].FinishReason
	return message, result.Usage, nil
}

// ChatStream sends a streaming chat completion request and reports text deltas as they arrive.
// Providers that ignore stream mode or reject stream_options fall back to a non-streaming reply.
func (c Client) ChatStream(ctx context.Context, messages []Message, tools []Tool, maxTokens int, onDelta func(string)) (Message, Usage, error) {
	if onDelta == nil {
		return c.Chat(ctx, messages, tools, maxTokens)
	}
	settings, key, err := c.settingsAndKey(ctx)
	if err != nil {
		return Message{}, Usage{}, err
	}
	if NormalizeAPIFormat(settings.APIFormat) == APIFormatAnthropic {
		return c.anthropicChatStream(ctx, settings, key, messages, tools, maxTokens, onDelta)
	}
	target, err := endpoint(settings.BaseURL)
	if err != nil {
		return Message{}, Usage{}, fmt.Errorf("%w: model name or API base URL is invalid or missing", ErrUnavailable)
	}
	client := &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	send := func(includeUsage bool) (*http.Response, error) {
		payload := chatRequest{Model: settings.Model, Messages: messages, MaxTokens: maxTokens, Tools: tools, Stream: true}
		if includeUsage {
			payload.StreamOptions = &streamOptions{IncludeUsage: true}
		}
		body, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		req, err := postModel(ctx, target, key, body)
		if err != nil {
			return nil, err
		}
		response, err := client.Do(req)
		if err != nil {
			return nil, transportError(err)
		}
		return response, nil
	}
	response, err := send(true)
	if err != nil {
		return Message{}, Usage{}, err
	}
	if response.StatusCode == http.StatusBadRequest {
		response.Body.Close()
		if response, err = send(false); err != nil {
			return Message{}, Usage{}, err
		}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Message{}, Usage{}, statusError(response.StatusCode)
	}
	if strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "application/json") {
		var result chatResponse
		if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&result); err != nil || len(result.Choices) == 0 {
			return Message{}, Usage{}, MarkRetryable(fmt.Errorf("%w: model response could not be decoded", ErrUnavailable))
		}
		message := result.Choices[0].Message
		message.FinishReason = result.Choices[0].FinishReason
		if message.Content != "" {
			onDelta(message.Content)
		}
		return message, result.Usage, nil
	}
	return parseStream(response.Body, onDelta)
}

// SSE framing adds per-token overhead to long model responses.
const maxStreamBytes = 64 << 20

func parseStream(body io.Reader, onDelta func(string)) (Message, Usage, error) {
	type partialCall struct {
		id, name string
		args     strings.Builder
	}
	calls := map[int]*partialCall{}
	var content strings.Builder
	var usage Usage
	var finishReason string
	reader := bufio.NewReaderSize(io.LimitReader(body, maxStreamBytes+1), 64<<10)
	var read int
	for {
		line, err := reader.ReadString('\n')
		read += len(line)
		if read > maxStreamBytes {
			return Message{FinishReason: finishReason}, usage, fmt.Errorf("%w: model stream was too large", ErrUnavailable)
		}
		line = strings.TrimRight(line, "\r\n")
		if payload, ok := strings.CutPrefix(line, "data:"); ok {
			payload = strings.TrimSpace(payload)
			if payload == "[DONE]" {
				break
			}
			if payload == "" {
				// keep-alive or empty frame
			} else {
				var chunk struct {
					Choices []struct {
						Delta struct {
							Content   string `json:"content"`
							ToolCalls []struct {
								Index    int    `json:"index"`
								ID       string `json:"id"`
								Type     string `json:"type"`
								Function struct {
									Name      string `json:"name"`
									Arguments string `json:"arguments"`
								} `json:"function"`
							} `json:"tool_calls"`
						} `json:"delta"`
						FinishReason string `json:"finish_reason"`
					} `json:"choices"`
					Usage *Usage `json:"usage"`
					Error *struct {
						Message string `json:"message"`
					} `json:"error"`
				}
				if decodeErr := json.Unmarshal([]byte(payload), &chunk); decodeErr != nil {
					return Message{FinishReason: finishReason}, usage, MarkRetryable(fmt.Errorf("%w: model stream could not be decoded", ErrUnavailable))
				}
				if chunk.Error != nil && chunk.Error.Message != "" {
					return Message{FinishReason: finishReason}, usage, fmt.Errorf("%w: model service error: %s", ErrUnavailable, clipText(chunk.Error.Message, 200))
				}
				if chunk.Usage != nil {
					usage = *chunk.Usage
				}
				for _, choice := range chunk.Choices {
					if choice.FinishReason != "" {
						finishReason = choice.FinishReason
					}
					if choice.Delta.Content != "" {
						content.WriteString(choice.Delta.Content)
						onDelta(choice.Delta.Content)
					}
					for _, call := range choice.Delta.ToolCalls {
						partial := calls[call.Index]
						if partial == nil {
							partial = &partialCall{}
							calls[call.Index] = partial
						}
						if call.ID != "" {
							partial.id = call.ID
						}
						if call.Function.Name != "" {
							partial.name += call.Function.Name
						}
						partial.args.WriteString(call.Function.Arguments)
					}
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			interrupted := fmt.Errorf("%w: model stream was interrupted", ErrUnavailable)
			if errors.Is(err, context.Canceled) {
				return Message{FinishReason: finishReason}, usage, interruptedError{interrupted}
			}
			return Message{FinishReason: finishReason}, usage, MarkRetryable(interrupted)
		}
	}
	message := Message{Role: "assistant", Content: content.String(), FinishReason: finishReason}
	indexes := make([]int, 0, len(calls))
	for index := range calls {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	for _, index := range indexes {
		partial := calls[index]
		call := ToolCall{ID: partial.id, Type: "function"}
		call.Function.Name, call.Function.Arguments = partial.name, partial.args.String()
		message.ToolCalls = append(message.ToolCalls, call)
	}
	return message, usage, nil
}

func clipText(value string, limit int) string {
	r := []rune(value)
	if len(r) <= limit {
		return value
	}
	return string(r[:limit])
}
