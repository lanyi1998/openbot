package bots

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"project/internal/llm"
	"project/internal/mcpregistry"
	"project/internal/models"

	"github.com/google/uuid"
)

type toolModel interface {
	Chat(context.Context, []llm.Message, []llm.Tool, int) (llm.Message, llm.Usage, error)
}

type streamModel interface {
	ChatStream(context.Context, []llm.Message, []llm.Tool, int, func(string)) (llm.Message, llm.Usage, error)
}

type skillRuntime interface {
	ReadSkill(context.Context, models.Bot, string, string, string) (string, error)
	SaveSkill(context.Context, models.Bot, string, string, string) error
}

type toolPreference interface{ ToolsEnabled() bool }

func memoryTool(name, description string, save bool) llm.Tool {
	properties := map[string]any{"topic": map[string]any{"type": "string", "description": "Stable memory topic"}}
	required := []string{"topic"}
	if save {
		properties["content"] = map[string]any{"type": "string", "description": "Durable fact or preference"}
		required = append(required, "content")
	}
	return llm.Tool{Type: "function", Function: llm.Function{Name: name, Description: description, Parameters: map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}}}
}

const (
	modelRetryLimit = 3
	maxReplyTokens  = llm.DefaultReplyTokens
)

type replyOutput struct {
	segments []string
	emit     func(segment int, delta string)
}

func (s *Scheduler) replyOutput(runID string) *replyOutput {
	output := &replyOutput{emit: func(int, string) {}}
	if s.Streams != nil {
		output.emit = func(segment int, delta string) { s.Streams.Write(runID, segment, delta) }
	}
	return output
}

// Each model response is emitted as a separate assistant message segment.
func (o *replyOutput) segment() func(string) {
	index := len(o.segments)
	o.segments = append(o.segments, "")
	return func(delta string) {
		if delta == "" {
			return
		}
		o.segments[index] += delta
		o.emit(index, delta)
	}
}

func (o *replyOutput) text() string {
	return joinSegments(o.segments)
}

func (o *replyOutput) visibleSegments() []string {
	segments := make([]string, 0, len(o.segments))
	for _, segment := range o.segments {
		if strings.TrimSpace(segment) != "" {
			segments = append(segments, segment)
		}
	}
	return segments
}

func nonEmptyReply(message llm.Message) error {
	if strings.TrimSpace(message.Content) == "" && len(message.ToolCalls) == 0 {
		return llm.MarkRetryable(llm.EmptyResponseError{FinishReason: message.FinishReason})
	}
	return nil
}

func (s *Scheduler) withModelRetry(ctx context.Context, runID string, output *replyOutput, call func(func(string)) (llm.Message, llm.Usage, error), check func(llm.Message) error) (llm.Message, llm.Usage, error) {
	var total llm.Usage
	var message llm.Message
	var err error
	for attempt := 0; attempt <= modelRetryLimit; attempt++ {
		if attempt > 0 {
			delay := time.Duration(2<<(attempt-1)) * time.Second
			log.Printf("OpenBot run %s retrying model request (%d/%d) after: %s", runID, attempt, modelRetryLimit, err)
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return message, total, ctx.Err()
			case <-timer.C:
			}
		}
		var u llm.Usage
		emit := output.segment()
		emitted := false
		message, u, err = call(func(delta string) {
			if delta != "" && ctx.Err() == nil {
				emitted = true
				emit(delta)
			}
		})
		if err == nil && !emitted && ctx.Err() == nil {
			emit(message.Content)
		}
		total.Input += u.Input
		total.Output += u.Output
		if err == nil || message.FinishReason != "" {
			log.Printf("OpenBot run %s model response: finish_reason=%s input_tokens=%d output_tokens=%d", runID, llm.FinishReasonLabel(message.FinishReason), u.Input, u.Output)
		}
		if err == nil && check != nil {
			err = check(message)
		}
		if err == nil {
			return message, total, nil
		}
		if ctx.Err() != nil || !llm.Retryable(err) {
			return message, total, err
		}
	}
	return message, total, err
}

func emptyResponseError(err error) error {
	var empty llm.EmptyResponseError
	if errors.As(err, &empty) {
		return stageError("Model response", empty.Detail(), err)
	}
	return err
}

