package bots

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"sync"

	"project/internal/llm"
	"project/internal/mcpregistry"
	"project/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type toolOutcome struct {
	name      string
	arguments [32]byte
	output    string
	err       error
}

type toolCatalog struct {
	scheduler   *Scheduler
	run         models.BotRun
	bot         models.Bot
	definitions []llm.Tool
	labels      map[string]string
	remote      mcpregistry.Tools
	ctx         context.Context
	cancel      context.CancelFunc
	mu          sync.Mutex
	closed      bool
	gateway     bool
	calls       int
	outcomes    map[string]toolOutcome
	images      map[string][]string
}

func (s *Scheduler) newToolCatalog(ctx context.Context, run models.BotRun) (*toolCatalog, error) {
	bot, err := s.Store.Bot(run.UserID, run.BotID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	catalog := &toolCatalog{scheduler: s, run: run, bot: bot, ctx: ctx, cancel: cancel, labels: map[string]string{}, outcomes: map[string]toolOutcome{}, images: map[string][]string{}}
	if s.MCP != nil {
		catalog.remote, err = s.MCP.Discover(ctx)
		if err != nil {
			catalog.close()
			return nil, err
		}
	}
	definitions := []llm.Tool{
		memoryTool("save_memory", "Save an explicitly requested or clearly established durable preference, confirmed fact, or work rule to this Bot's private long-term memory. Never store credentials or sensitive secrets.", true),
		memoryTool("forget_memory", "Forget a saved memory topic when the user asks to correct or forget it.", false),
	}
	definitions = append(definitions, routineTools()...)
	definitions = append(definitions,
		functionTool("create_bot", "Create a new Bot owned by the current user. Use when the user asks you to create additional assistant Bots. Returns the new Bot's ID and name.", map[string]any{
			"name":        map[string]any{"type": "string", "description": "Name of the new Bot"},
			"description": map[string]any{"type": "string", "description": "Responsibility and instructions for the new Bot"},
			"color":       map[string]any{"type": "string", "description": "Optional avatar color: teal, violet, blue, amber, rose, slate, green, orange, gray, gold"},
			"icon":        map[string]any{"type": "string", "description": "Optional classic avatar id: qq-animal-01..37, qq-boy-01..29, qq-girl-01..26"},
		}, "name"),
		functionTool("list_bots", "List this user's Bots with their IDs, names and descriptions so you can choose group members.", map[string]any{}),
		functionTool("handoff_to_bot", "Hand off the current conversation to another Bot owned by the same user. The target Bot receives your message as context and takes over the conversation; the user's chat switches to that Bot. Provide a complete summary of the conversation and clear instructions for what the target should do next.", map[string]any{
			"bot_id":  map[string]any{"type": "string", "description": "Target Bot ID or name"},
			"message": map[string]any{"type": "string", "description": "Complete handoff context for the target Bot, including the user's goal and next steps"},
		}, "bot_id", "message"),
		functionTool("create_group", "Create a group chat owned by the current user with selected Bot members. If coordinator_bot_id is omitted and this Bot is a member, this Bot becomes the coordinator. If initial_task is provided, a group run is queued immediately so the coordinator and members start collaborating. Inside the group, its coordinator can use say, ask_bot, and ask_public to communicate with members; from private chat use send_group_task to start group work asynchronously. To change an existing group's coordinator or members, use update_group instead of creating another group.", map[string]any{
			"name":               map[string]any{"type": "string", "description": "Group chat name"},
			"description":        map[string]any{"type": "string", "description": "Optional group description"},
			"rules":              map[string]any{"type": "string", "description": "Optional collaboration rules for group members"},
			"bot_ids":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Member Bot IDs; the current Bot is added automatically when it is the coordinator"},
			"coordinator_bot_id": map[string]any{"type": "string", "description": "Optional coordinator Bot ID; defaults to the current Bot"},
			"initial_task":       map[string]any{"type": "string", "description": "Optional private task message sent only to the group coordinator to start a group run"},
		}, "name", "bot_ids"),
		functionTool("send_group_task", "Send a task message to an existing group chat owned by the current user and queue a group run so its coordinator and members collaborate. The task is private to the group coordinator only, and the group runs asynchronously in the background; do not wait, poll, or report its progress in the current conversation.", map[string]any{
			"group_id": map[string]any{"type": "string", "description": "Group chat ID"},
			"content":  map[string]any{"type": "string", "description": "Task instructions for the group coordinator (never shown to other members)"},
		}, "group_id", "content"),
		functionTool("update_group", "Update an existing group chat's name, description, rules, coordinator Bot, or member Bot list. Use this instead of creating a replacement group.", map[string]any{
			"group_id":           map[string]any{"type": "string", "description": "Group chat ID"},
			"name":               map[string]any{"type": "string", "description": "Optional new group name"},
			"description":        map[string]any{"type": "string", "description": "Optional new description"},
			"rules":              map[string]any{"type": "string", "description": "Optional new group rules"},
			"coordinator_bot_id": map[string]any{"type": "string", "description": "Optional new coordinator Bot ID"},
			"bot_ids":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional complete member Bot ID list"},
		}, "group_id"),
		functionTool("delete_group", "Delete a group chat owned by the current user when it is no longer needed.", map[string]any{
			"group_id": map[string]any{"type": "string", "description": "Group chat ID"},
		}, "group_id"),
		functionTool("say", "Post a public message in the current group chat. Visible to every member and the user. Use for public announcements or anything meant for everyone.", map[string]any{
			"content": map[string]any{"type": "string", "description": "Public message content"},
		}, "content"),
		functionTool("ask_bot", "Send a private message to one or more group members and receive their private replies sequentially. Visibility is determined by the recipients: only the targets and you can see this private thread. Use for anything secret or targeted (direct questions, role info, private votes). Multiple bot_ids share one private thread and see each other's replies.", map[string]any{
			"bot_id":  map[string]any{"type": "string", "description": "Single member Bot ID or name"},
			"bot_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Multiple member Bot IDs or names in sequence, sharing one private thread"},
			"message": map[string]any{"type": "string", "description": "Private message for the member Bot(s); never shown publicly"},
		}, "message"),
		functionTool("ask_public", "Post a public message that mentions one or more group members and receive their public replies in the group chat sequentially. The message itself is visible to everyone, so never include private or secret content. Use to ask members to speak publicly.", map[string]any{
			"bot_id":  map[string]any{"type": "string", "description": "Single member Bot ID or name"},
			"bot_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Multiple member Bot IDs or names in sequence"},
			"message": map[string]any{"type": "string", "description": "Public prompt for the member(s); visible to everyone"},
		}, "message"),
	)
	if _, ok := s.Runtime.(workspaceRuntime); ok {
		definitions = append(definitions, workspaceTools()...)
		definitions = append(definitions, viewImageTool())
	}
	if _, ok := s.Runtime.(attachmentRuntime); ok {
		definitions = append(definitions, attachmentOutputTool())
	}
	if _, ok := s.Runtime.(shellRuntime); ok {
		definitions = append(definitions, shellTools()...)
	}
	if _, ok := s.Runtime.(skillRuntime); ok {
		skillParameters := map[string]any{"name": map[string]any{"type": "string"}, "content": map[string]any{"type": "string"}}
		definitions = append(definitions,
			functionTool("read_skill", "Read an installed Skill's SKILL.md or an accompanying text file within its directory.", map[string]any{
				"name":  map[string]any{"type": "string"},
				"scope": map[string]any{"type": "string", "enum": []string{"private", "user", "shared"}},
				"path":  map[string]any{"type": "string", "description": "Path relative to the Skill directory; defaults to SKILL.md"},
			}, "name", "scope"),
			functionTool("save_private_skill", "Create or update this Bot's private Skill instruction document for a confirmed repeatable workflow. Save instructions only; never store credentials.", skillParameters, "name", "content"),
			functionTool("save_user_skill", "Create or update a Skill shared by all Bots of this user for a confirmed repeatable workflow. Save instructions only; never store credentials.", skillParameters, "name", "content"),
		)
	}
	for _, tool := range definitions {
		catalog.labels[tool.Function.Name] = tool.Function.Name
	}
	for _, tool := range catalog.remote.Items {
		schema, err := json.Marshal(tool.Schema)
		if err != nil || len(schema) > 16<<10 {
			continue
		}
		var normalized map[string]any
		if json.Unmarshal(schema, &normalized) != nil || normalized["type"] != "object" {
			continue
		}
		definitions = append(definitions, llm.Tool{Type: "function", Function: llm.Function{Name: tool.Name, Description: clip(tool.Description, 1500), Parameters: normalized}})
		catalog.labels[tool.Name] = tool.Label
	}
	catalog.definitions = definitions
	return catalog, nil
}

