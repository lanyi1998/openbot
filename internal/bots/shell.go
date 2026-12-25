package bots

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"project/internal/llm"
	"project/internal/models"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"
)

const (
	defaultShellTimeout = 120
	maxShellTimeout     = 7 * 24 * 3600
	maxShellOutput      = 16 << 10
)

type shellRuntime interface {
	Shell(context.Context, models.Bot, string, int) (string, error)
}

func shellTools() []llm.Tool {
	return []llm.Tool{functionTool("bash", "Run a bash command inside this Bot's container. The default working directory is /workspace/private (persistent, files can be sent with send_file). /workspace/deliverables is for final deliverable files, /workspace/shared is shared with the same user's other Bots, /skills is read-only shared skills. The container has agent-browser (Chrome), python3, uv, node, npm, git, curl, jq, ffmpeg, imagemagick, pandoc and standard Unix tools. Output is limited, so pipe long output or write files instead. Dependencies and language packages belong in the persistent unified directory /opt/openbot/deps ($OPENBOT_DEPS), never inside workspaces: Python (pip install), Node (npm install -g), Go (go install) are preconfigured to use it, and $HOME is persistent there too; do not create pylibs, node_modules, venv, target or similar dependency folders in workspace folders.",
		map[string]any{
			"command":         map[string]any{"type": "string", "description": "Bash command to execute"},
			"timeout_seconds": map[string]any{"type": "integer", "description": "Timeout in seconds (default 120, maximum 604800 / 7 days)"},
		}, "command")}
}

func (s *Scheduler) callShell(ctx context.Context, run models.BotRun, raw string) (string, error) {
	runtime, ok := s.Runtime.(shellRuntime)
	if !ok {
		return "", ErrInvalid
	}
	var input struct {
		Command string `json:"command"`
		Timeout int    `json:"timeout_seconds"`
	}
	if len(raw) > 64<<10 || json.Unmarshal([]byte(raw), &input) != nil || strings.TrimSpace(input.Command) == "" {
		return "", ErrInvalid
	}
	if input.Timeout <= 0 {
		input.Timeout = defaultShellTimeout
	}
	if input.Timeout > maxShellTimeout {
		input.Timeout = maxShellTimeout
	}
	bot, err := s.Store.Bot(run.UserID, run.BotID)
	if err != nil {
		return "", err
	}
	output, err := runtime.Shell(ctx, bot, input.Command, input.Timeout)
	if err != nil {
		return "", err
	}
	return clip(output, maxShellOutput), nil
}

type cappedShellOutput struct{ bytes.Buffer }

func (w *cappedShellOutput) Write(p []byte) (int, error) {
	if remaining := maxShellOutput - w.Len(); remaining > 0 {
		_, _ = w.Buffer.Write(p[:min(remaining, len(p))])
	}
	return len(p), nil
}

// Shell runs a bash command inside the Bot container as the unprivileged bot user.
func (d *DockerRuntime) Shell(ctx context.Context, bot models.Bot, command string, timeout int) (string, error) {
	exists, err := d.inspectContainer(ctx, bot)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", errors.New("Bot container unavailable")
	}
	script := "DEPS=\"${OPENBOT_DEPS:-/opt/openbot/deps}\"; mkdir -p \"$HOME\" \"$DEPS/python\" \"$DEPS/node\" \"$DEPS/go\" \"$DEPS/cargo\" \"$DEPS/rustup\" \"$DEPS/gems\" \"$DEPS/composer\" \"$DEPS/bin\" /tmp/openbot-browser /tmp/uv-cache /tmp/npm-cache /tmp/pip-cache /tmp/go-cache 2>/dev/null; " + command
	process, err := d.Client.ExecCreate(ctx, d.runtimeContainerName(ctx, bot), client.ExecCreateOptions{
		User:         "10001:10001",
		WorkingDir:   "/workspace/private",
		Cmd:          []string{"timeout", "-k", "5", strconv.Itoa(timeout), "bash", "-lc", script},
		AttachStdout: true,
		AttachStderr: true,
	})
	if err != nil {
		return "", operationError("Shell execution", "Create shell process", err)
	}
	stream, err := d.Client.ExecAttach(ctx, process.ID, client.ExecAttachOptions{})
	if err != nil {
		return "", operationError("Shell execution", "Attach shell process", err)
	}
	defer stream.Close()
	cancelStream := context.AfterFunc(ctx, stream.Close)
	defer cancelStream()
	var output cappedShellOutput
	if _, err := stdcopy.StdCopy(&output, &output, stream.Reader); err != nil && ctx.Err() == nil {
		return "", operationError("Shell execution", "Read shell output", err)
	}
	result, err := d.Client.ExecInspect(ctx, process.ID, client.ExecInspectOptions{})
	if err != nil {
		return "", operationError("Shell execution", "Inspect shell process", err)
	}
	text := output.String()
	if result.ExitCode != 0 {
		text = strings.TrimRight(text, "\n") + fmt.Sprintf("\n[exit code %d]", result.ExitCode)
	}
	if strings.TrimSpace(text) == "" {
		text = "(no output)"
	}
	return text, nil
}