const interjectionContinuePrompt = "The user message above was sent while you were working. Continue the original task now and do not stop until it is complete."

func (s *Scheduler) pendingRunMessages(run models.BotRun, after uint64) ([]models.BotMessage, error) {
	var pending []models.BotMessage
	err := s.Store.DB.Where("user_id = ? AND bot_id = ? AND run_id = ? AND role = ? AND id > ?", run.UserID, run.BotID, run.ID, "user", after).Order("id").Find(&pending).Error
	return pending, err
}

// runInbox delivers user messages sent during an active run into its model context.
type runInbox struct {
	scheduler *Scheduler
	run       models.BotRun
	lastID    uint64
	injected  bool
	nudged    bool
}

func (s *Scheduler) newRunInbox(run models.BotRun) *runInbox {
	return &runInbox{scheduler: s, run: run, lastID: run.MessageID}
}

func (in *runInbox) inject(ctx context.Context, messages []llm.Message) ([]llm.Message, error) {
	pending, err := in.scheduler.pendingRunMessages(in.run, in.lastID)
	if err != nil || len(pending) == 0 {
		return messages, err
	}
	ids := make([]uint64, 0, len(pending))
	for _, item := range pending {
		ids = append(ids, item.ID)
	}
	grouped, err := in.scheduler.Store.filesByMessage(in.run.UserID, ids)
	if err != nil {
		return messages, err
	}
	var bot models.Bot
	loaded := false
	for _, item := range pending {
		content, images := item.Content, []string(nil)
		if files := grouped[item.ID]; len(files) > 0 {
			if !loaded {
				bot, err = in.scheduler.Store.Bot(in.run.UserID, in.run.BotID)
				if err != nil {
					return messages, err
				}
				loaded = true
			}
			if err := in.scheduler.importAttachmentFiles(ctx, bot, files); err != nil {
				return messages, err
			}
			extra, imgs, err := in.scheduler.inputAttachmentContext(files)
			if err != nil {
				return messages, err
			}
			content += extra
			images = imgs
		}
		messages = append(messages, llm.Message{Role: "user", Content: content, Images: images})
		in.lastID = item.ID
	}
	in.injected, in.nudged = true, false
	return messages, nil
}

func (in *runInbox) arrived() (bool, error) {
	pending, err := in.scheduler.pendingRunMessages(in.run, in.lastID)
	if err != nil {
		return false, err
	}
	return len(pending) > 0, nil
}

func (in *runInbox) continued() {
	in.injected, in.nudged = false, false
}

func (in *runInbox) nudge(messages []llm.Message, response llm.Message) ([]llm.Message, bool) {
	if !in.injected || in.nudged {
		return messages, false
	}
	response.Role = "assistant"
	messages = append(messages, response, llm.Message{Role: "system", Content: interjectionContinuePrompt})
	in.nudged, in.injected = true, false
	return messages, true
}

func (s *Scheduler) completeStream(ctx context.Context, run models.BotRun, messages []llm.Message, output *replyOutput) (string, llm.Usage, error) {
	var usage llm.Usage
	inbox := s.newRunInbox(run)
	for {
		var err error
		messages, err = inbox.inject(ctx, messages)
		if err != nil {
			return output.text(), usage, err
		}
		var message llm.Message
		var u llm.Usage
		if stream, ok := s.Model.(streamModel); ok {
			message, u, err = s.withModelRetry(ctx, run.ID, output, func(onDelta func(string)) (llm.Message, llm.Usage, error) {
				return stream.ChatStream(ctx, messages, nil, maxReplyTokens, onDelta)
			}, nonEmptyReply)
		} else {
			message, u, err = s.withModelRetry(ctx, run.ID, output, func(_ func(string)) (llm.Message, llm.Usage, error) {
				content, u, err := s.Model.Complete(ctx, messages, maxReplyTokens)
				return llm.Message{Role: "assistant", Content: content}, u, err
			}, nonEmptyReply)
		}
		usage.Input += u.Input
		usage.Output += u.Output
		if err != nil {
			return output.text(), usage, emptyResponseError(err)
		}
		message.Role = "assistant"
		arrived, err := inbox.arrived()
		if err != nil {
			return output.text(), usage, err
		}
		if arrived {
			messages = append(messages, message)
			continue
		}
		if next, ok := inbox.nudge(messages, message); ok {
			messages = next
			continue
		}
		return output.text(), usage, nil
	}
}

