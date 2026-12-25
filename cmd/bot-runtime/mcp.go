package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"project/internal/mcpclient"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The runtime always uses the controller's MCP endpoint for shared tools.
// Credentials are supplied over the Docker exec input stream for the current Run.
func mcpCommand(action string) error {
	var request mcpclient.Request
	if err := json.NewDecoder(io.LimitReader(os.Stdin, (2<<20)+(64<<10))).Decode(&request); err != nil {
		return err
	}
	if request.Endpoint == "" || request.Token == "" {
		return errors.New("MCP endpoint unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	session, err := mcpclient.Connect(ctx, request.Endpoint, request.Token, 100*time.Second, true)
	if err != nil {
		return err
	}
	defer session.Close()
	switch action {
	case "--mcp-list":
		list, err := mcpclient.ListTools(ctx, session)
		if err != nil {
			return err
		}
		result := mcpclient.Result{Tools: make([]mcpclient.Tool, 0, len(list))}
		for _, tool := range list {
			if tool == nil {
				continue
			}
			schema, err := json.Marshal(tool.InputSchema)
			if err != nil {
				return err
			}
			result.Tools = append(result.Tools, mcpclient.Tool{Name: tool.Name, Description: tool.Description, Schema: schema})
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	case "--mcp-call":
		if request.Name == "" {
			return errors.New("missing tool name")
		}
		if len(request.Arguments) == 0 {
			request.Arguments = json.RawMessage("{}")
		}
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: request.Name, Arguments: request.Arguments, Meta: mcp.Meta{mcpclient.CallIDKey: request.CallID}})
		if err != nil {
			return err
		}
		var output strings.Builder
		for _, content := range result.Content {
			if text, ok := content.(*mcp.TextContent); ok {
				output.WriteString(text.Text)
			}
		}
		return json.NewEncoder(os.Stdout).Encode(mcpclient.Result{Output: output.String(), Failed: result.IsError})
	default:
		return errors.New("invalid MCP request")
	}
}
