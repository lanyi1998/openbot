package bots

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"project/internal/llm"
	"project/internal/mcpclient"
	"project/internal/models"
)

func ControlURL(port int, path string) string {
	return fmt.Sprintf("http://%s:%d%s", controlHostAlias, port, path)
}

type mcpRuntime interface {
	MCPList(context.Context, models.Bot, string) ([]llm.Tool, error)
	MCPCall(context.Context, models.Bot, string, llm.ToolCall) (string, error)
}

func (d *DockerRuntime) mcpRequest(ctx context.Context, bot models.Bot, command string, request mcpclient.Request) (mcpclient.Result, error) {
	var response mcpclient.Result
	exists, err := d.inspectContainer(ctx, bot)
	if err != nil {
		return response, err
	}
	if !exists {
		return response, errors.New("Bot container unavailable")
	}
	request.Endpoint = ControlURL(d.Port, "/api/v1/internal/mcp")
	var output bytes.Buffer
	err = d.execRuntime(ctx, d.containerName(bot), []string{"/usr/local/bin/openbot-runtime", command}, request, &output)
	if err != nil {
		return response, err
	}
	if err := json.Unmarshal(output.Bytes(), &response); err != nil {
		return response, err
	}
	return response, nil
}

func (d *DockerRuntime) MCPList(ctx context.Context, bot models.Bot, token string) ([]llm.Tool, error) {
	result, err := d.mcpRequest(ctx, bot, "--mcp-list", mcpclient.Request{Token: token})
	if err != nil {
		return nil, err
	}
	definitions := make([]llm.Tool, 0, len(result.Tools))
	for _, tool := range result.Tools {
		definitions = append(definitions, llm.Tool{Type: "function", Function: llm.Function{Name: tool.Name, Description: tool.Description, Parameters: tool.Schema}})
	}
	return definitions, nil
}

func (d *DockerRuntime) MCPCall(ctx context.Context, bot models.Bot, token string, call llm.ToolCall) (string, error) {
	result, err := d.mcpRequest(ctx, bot, "--mcp-call", mcpclient.Request{Token: token, CallID: call.ID, Name: call.Function.Name, Arguments: toolArguments(call.Function.Arguments)})
	if err != nil {
		return "", err
	}
	if result.Failed {
		return result.Output, errors.New("MCP tool call failed")
	}
	return result.Output, nil
}