func (s *Scheduler) reply(ctx context.Context, run models.BotRun, messages []llm.Message) (string, llm.Usage, error) {
	return s.replyWithOutput(ctx, run, messages, s.replyOutput(run.ID), true)
}

func (s *Scheduler) replyWithOutput(ctx context.Context, run models.BotRun, messages []llm.Message, output *replyOutput, gateway bool) (string, llm.Usage, error) {
	model, ok := s.Model.(toolModel)
	if !ok {
		return s.completeStream(ctx, run, messages, output)
	}
	if preference, ok := model.(toolPreference); ok && !preference.ToolsEnabled() {
		return s.completeStream(ctx, run, messages, output)
	}

	catalog, err := s.newToolCatalog(ctx, run)
	if err != nil {
		return "", llm.Usage{}, operationError("Tool discovery", "Prepare tool catalog", err)
	}
	defer catalog.close()

	definitions := catalog.definitions
	invoke := func(call llm.ToolCall) (string, error) { return catalog.invoke(ctx, call) }
	if gateway {
		if runtime, ok := s.Runtime.(mcpRuntime); ok {
			token, err := s.activateMCP(run, catalog)
			if err != nil {
				return "", llm.Usage{}, operationError("MCP connection", "Activate internal MCP", err)
			}
			defer s.deactivateMCP(run)
			definitions, err = runtime.MCPList(ctx, catalog.bot, token)
			if err != nil {
				return "", llm.Usage{}, operationError("MCP connection", "Discover tools from Bot runtime", err)
			}
			invoke = func(call llm.ToolCall) (string, error) { return runtime.MCPCall(ctx, catalog.bot, token, call) }
		}
	}
	gc := groupTurnFromContext(ctx)
	filtered := make([]llm.Tool, 0, len(definitions))
	for _, definition := range definitions {
		name := definition.Function.Name
		if gc != nil {
			switch name {
			case "send_file", "create_bot", "list_bots", "create_group", "update_group", "delete_group", "send_group_task", "handoff_to_bot":
				continue
			}
		}
		switch name {
		case "say", "ask_bot", "ask_public":
			if gc == nil || gc.kind != models.GroupTurnCoordinator {
				continue
			}
		}
		filtered = append(filtered, definition)
	}
	definitions = filtered
	inputBudget := modelBudget(s.Model)
	definitions = selectDefinitions(definitions, messages[len(messages)-1].Content, inputBudget)
	allowed := map[string]bool{}
	for _, tool := range definitions {
		allowed[tool.Function.Name] = true
	}

	encoded, err := json.Marshal(definitions)
	if err != nil {
		return "", llm.Usage{}, operationError("Tool discovery", "Encode model tool definitions", err)
	}
	messageLimit := inputBudget - utf8.RuneCount(encoded) - 256
	rawHistory := len(messages) - 2
	var usage llm.Usage
	inbox := s.newRunInbox(run)
	for {
		messages, err = inbox.inject(ctx, messages)
		if err != nil {
			return output.text(), usage, err
		}
		messages, rawHistory = fitToolMessages(messages, rawHistory, messageLimit)
		if messageChars(messages) > messageLimit {
			return output.text(), usage, ErrContextBudget
		}
		var response llm.Message
		var u llm.Usage
		if stream, ok := model.(streamModel); ok {
			response, u, err = s.withModelRetry(ctx, run.ID, output, func(onDelta func(string)) (llm.Message, llm.Usage, error) {
				return stream.ChatStream(ctx, messages, definitions, maxReplyTokens, onDelta)
			}, nonEmptyReply)
		} else {
			response, u, err = s.withModelRetry(ctx, run.ID, output, func(_ func(string)) (llm.Message, llm.Usage, error) {
				return model.Chat(ctx, messages, definitions, maxReplyTokens)
			}, nonEmptyReply)
		}
		usage.Input += u.Input
		usage.Output += u.Output
		if err != nil {
			return output.text(), usage, emptyResponseError(err)
		}
		if len(response.ToolCalls) == 0 {
			arrived, inboxErr := inbox.arrived()
			if inboxErr != nil {
				return output.text(), usage, inboxErr
			}
			if arrived {
				response.Role = "assistant"
				messages = append(messages, response)
				continue
			}
			if next, ok := inbox.nudge(messages, response); ok {
				messages = next
				continue
			}
			return output.text(), usage, nil
		}
		inbox.continued()
		response.Role = "assistant"
		messages = append(messages, response)
		var loadedImages []string
		asyncQueued := false
		handoffQueued := false
		for _, call := range response.ToolCalls {
			if ctx.Err() != nil {
				return output.text(), usage, ctx.Err()
			}
			if call.ID == "" {
				call.ID = uuid.NewString()
			}
			result := "Tool unavailable or call failed."
			if allowed[call.Function.Name] {
				if value, err := invoke(call); err == nil {
					result = value
					if (call.Function.Name == "send_group_task" && strings.Contains(value, `"queued":true`)) || (call.Function.Name == "create_group" && strings.Contains(value, `"taskQueued":true`)) {
						asyncQueued = true
					}
					if call.Function.Name == "handoff_to_bot" && strings.Contains(value, `"handedOff":true`) {
						handoffQueued = true
					}
				}
			}
			result = clip(result, 6000)
			messages = append(messages, llm.Message{Role: "tool", ToolCallID: call.ID, Content: clip(result, min(6000, inputBudget/12))})
			if images := catalog.takeImages(call.ID); len(images) > 0 {
				loadedImages = append(loadedImages, images...)
			}
		}
		if len(loadedImages) > 0 {
			messages = append(messages, llm.Message{Role: "user", Content: "The view_image tool loaded the following image(s) from the workspace for you to inspect.", Images: loadedImages})
		}
		if asyncQueued || handoffQueued {
			if len(output.visibleSegments()) == 0 {
				emit := output.segment()
				if handoffQueued {
					emit("已将会话移交给目标 Bot。")
				} else {
					emit("任务已发送到群聊，群内 Bot 将异步继续处理。")
				}
			}
			return output.text(), usage, nil
		}
	}
}

