package bots

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"project/internal/models"

	"github.com/google/uuid"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

func imageBuildFixture(t *testing.T, version string) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range runtimeBuildPaths {
		file := filepath.Join(root, name)
		if filepath.Ext(name) == "" && name != "Dockerfile.bot" {
			file = filepath.Join(file, "fixture.go")
		}
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		content := "fixture"
		if name == "Dockerfile.bot" {
			content = runtimeVersionArg + version + "\nFROM scratch\n"
		}
		if err := os.WriteFile(file, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "configs"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "configs/prod.yaml"), []byte("excluded"), 0644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestRuntimeDockerfileVersionAndBuildContext(t *testing.T) {
	root, err := os.OpenRoot(imageBuildFixture(t, "1.10.0"))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	version, err := dockerfileRuntimeVersion(root)
	older, _ := parseRuntimeVersion("1.9.0")
	if err != nil || version.String() != "1.10.0" || version.compare(older) <= 0 {
		t.Fatalf("unexpected version %v, %v", version, err)
	}
	if _, err := parseRuntimeVersion("1.01.0"); err == nil {
		t.Fatal("noncanonical version accepted")
	}
	archive, err := runtimeBuildContext(root)
	if err != nil {
		t.Fatal(err)
	}
	reader := tar.NewReader(archive)
	var dockerfile, sources bool
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Name == "configs/prod.yaml" {
			t.Fatal("non-runtime configuration was included in the build")
		}
		dockerfile = dockerfile || header.Name == "Dockerfile.bot"
		sources = sources || header.Name == "cmd/bot-runtime/fixture.go"
	}
	if !dockerfile || !sources {
		t.Fatal("required Docker build inputs are missing")
	}
}

