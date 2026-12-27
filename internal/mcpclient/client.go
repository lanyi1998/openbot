package mcpclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const CallIDKey = "openbot/toolCallId"

type authorizedTransport struct {
	token     string
	origin    *url.URL
	transport http.RoundTripper
	onStatus  func(int)
}

func (t authorizedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != t.origin.Scheme || req.URL.Host != t.origin.Host {
		return nil, errors.New("unexpected MCP destination")
	}
	req = req.Clone(req.Context())
	if t.token != "" {
		req.Header.Set("Authorization", "Bearer "+t.token)
	}
	resp, err := t.transport.RoundTrip(req)
	if err == nil && t.onStatus != nil {
		t.onStatus(resp.StatusCode)
	}
	return resp, err
}

func Connect(ctx context.Context, endpoint, token string, timeout time.Duration, direct bool) (*mcp.ClientSession, error) {
	return ConnectObserved(ctx, endpoint, token, timeout, direct, nil)
}

// ConnectObserved also reports the HTTP status of every response received on the session.
func ConnectObserved(ctx context.Context, endpoint, token string, timeout time.Duration, direct bool, onStatus func(int)) (*mcp.ClientSession, error) {
	origin, err := url.Parse(endpoint)
	if err != nil || origin.Host == "" || (origin.Scheme != "http" && origin.Scheme != "https") || origin.User != nil {
		return nil, errors.New("invalid MCP endpoint")
	}
	transport := http.DefaultTransport
	if direct {
		network := &http.Transport{}
		if defaultTransport, ok := http.DefaultTransport.(*http.Transport); ok {
			network = defaultTransport.Clone()
		}
		network.Proxy = nil
		transport = network
	}
	httpClient := &http.Client{Transport: authorizedTransport{token: token, origin: origin, transport: transport, onStatus: onStatus}, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	client := mcp.NewClient(&mcp.Implementation{Name: "openbot", Version: "1.0.0"}, nil)
	return client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: httpClient, MaxRetries: -1, DisableStandaloneSSE: true}, nil)
}

// ListTools respects server pagination with a bound on discovery work.
func ListTools(ctx context.Context, session *mcp.ClientSession) ([]*mcp.Tool, error) {
	var tools []*mcp.Tool
	cursor := ""
	for page := 0; page < 32; page++ {
		result, err := session.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, err
		}
		tools = append(tools, result.Tools...)
		if len(tools) > 512 {
			return nil, errors.New("MCP discovery limit exceeded")
		}
		if result.NextCursor == "" {
			return tools, nil
		}
		if result.NextCursor == cursor || len(tools) > 512 {
			return nil, errors.New("MCP discovery limit exceeded")
		}
		cursor = result.NextCursor
	}
	return nil, errors.New("MCP discovery limit exceeded")
}

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
}
type Request struct {
	Endpoint  string          `json:"endpoint"`
	Token     string          `json:"token"`
	CallID    string          `json:"callId,omitempty"`
	Name      string          `json:"name,omitempty"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}
type Result struct {
	Tools  []Tool `json:"tools,omitempty"`
	Output string `json:"output,omitempty"`
	Failed bool   `json:"failed,omitempty"`
}
