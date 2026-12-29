package bots

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"project/internal/models"

	"github.com/moby/moby/client"
)

func TestBotExecCredentials(t *testing.T) {
	boot := Bootstrap{URL: "http://controller/execute", Token: "one"}
	if got := strings.Join(boot.execEnv(), " "); got != "OPENBOT_RUN_URL=http://controller/execute OPENBOT_RUN_TOKEN=one" {
		t.Fatal("unexpected private task environment")
	}
	boot.FileToken = "two"
	if got := strings.Join(boot.execEnv(), " "); !strings.HasSuffix(got, " OPENBOT_GROUP_FILE_TOKEN=two") {
		t.Fatal("missing group file credential")
	}
}

func TestBotContainerExclusiveUse(t *testing.T) {
	d := &DockerRuntime{}
	ctx := context.Background()
	release, err := d.acquireBot(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	other, err := d.acquireBot(ctx, "b")
	if err != nil {
		t.Fatal(err)
	}
	other()
	wait, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := d.acquireBot(wait, "a"); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled task acquired container")
	}
	release()
	next, err := d.acquireBot(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	next()
}

func TestBotSessionContinuity(t *testing.T) {
	now := time.Now()
	private := containerSession("", "", "first")
	group := containerSession("team", "", "first")
	routine := containerSession("", "timer", "first")
	for _, tc := range []struct {
		previous, next string
		resume         bool
	}{
		{private, containerSession("", "", "second"), true},
		{group, containerSession("team", "", "second"), true},
		{private, group, false},
		{group, containerSession("other", "", "second"), false},
		{private, routine, false},
		{routine, containerSession("", "timer", "second"), false},
		{group, containerSession("team", "timer", "second"), false},
	} {
		p := pausedBot{containerID: "id", session: tc.previous, since: now}
		if p.matches("id", tc.next, now.Add(time.Minute)) != tc.resume {
			t.Errorf("unexpected reuse for %q -> %q", tc.previous, tc.next)
		}
		if p.matches("replacement", tc.next, now) || p.matches("id", tc.next, now.Add(botIdleTimeout)) {
			t.Fatal("reused a replaced or expired container")
		}
	}
}

func TestPausedBotLifecycle(t *testing.T) {
	var calls []string
	docker, err := client.New(client.WithHost("http://docker.invalid"), client.WithAPIVersion("1.45"), client.WithHTTPClient(&http.Client{
		Transport: diagnosticTransport(func(r *http.Request) (*http.Response, error) {
			_, path, ok := strings.Cut(r.URL.Path, "/containers/")
			if !ok || r.Method != http.MethodPost {
				t.Fatalf("unexpected request: %v", r.URL)
			}
			calls = append(calls, path)
			status := http.StatusNoContent
			if path == "broken/unpause" {
				status = http.StatusConflict
			}
			return &http.Response{StatusCode: status, Header: http.Header{}, Body: http.NoBody, Request: r}, nil
		}),
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer docker.Close()
	d := &DockerRuntime{Client: docker}
	ctx := context.Background()
	if err := d.pauseBot(ctx, "a", "old", "private"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	d.paused.Store("b", pausedBot{containerID: "new", since: now.Add(time.Second)})
	release, err := d.acquireBot(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.reapPaused(ctx, now, 1); err != nil {
		t.Fatal(err)
	}
	release()
	if err := d.reapPaused(ctx, now, 1); err != nil {
		t.Fatal(err)
	}
	if err := d.reapPaused(ctx, now.Add(time.Second+botIdleTimeout), 1); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"ok", "broken"} {
		if err := d.startBot(ctx, preparedBot{id: id, resume: true}); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(calls, " "); got != "old/pause old/stop new/stop ok/unpause broken/unpause broken/stop broken/start" {
		t.Fatalf("unexpected lifecycle: %s", got)
	}
}

func TestBotContainerRecoveryStopsWithoutRemoval(t *testing.T) {
	var stopped int
	docker, err := client.New(client.WithHost("http://docker.invalid"), client.WithAPIVersion("1.45"), client.WithHTTPClient(&http.Client{
		Transport: diagnosticTransport(func(r *http.Request) (*http.Response, error) {
			body := ""
			status := http.StatusNoContent
			switch {
			case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/containers/json"):
				status = 200
				body = `[{"Id":"id","Names":["/openbot-bot-a"]},{"Id":"other","Names":["/other-project"]}]`
			case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/containers/id/stop"):
				stopped++
			default:
				t.Errorf("unexpected docker request %s %s", r.Method, r.URL.Path)
			}
			return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}),
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer docker.Close()
	runtime := &DockerRuntime{Client: docker}
	if err := runtime.Recover(context.Background()); err != nil || stopped != 1 {
		t.Fatalf("stop count=%d: %v", stopped, err)
	}
}

func TestStableBotContainerName(t *testing.T) {
	rt := &DockerRuntime{}
	bot := models.Bot{ID: "bot-id"}
	if got := rt.containerName(bot); got != "openbot-bot-bot-id" {
		t.Fatalf("unexpected container name: %s", got)
	}
}
