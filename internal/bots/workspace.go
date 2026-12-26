package bots

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"project/internal/llm"
	"project/internal/models"
	"project/internal/workspace"
)

type workspaceRuntime interface {
	Workspace(context.Context, models.Bot, workspace.Request) (string, error)
}

func (d *DockerRuntime) Workspace(ctx context.Context, bot models.Bot, request workspace.Request) (string, error) {
	exists, err := d.inspectContainer(ctx, bot)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", errors.New("Bot container unavailable")
	}
	var output bytes.Buffer
	err = d.execRuntime(ctx, d.containerName(bot), []string{"/usr/local/bin/openbot-runtime", "--workspace"}, request, &output)
	return output.String(), err
}

func workspaceTools() []llm.Tool {
	scope := map[string]any{"type": "string", "enum": []string{"private", "shared", "deliverables", "group"}, "description": "private (this Bot's working files), shared (all Bots of this user), deliverables (this Bot's final deliverables), or group (the current group chat shared folder; only inside a group chat)"}
	file := map[string]any{"type": "string", "description": "Relative path within the chosen workspace"}
	return []llm.Tool{
		functionTool("workspace_list", "List files in this Bot's private workspace, deliverables folder, the current user's shared workspace, or the current group chat's shared folder.", map[string]any{"scope": scope, "path": file}, "scope"),
		functionTool("workspace_read", "Read a text file within the chosen workspace.", map[string]any{"scope": scope, "path": file}, "scope", "path"),
		functionTool("workspace_write", "Save a text work product in the private workspace, deliverables folder, the user's shared workspace, or the current group chat's shared folder.", map[string]any{"scope": scope, "path": file, "content": map[string]any{"type": "string"}}, "scope", "path", "content"),
	}
}

func (s *Scheduler) callWorkspace(ctx context.Context, run models.BotRun, name, raw string) (string, error) {
	runtime, ok := s.Runtime.(workspaceRuntime)
	if !ok {
		return "", ErrInvalid
	}
	var request workspace.Request
	if len(raw) > 2<<20 || json.Unmarshal([]byte(raw), &request) != nil {
		return "", ErrInvalid
	}
	switch name {
	case "workspace_list":
		request.Action = "list"
	case "workspace_read":
		request.Action = "read"
	case "workspace_write":
		request.Action = "write"
	default:
		return "", ErrInvalid
	}
	if request.Scope == "group" {
		gc := groupTurnFromContext(ctx)
		if gc == nil {
			return "Group workspace is only available inside a group chat.", nil
		}
		files, err := s.authorizedGroupFiles(ctx, gc.exec, gc.bot)
		if err != nil {
			return "", err
		}
		return files.workspaceAction(request)
	}
	bot, err := s.Store.Bot(run.UserID, run.BotID)
	if err != nil {
		return "", err
	}
	return runtime.Workspace(ctx, bot, request)
}
