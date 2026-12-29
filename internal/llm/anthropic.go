package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"project/internal/models"

	anthropic "github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

// anthropicBaseURL returns the SDK base URL (without the /v1/messages suffix).
func anthropicBaseURL(base string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", ErrSettings
	}
	path := strings.TrimRight(u.Path, "/")
	switch {
	case strings.HasSuffix(path, "/v1/messages"):
		path = strings.TrimSuffix(path, "/v1/messages")
	case strings.HasSuffix(path, "/messages"):
		path = strings.TrimSuffix(path, "/messages")
		path = strings.TrimSuffix(path, "/v1")
	case strings.HasSuffix(path, "/v1"):
		path = strings.TrimSuffix(path, "/v1")
	}
	u.Path = path
	u.RawPath = ""
	return u.String(), nil
}

func (c Client) anthropicClient(settings models.LLMSettings, key string) (anthropic.Client, error) {
	base, err := anthropicBaseURL(settings.BaseURL)
	if err != nil {
		return anthropic.Client{}, fmt.Errorf("%w: Bot model API base URL is invalid", ErrUnavailable)
	}
	return anthropic.NewClient(
		option.WithoutEnvironmentDefaults(),
		option.WithAPIKey(key),
		option.WithBaseURL(base),
		option.WithMaxRetries(0),
		option.WithHTTPClient(&http.Client{
			Timeout: 10 * time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}),
	), nil
}

func parseImageDataURL(value string) (mediaType, data string, ok bool) {
	rest, found := strings.CutPrefix(value, "data:")
	if !found {
		return "", "", false
	}
	header, payload, found := strings.Cut(rest, ",")
	if !found || !strings.HasSuffix(header, ";base64") {
		return "", "", false
	}
	mediaType = strings.TrimSuffix(header, ";base64")
	if mediaType == "" || payload == "" {
		return "", "", false
	}
	return mediaType, payload, true
}

func toolInput(arguments string) any {
	if strings.TrimSpace(arguments) == "" {
		return map[string]any{}
	}
	var input any
	if err := json.Unmarshal([]byte(arguments), &input); err != nil || input == nil {
		return map[string]any{}
	}
	return input
}

func anthropicMessages(messages []Message) ([]anthropic.MessageParam, string) {
	var converted []anthropic.MessageParam
	var systemParts []string
	startedConversation := false
	appendBlocks := func(role anthropic.MessageParamRole, blocks ...anthropic.ContentBlockParamUnion) {
		if len(blocks) == 0 {
			return
		}
		if n := len(converted); n > 0 && converted[n-1].Role == role {
			converted[n-1].Content = append(converted[n-1].Content, blocks...)
			return
		}
		converted = append(converted, anthropic.MessageParam{Role: role, Content: blocks})
	}
	for _, message := range messages {
		switch message.Role {
		case "system":
			if strings.TrimSpace(message.Content) == "" {
				continue
			}
			if startedConversation {
				appendBlocks(anthropic.MessageParamRoleUser, anthropic.NewTextBlock(message.Content))
			} else {
				systemParts = append(systemParts, message.Content)
			}
		case "user":
			startedConversation = true
			var blocks []anthropic.ContentBlockParamUnion
			if message.Content != "" {
				blocks = append(blocks, anthropic.NewTextBlock(message.Content))
			}
			for _, image := range message.Images {
				if mediaType, data, ok := parseImageDataURL(image); ok {
					blocks = append(blocks, anthropic.NewImageBlockBase64(mediaType, data))
				} else if strings.HasPrefix(image, "https://") || strings.HasPrefix(image, "http://") {
					blocks = append(blocks, anthropic.NewImageBlock(anthropic.URLImageSourceParam{URL: image}))
				}
			}
			appendBlocks(anthropic.MessageParamRoleUser, blocks...)
		case "assistant":
			startedConversation = true
			var blocks []anthropic.ContentBlockParamUnion
			if message.Content != "" {
				blocks = append(blocks, anthropic.NewTextBlock(message.Content))
			}
			for i, call := range message.ToolCalls {
				id := call.ID
				if id == "" {
					id = fmt.Sprintf("toolu_%d", i+1)
				}
				blocks = append(blocks, anthropic.NewToolUseBlock(id, toolInput(call.Function.Arguments), call.Function.Name))
			}
			appendBlocks(anthropic.MessageParamRoleAssistant, blocks...)
		case "tool":
			startedConversation = true
			appendBlocks(anthropic.MessageParamRoleUser, anthropic.NewToolResultBlock(message.ToolCallID, message.Content, false))
		}
	}
	if n := len(converted); n > 0 && converted[n-1].Role == anthropic.MessageParamRoleAssistant {
		appendBlocks(anthropic.MessageParamRoleUser, anthropic.NewTextBlock("Continue."))
	}
	return converted, strings.Join(systemParts, "\n\n")
}

