package bots

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"project/internal/llm"

	"github.com/moby/moby/client"
)

type diagnosticTransport func(*http.Request) (*http.Response, error)

func (f diagnosticTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestEmptyModelResponseDiagnosticIncludesFinishReason(t *testing.T) {
	for _, tc := range []struct{ reason, expected string }{
		{"length", "length"},
		{"insufficient_system_resource", "insufficient_system_resource"},
		{"", "missing"},
		{"private-provider-response", "unknown"},
	} {
		err := nonEmptyReply(llm.Message{FinishReason: tc.reason})
		if !llm.Retryable(err) {
			t.Fatalf("empty reply should be retryable: %v", err)
		}
		failure := describeFailure("Model request", emptyResponseError(err))
		if failure.Stage != "Model response" || failure.Detail != "Model returned an empty response (finish_reason="+tc.expected+")" {
			t.Fatalf("unexpected diagnostic: %+v", failure)
		}
	}
}

func TestMissingDockerDependenciesAreVisibleAndPersisted(t *testing.T) {
	docker, err := client.New(client.WithHost("http://docker.invalid"), client.WithAPIVersion("1.45"), client.WithHTTPClient(&http.Client{
		Transport: diagnosticTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodGet {
				t.Fatalf("unexpected Docker mutation: %s %s", r.Method, r.URL.Path)
			}
			return &http.Response{StatusCode: http.StatusNotFound, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"message":"resource missing"}`)), Request: r}, nil
		}),
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer docker.Close()
	runtime := &DockerRuntime{Client: docker, ControlContainer: "openbot-control", Image: "openbot-runtime:local"}
	checks := runtime.Checks(context.Background())
	if len(checks) != 2 || checks[0].Ready || checks[1].Ready || !strings.Contains(checks[0].Detail, `"openbot-control" was not found`) || !strings.Contains(checks[1].Detail, `"openbot-runtime:local" was not found`) {
		t.Fatalf("unexpected dependency checks: %+v", checks)
	}
	store := testStore(t)
	bot, err := store.Create(10, BotForm{Name: "Failed Bot"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.Enqueue(10, bot.ID, "Hello")
	if err != nil {
		t.Fatal(err)
	}
	scheduler := NewScheduler(store, nil, runtime, 1)
	scheduler.wg.Add(1)
	scheduler.executeContainer(context.Background(), bot, run, "test-runtime-token")
	saved, err := store.Run(10, bot.ID, run.ID)
	if err != nil || saved.Status != Failed || saved.Claimed || saved.FailureStage != "Docker control container" || !strings.Contains(saved.FailureDetail, "openbot-control") {
		t.Fatalf("failed run diagnostic: %+v %v", saved, err)
	}
	encoded, err := json.Marshal(saved)
	if err != nil || strings.Contains(string(encoded), "openbot-control") || strings.Contains(string(encoded), "Check existing Bot storage") || !strings.Contains(string(encoded), "Bot 运行环境异常") || !strings.Contains(string(encoded), saved.ID) {
		t.Fatalf("user failure message is not friendly or leaks admin diagnostics: %s %v", encoded, err)
	}
}