func TestBuildWithDockerCLIUsesBuildxSession(t *testing.T) {
	dir := t.TempDir()
	argsPath, contextPath := filepath.Join(dir, "args"), filepath.Join(dir, "context")
	script := `#!/bin/sh
printf '%s\n' "$@" > "$OPENBOT_TEST_BUILD_ARGS"
cat > "$OPENBOT_TEST_BUILD_CONTEXT"
if [ "$OPENBOT_TEST_BUILD_FAIL" = "1" ]; then
  printf 'build progress\nERROR: fixture registry resolution failure\n' >&2
  exit 1
fi
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("OPENBOT_TEST_BUILD_ARGS", argsPath)
	t.Setenv("OPENBOT_TEST_BUILD_CONTEXT", contextPath)
	const host = "unix:///var/run/docker.sock"
	const image = "openbot-runtime:local"
	const tag = image + "-1.0.0"
	if err := buildWithDockerCLI(context.Background(), host, tag, image, strings.NewReader("fixture context")); err != nil {
		t.Fatal(err)
	}
	args, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"--host", host, "buildx", "build", "--builder", "default", "--load", "--pull", "--progress", "plain", "--file", "Dockerfile.bot", "--tag", tag, "--label", runtimeImageLabel + "=" + image, "-"}
	if !slices.Equal(strings.Split(strings.TrimSpace(string(args)), "\n"), expected) {
		t.Fatalf("unexpected docker arguments: %s", args)
	}
	data, err := os.ReadFile(contextPath)
	if err != nil || string(data) != "fixture context" {
		t.Fatalf("build context was not sent unchanged: %q, %v", data, err)
	}
	t.Setenv("OPENBOT_TEST_BUILD_FAIL", "1")
	err = buildWithDockerCLI(context.Background(), host, tag, image, strings.NewReader("fixture context"))
	if err == nil || !strings.Contains(err.Error(), "fixture registry resolution failure") {
		t.Fatalf("build failure was not reported: %v", err)
	}
}

func TestBuildOutputKeepsFinalError(t *testing.T) {
	var output buildOutputTail
	_, _ = output.Write([]byte(strings.Repeat("build progress\n", 2000)))
	_, _ = output.Write([]byte("ERROR: registry metadata resolution failed\n"))
	if len(output.String()) > 8192 || buildFailureDetail(output.String()) != "ERROR: registry metadata resolution failed" {
		t.Fatalf("build output lost the final error or exceeded its bound")
	}
}

type imageFixture struct {
	id      string
	version string
	scope   string
}

type imageDockerFixture struct {
	images     map[string]imageFixture
	tags       map[string]string
	builds     int
	failed     bool
	containers []container.Summary
	mutations  []string
}

func (f *imageDockerFixture) build(_ context.Context, host, tag, image string, archive io.Reader) error {
	if host != "http://docker.invalid" || image != "openbot-runtime:local" {
		return fmt.Errorf("unexpected build target: %s %s", host, image)
	}
	if _, err := io.Copy(io.Discard, archive); err != nil {
		return err
	}
	f.builds++
	f.mutations = append(f.mutations, "build")
	if f.failed {
		return stageError("Docker runtime image build", "fixture build failed", nil)
	}
	version := strings.TrimPrefix(tag, "openbot-runtime:local-")
	id := fmt.Sprintf("sha256:%064x", f.builds+1)
	f.images[id] = imageFixture{id: id, version: version, scope: image}
	f.tags[tag] = id
	return nil
}

func (f *imageDockerFixture) tagsFor(id string) []string {
	var tags []string
	for tag, image := range f.tags {
		if image == id {
			tags = append(tags, tag)
		}
	}
	return tags
}

func (f *imageDockerFixture) client(t *testing.T) *client.Client {
	t.Helper()
	docker, err := client.New(client.WithHost("http://docker.invalid"), client.WithAPIVersion("1.45"), client.WithHTTPClient(&http.Client{
		Transport: diagnosticTransport(func(r *http.Request) (*http.Response, error) {
			respond := func(status int, value any) (*http.Response, error) {
				data, err := json.Marshal(value)
				if err != nil {
					return nil, err
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(string(data))), Request: r}, nil
			}
			requestPath := strings.TrimPrefix(r.URL.Path, "/v1.45")
			if r.Method == http.MethodGet && requestPath == "/images/json" {
				var images []map[string]any
				for id, item := range f.images {
					images = append(images, map[string]any{"Id": id, "Labels": map[string]string{runtimeVersionLabel: item.version, runtimeImageLabel: item.scope}})
				}
				return respond(http.StatusOK, images)
			}
			if r.Method == http.MethodGet && strings.HasPrefix(requestPath, "/images/") && strings.HasSuffix(requestPath, "/json") {
				key := strings.TrimSuffix(strings.TrimPrefix(requestPath, "/images/"), "/json")
				id := key
				if tagged, ok := f.tags[key]; ok {
					id = tagged
				}
				item, ok := f.images[id]
				if !ok {
					return respond(http.StatusNotFound, map[string]string{"message": "image missing"})
				}
				return respond(http.StatusOK, map[string]any{"Id": item.id, "RepoTags": f.tagsFor(item.id), "Config": map[string]any{"Labels": map[string]string{runtimeVersionLabel: item.version, runtimeImageLabel: item.scope}}})
			}
			if r.Method == http.MethodPost && strings.HasSuffix(requestPath, "/tag") {
				id := strings.TrimSuffix(strings.TrimPrefix(requestPath, "/images/"), "/tag")
				f.tags["openbot-runtime:local"] = id
				f.mutations = append(f.mutations, "activate")
				return respond(http.StatusCreated, map[string]string{})
			}
			if r.Method == http.MethodGet && requestPath == "/containers/json" {
				return respond(http.StatusOK, f.containers)
			}
			if r.Method == http.MethodDelete && strings.HasPrefix(requestPath, "/images/") {
				key := strings.TrimPrefix(requestPath, "/images/")
				id := key
				if tagged, ok := f.tags[key]; ok {
					id = tagged
					delete(f.tags, key)
				}
				if len(f.tagsFor(id)) == 0 {
					delete(f.images, id)
				}
				f.mutations = append(f.mutations, "remove")
				return respond(http.StatusOK, []any{})
			}
			t.Fatalf("unexpected Docker request: %s %s", r.Method, requestPath)
			return nil, nil
		}),
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = docker.Close() })
	return docker
}

func TestRuntimeImageBuildUpgradeAndNoDowngrade(t *testing.T) {
	f := &imageDockerFixture{images: map[string]imageFixture{}, tags: map[string]string{}}
	runtime := &DockerRuntime{Client: f.client(t), Image: "openbot-runtime:local", ImageBuildRoot: imageBuildFixture(t, "1.9.0"), imageBuilder: f.build}
	ctx := context.Background()
	if err := runtime.EnsureRuntimeImage(ctx); err != nil {
		t.Fatal(err)
	}
	first := f.tags[runtime.Image]
	if f.builds != 1 || first == "" || !runtime.runtimeImageStatus().Ready {
		t.Fatalf("runtime was not built: %+v", runtime.runtimeImageStatus())
	}
	if err := runtime.EnsureRuntimeImage(ctx); err != nil || f.builds != 1 {
		t.Fatalf("same version rebuilt: %v", err)
	}
	runtime.ImageBuildRoot = imageBuildFixture(t, "1.10.0")
	f.failed = true
	if err := runtime.EnsureRuntimeImage(ctx); err == nil || !strings.Contains(runtime.runtimeImageStatus().Detail, "fixture build failed") {
		t.Fatalf("build failure wasn't reported: %+v", runtime.runtimeImageStatus())
	}
	if f.tags[runtime.Image] != first || len(f.images) != 1 {
		t.Fatal("build failure changed the installed image")
	}
	f.failed = false
	if err := runtime.EnsureRuntimeImage(ctx); err != nil {
		t.Fatal(err)
	}
	if f.tags[runtime.Image] == first || len(f.images) != 1 || f.builds != 3 {
		t.Fatalf("runtime upgrade or cleanup failed: %+v", f)
	}
	if got := strings.Join(f.mutations, ","); got != "build,activate,build,build,activate,remove" {
		t.Fatalf("unexpected build/activation/cleanup order: %s", got)
	}
	runtime.ImageBuildRoot = imageBuildFixture(t, "1.0.0")
	if err := runtime.EnsureRuntimeImage(ctx); err != nil || f.builds != 3 || !strings.Contains(runtime.runtimeImageStatus().Detail, "1.10.0") {
		t.Fatalf("runtime was downgraded: %v, %+v", err, runtime.runtimeImageStatus())
	}
}

func TestRuntimeImageDoesNotRemoveRunningContainerImage(t *testing.T) {
	f := &imageDockerFixture{images: map[string]imageFixture{}, tags: map[string]string{}}
	runtime := &DockerRuntime{Client: f.client(t), Image: "openbot-runtime:local", ImageBuildRoot: imageBuildFixture(t, "1.0.0"), imageBuilder: f.build}
	if err := runtime.EnsureRuntimeImage(context.Background()); err != nil {
		t.Fatal(err)
	}
	old := f.tags[runtime.Image]
	f.containers = []container.Summary{{Names: []string{"/openbot-bot-" + uuid.NewString()}, ImageID: old, State: container.StateRunning, Labels: labels("42")}}
	runtime.ImageBuildRoot = imageBuildFixture(t, "2.0.0")
	if err := runtime.EnsureRuntimeImage(context.Background()); !errors.Is(err, ErrCleanupPending) {
		t.Fatalf("running container was not protected: %v", err)
	}
	if _, exists := f.images[old]; !exists {
		t.Fatal("old image was removed before its Bot stopped")
	}
	// A separately tagged newer image must not be replaced by an older version.
	f.containers[0].State = container.StateExited
	newer := f.images[old]
	newer.version, newer.scope = "3.0.0", ""
	f.images[old] = newer
	if err := runtime.EnsureRuntimeImage(context.Background()); !errors.Is(err, ErrConflict) {
		t.Fatalf("newer Bot image was not protected: %v", err)
	}
}

type imageWaitingRuntime struct {
	testRuntime
	started chan struct{}
	release chan struct{}
}

func (r *imageWaitingRuntime) EnsureRuntimeImage(ctx context.Context) error {
	close(r.started)
	select {
	case <-r.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestSchedulerKeepsRunsQueuedUntilImageReady(t *testing.T) {
	store := testStore(t)
	user := models.User{Username: "runtime-builder", Email: "runtime-builder@example.invalid"}
	if err := store.DB.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	bot, err := store.Create(user.ID, BotForm{Name: "Builder"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.Enqueue(user.ID, bot.ID, "Hello")
	if err != nil {
		t.Fatal(err)
	}
	runtime := &imageWaitingRuntime{testRuntime: testRuntime{replayRejected: make(chan bool, 1)}, started: make(chan struct{}), release: make(chan struct{})}
	scheduler := NewScheduler(store, &testModel{}, runtime, 1)
	runtime.scheduler = scheduler
	scheduler.Start()
	defer scheduler.Close()
	select {
	case <-runtime.started:
	case <-time.After(5 * time.Second):
		t.Fatal("image preparation did not start")
	}
	if saved, err := store.Run(user.ID, bot.ID, run.ID); err != nil || saved.Status != Queued {
		t.Fatalf("queued Run was dispatched during image build: %+v %v", saved, err)
	}
	close(runtime.release)
	select {
	case <-runtime.replayRejected:
	case <-time.After(5 * time.Second):
		t.Fatal("queued Run was not dispatched after build")
	}
}