func selectDefinitions(all []llm.Tool, query string, budget int) []llm.Tool {
	var definitions, remote []llm.Tool
	for _, tool := range all {
		if strings.HasPrefix(tool.Function.Name, "mcp_") {
			remote = append(remote, tool)
		} else {
			definitions = append(definitions, tool)
		}
	}
	terms := queryTerms(query)
	score := func(tool llm.Tool) int {
		points := 0
		for _, term := range terms {
			if strings.Contains(strings.ToLower(tool.Function.Description), term) {
				points++
			}
		}
		return points
	}
	sort.SliceStable(remote, func(i, j int) bool { return score(remote[i]) > score(remote[j]) })
	for _, tool := range remote {
		candidate := append(definitions, tool)
		data, err := json.Marshal(candidate)
		if err != nil || utf8.RuneCount(data) > max(4000, budget/3) {
			continue
		}
		definitions = candidate
	}
	return definitions
}

func (s *Scheduler) callTool(ctx context.Context, run models.BotRun, tools mcpregistry.Tools, call llm.ToolCall) (string, error) {
	if call.Function.Name == "say" {
		return s.callGroupSay(ctx, call.Function.Arguments)
	}
	if call.Function.Name == "ask_bot" {
		return s.callGroupAsk(ctx, call.Function.Arguments, false)
	}
	if call.Function.Name == "ask_public" {
		return s.callGroupAsk(ctx, call.Function.Arguments, true)
	}
	if call.Function.Name == "create_bot" {
		return s.callCreateBot(run, call.Function.Arguments)
	}
	if call.Function.Name == "list_bots" {
		return s.callListBots(run)
	}
	if call.Function.Name == "create_group" {
		return s.callCreateGroup(run, call.Function.Arguments)
	}
	if call.Function.Name == "send_group_task" {
		return s.callSendGroupTask(run, call.Function.Arguments)
	}
	if call.Function.Name == "update_group" {
		return s.callUpdateGroup(run, call.Function.Arguments)
	}
	if call.Function.Name == "delete_group" {
		return s.callDeleteGroup(run, call.Function.Arguments)
	}
	if call.Function.Name == "handoff_to_bot" {
		return s.callHandoffToBot(run, call.Function.Arguments)
	}
	if call.Function.Name == "save_memory" || call.Function.Name == "forget_memory" {
		var arguments struct {
			Topic   string `json:"topic"`
			Content string `json:"content"`
		}
		if len(call.Function.Arguments) > 64<<10 || json.Unmarshal([]byte(call.Function.Arguments), &arguments) != nil || strings.TrimSpace(arguments.Topic) == "" {
			return "", ErrInvalid
		}
		if call.Function.Name == "forget_memory" {
			return "Memory removed.", s.Store.ForgetTopic(run.UserID, run.BotID, arguments.Topic)
		}
		return "Memory saved.", s.Store.Remember(run.UserID, run.BotID, arguments.Topic, arguments.Content)
	}
	if call.Function.Name == "send_file" {
		return s.sendAttachment(ctx, run, call.Function.Arguments)
	}
	if call.Function.Name == "workspace_list" || call.Function.Name == "workspace_read" || call.Function.Name == "workspace_write" {
		return s.callWorkspace(ctx, run, call.Function.Name, call.Function.Arguments)
	}
	if call.Function.Name == "bash" {
		return s.callShell(ctx, run, call.Function.Arguments)
	}
	if call.Function.Name == "view_image" {
		return s.callViewImage(ctx, run, call.Function.Arguments)
	}
	if call.Function.Name == "list_routines" || call.Function.Name == "save_routine" || call.Function.Name == "delete_routine" {
		result, err := s.Store.callRoutineTool(run, call.Function.Name, call.Function.Arguments)
		if err == nil {
			s.Wake()
		}
		return result, err
	}
	if call.Function.Name == "read_skill" || call.Function.Name == "save_private_skill" || call.Function.Name == "save_user_skill" {
		runtime, ok := s.Runtime.(skillRuntime)
		if !ok {
			return "", ErrInvalid
		}
		var arguments struct {
			Name    string `json:"name"`
			Scope   string `json:"scope"`
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if len(call.Function.Arguments) > 128<<10 || json.Unmarshal([]byte(call.Function.Arguments), &arguments) != nil {
			return "", ErrInvalid
		}
		bot, err := s.Store.Bot(run.UserID, run.BotID)
		if err != nil {
			return "", err
		}
		if call.Function.Name == "read_skill" {
			return runtime.ReadSkill(ctx, bot, arguments.Scope, arguments.Name, arguments.Path)
		}
		if call.Function.Name == "save_user_skill" {
			return "User Skill saved.", runtime.SaveSkill(ctx, bot, "user", arguments.Name, arguments.Content)
		}
		return "Private Skill saved.", runtime.SaveSkill(ctx, bot, "private", arguments.Name, arguments.Content)
	}
	if s.MCP == nil {
		return "", ErrInvalid
	}
	return tools.Call(ctx, *s.MCP, call.Function.Name, call.Function.Arguments)
}

func messageChars(messages []llm.Message) int {
	total := 0
	for _, message := range messages {
		total += utf8.RuneCountInString(message.Content) + 64 + len(message.Images)*1024
		for _, call := range message.ToolCalls {
			total += utf8.RuneCountInString(call.Function.Arguments) + len(call.Function.Name) + len(call.ID) + 64
		}
	}
	return total
}

func fitToolMessages(messages []llm.Message, historyCount, limit int) ([]llm.Message, int) {
	for messageChars(messages) > limit && historyCount > 0 {
		drop := 1
		for drop < historyCount && messages[1+drop].Role != "user" {
			drop++
		}
		messages = append(messages[:1], messages[1+drop:]...)
		historyCount -= drop
	}
	for i := range messages {
		if messageChars(messages) <= limit {
			break
		}
		if messages[i].Role == "tool" {
			messages[i].Content = clip(messages[i].Content, 500)
		}
	}
	return messages, historyCount
}