func (c *toolCatalog) close() {
	c.cancel()
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.closed = true
		c.remote.Close()
	}
}

func (c *toolCatalog) invoke(ctx context.Context, call llm.ToolCall) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.ctx.Err() != nil || ctx.Err() != nil {
		return "", ErrUnauthorized
	}
	label, ok := c.labels[call.Function.Name]
	if !ok || len(call.Function.Arguments) > 2<<20 {
		return "", ErrInvalid
	}
	if call.ID == "" {
		call.ID = uuid.NewString()
	}
	if len(call.ID) > 200 {
		return "", ErrInvalid
	}
	signature := sha256.Sum256([]byte(call.Function.Arguments))
	if previous, ok := c.outcomes[call.ID]; ok {
		if previous.name != call.Function.Name || previous.arguments != signature {
			return "", ErrConflict
		}
		return previous.output, previous.err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(c.ctx, cancel)
	defer stop()
	if c.gateway {
		var active models.BotRun
		err := c.scheduler.Store.DB.WithContext(c.ctx).Where("id = ? AND user_id = ? AND bot_id = ? AND status = ? AND claimed = ?", c.run.ID, c.run.UserID, c.run.BotID, Running, true).First(&active).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", ErrUnauthorized
		}
		if err != nil {
			return "", err
		}
	}
	c.calls++
	collector := &toolImageCollector{}
	// Tool execution must use the Run context so runtimeKey (container name),
	// Bot/session metadata and group context are preserved. The HTTP request
	// context comes from the Bot runtime's --mcp-call process and lacks them.
	execCtx := context.WithValue(c.ctx, toolImagesKey{}, collector)
	output, err := c.scheduler.invokeTool(execCtx, c.run, c.bot, c.remote, call, label)
	if len(collector.images) > 0 {
		if c.images == nil {
			c.images = map[string][]string{}
		}
		c.images[call.ID] = append(c.images[call.ID], collector.images...)
	}
	c.outcomes[call.ID] = toolOutcome{name: call.Function.Name, arguments: signature, output: output, err: err}
	return output, err
}

func (c *toolCatalog) takeImages(callID string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.images == nil {
		return nil
	}
	images := c.images[callID]
	delete(c.images, callID)
	return images
}