func anthropicTools(tools []Tool) []anthropic.ToolUnionParam {
	if len(tools) == 0 {
		return nil
	}
	result := make([]anthropic.ToolUnionParam, 0, len(tools))
	for _, tool := range tools {
		schema := anthropic.ToolInputSchemaParam{Properties: map[string]any{}}
		if params, ok := tool.Function.Parameters.(map[string]any); ok {
			if properties, ok := params["properties"]; ok {
				schema.Properties = properties
			}
			switch required := params["required"].(type) {
			case []string:
				schema.Required = required
			case []any:
				for _, item := range required {
					if value, ok := item.(string); ok {
						schema.Required = append(schema.Required, value)
					}
				}
			}
			extras := map[string]any{}
			for key, value := range params {
				if key != "properties" && key != "required" && key != "type" {
					extras[key] = value
				}
			}
			if len(extras) > 0 {
				schema.ExtraFields = extras
			}
		}
		param := anthropic.ToolParam{Name: tool.Function.Name, InputSchema: schema}
		if tool.Function.Description != "" {
			param.Description = anthropic.String(tool.Function.Description)
		}
		result = append(result, anthropic.ToolUnionParam{OfTool: &param})
	}
	return result
}

func (c Client) anthropicParams(settings models.LLMSettings, messages []Message, tools []Tool, maxTokens int) anthropic.MessageNewParams {
	if maxTokens == 0 {
		maxTokens = DefaultReplyTokens
	}
	converted, system := anthropicMessages(messages)
	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(settings.Model),
		MaxTokens: int64(maxTokens),
		Messages:  converted,
		Tools:     anthropicTools(tools),
	}
	if system != "" {
		params.System = []anthropic.TextBlockParam{{Text: system}}
	}
	return params
}

func mapAnthropicStopReason(reason anthropic.StopReason) string {
	switch string(reason) {
	case "end_turn", "stop_sequence":
		return "stop"
	case "tool_use":
		return "tool_calls"
	case "max_tokens", "model_context_window_exceeded":
		return "length"
	case "refusal":
		return "content_filter"
	case "pause_turn":
		return "stop"
	default:
		return string(reason)
	}
}

func fromAnthropicMessage(message *anthropic.Message) (Message, Usage) {
	var content strings.Builder
	var calls []ToolCall
	for _, block := range message.Content {
		switch block.Type {
		case "text":
			content.WriteString(block.Text)
		case "tool_use":
			arguments := strings.TrimSpace(string(block.Input))
			if arguments == "" || arguments == "null" {
				arguments = "{}"
			}
			call := ToolCall{ID: block.ID, Type: "function"}
			call.Function.Name = block.Name
			call.Function.Arguments = arguments
			calls = append(calls, call)
		}
	}
	usage := Usage{
		Input:  message.Usage.InputTokens + message.Usage.CacheCreationInputTokens + message.Usage.CacheReadInputTokens,
		Output: message.Usage.OutputTokens,
	}
	return Message{
		Role:         "assistant",
		Content:      content.String(),
		ToolCalls:    calls,
		FinishReason: mapAnthropicStopReason(message.StopReason),
	}, usage
}

func anthropicError(err error) error {
	if err == nil {
		return nil
	}
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		return statusError(apiErr.StatusCode)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return transportError(err)
	}
	var netErr net.Error
	var dns *net.DNSError
	if errors.As(err, &netErr) || errors.As(err, &dns) || errors.Is(err, syscall.ECONNREFUSED) {
		return transportError(err)
	}
	return MarkRetryable(fmt.Errorf("%w: model request failed", ErrUnavailable))
}

func (c Client) anthropicChat(ctx context.Context, settings models.LLMSettings, key string, messages []Message, tools []Tool, maxTokens int) (Message, Usage, error) {
	client, err := c.anthropicClient(settings, key)
	if err != nil {
		return Message{}, Usage{}, err
	}
	message, err := client.Messages.New(ctx, c.anthropicParams(settings, messages, tools, maxTokens))
	if err != nil {
		return Message{}, Usage{}, anthropicError(err)
	}
	result, usage := fromAnthropicMessage(message)
	return result, usage, nil
}

func (c Client) anthropicChatStream(ctx context.Context, settings models.LLMSettings, key string, messages []Message, tools []Tool, maxTokens int, onDelta func(string)) (Message, Usage, error) {
	client, err := c.anthropicClient(settings, key)
	if err != nil {
		return Message{}, Usage{}, err
	}
	stream := client.Messages.NewStreaming(ctx, c.anthropicParams(settings, messages, tools, maxTokens))
	defer stream.Close()
	var accumulated anthropic.Message
	emitted := false
	for stream.Next() {
		event := stream.Current()
		if event.Type == "content_block_delta" && event.Delta.Type == "text_delta" && event.Delta.Text != "" {
			if ctx.Err() == nil {
				emitted = true
				onDelta(event.Delta.Text)
			}
		}
		if err := accumulated.Accumulate(event); err != nil {
			return Message{}, Usage{}, MarkRetryable(fmt.Errorf("%w: model stream could not be decoded", ErrUnavailable))
		}
	}
	if err := stream.Err(); err != nil {
		return Message{}, Usage{}, anthropicError(err)
	}
	result, usage := fromAnthropicMessage(&accumulated)
	if !emitted && result.Content != "" && ctx.Err() == nil {
		onDelta(result.Content)
	}
	return result, usage, nil
}
