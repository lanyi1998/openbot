package bots

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"project/internal/models"
	"project/internal/skills"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
	"gorm.io/gorm"
)

type Bootstrap struct {
	URL   string `json:"url"`
	Token string `json:"token"`
}

type Runtime interface {
	Run(context.Context, models.Bot, Bootstrap) error
	Delete(context.Context, models.Bot) error
	Recover(context.Context) error
}

type DockerRuntime struct {
	Client           *client.Client
	DB               *gorm.DB
	ControlContainer string
	HostMode         bool
	Image            string
	Namespace        string
	Port             int
	MemoryMB         int
	ImageBuildRoot   string
	imageBuilder     runtimeImageBuilder
	provision        sync.Mutex
	imageMu          sync.RWMutex
	imageStatus      RuntimeCheck
	imageMaintenance sync.Mutex
	pendingUpgrades  map[string]models.Bot
	obsoleteImages   map[string]bool
}

var ErrCleanupPending = errors.New("container cleanup is pending")

const managedLabel = "com.openbot.managed"
const ownerLabel = "com.openbot.owner"

func owner(bot models.Bot) string { return strconv.FormatUint(bot.UserID, 10) }
func (d *DockerRuntime) namespace() string {
	if d.Namespace != "" {
		return d.Namespace
	}
	return "openbot"
}
func (d *DockerRuntime) containerName(bot models.Bot) string { return d.namespace() + "-bot-" + bot.ID }

func (d *DockerRuntime) runtimeContainerName(ctx context.Context, bot models.Bot) string {
	name := d.containerName(bot)
	if key := runtimeKeyFrom(ctx); key != "" {
		return name + "-" + key
	}
	return name
}

func (d *DockerRuntime) removeContainer(ctx context.Context, name string) error {
	_, err := d.Client.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true})
	if errdefs.IsNotFound(err) {
		return nil
	}
	return err
}

func (d *DockerRuntime) removeBotContainers(ctx context.Context, bot models.Bot) error {
	result, err := d.Client.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: client.Filters{}.Add("label", managedLabel+"=true")})
	if err != nil {
		return operationError("Docker container", "List Bot containers", err)
	}
	base := d.containerName(bot)
	for _, item := range result.Items {
		for _, raw := range item.Names {
			name := strings.TrimPrefix(raw, "/")
			if name == base || strings.HasPrefix(name, base+"-") {
				if err := d.removeContainer(ctx, item.ID); err != nil {
					return operationError("Docker container", "Remove Bot container", err)
				}
				break
			}
		}
	}
	return nil
}
func (d *DockerRuntime) networkName(bot models.Bot) string {
	return d.namespace() + "-user-" + owner(bot)
}
func labels(expected string) map[string]string {
	return map[string]string{managedLabel: "true", ownerLabel: expected}
}
func verifyLabels(actual map[string]string, expected string) error {
	if actual[managedLabel] != "true" || actual[ownerLabel] != expected {
		return stageError("Docker resource authorization", "Docker resource has unexpected ownership labels", nil)
	}
	return nil
}

func (d *DockerRuntime) groupsForBot(bot models.Bot) ([]string, error) {
	if d.DB == nil {
		return nil, nil
	}
	var ids []string
	if err := d.DB.Table("group_members AS gm").
		Joins("JOIN group_chats AS gc ON gc.id = gm.group_id").
		Where("gm.bot_id = ? AND gc.user_id = ?", bot.ID, bot.UserID).
		Order("gm.group_id").Pluck("gm.group_id", &ids).Error; err != nil {
		return nil, err
	}
	result := make([]string, 0, len(ids))
	for _, id := range ids {
		if validGroupID(id) {
			result = append(result, id)
		}
	}
	return result, nil
}

func (d *DockerRuntime) inspectContainer(ctx context.Context, bot models.Bot) (bool, error) {
	result, err := d.Client.ContainerInspect(ctx, d.runtimeContainerName(ctx, bot), client.ContainerInspectOptions{})
	if errdefs.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if result.Container.Config == nil {
		return false, errors.New("invalid container configuration")
	}
	return true, verifyLabels(result.Container.Config.Labels, owner(bot))
}

const controlHostAlias = "openbot-control"

func (d *DockerRuntime) hostStorageSources() (string, string, error) {
	data, err := filepath.Abs("data")
	if err != nil {
		return "", "", err
	}
	shared, err := filepath.Abs(skills.SharedDir())
	if err != nil {
		return "", "", err
	}
	for _, dir := range []string{data, shared, filepath.Join(data, "files")} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return "", "", err
		}
	}
	return data, shared, nil
}

func (d *DockerRuntime) storageSources(control client.ContainerInspectResult) (string, string, error) {
	if d.HostMode {
		return d.hostStorageSources()
	}
	return controlStorageSources(control.Container.Mounts)
}

func (d *DockerRuntime) runtimeImageCheck(ctx context.Context) RuntimeCheck {
	if d.ImageBuildRoot != "" {
		return d.runtimeImageStatus()
	}
	_, imageErr := d.checkImage(ctx)
	check := RuntimeCheck{Name: "Runtime image", Ready: imageErr == nil, Detail: d.Image}
	if imageErr != nil {
		check.Detail = describeFailure(check.Name, imageErr).Detail
	}
	return check
}

func (d *DockerRuntime) checkControl(ctx context.Context) (client.ContainerInspectResult, error) {
	if d.Client == nil || d.ControlContainer == "" {
		return client.ContainerInspectResult{}, stageError("Docker control container", "Docker client or control container is not configured", nil)
	}
	control, err := d.Client.ContainerInspect(ctx, d.ControlContainer, client.ContainerInspectOptions{})
	// The default name is used by standalone Docker installations. A swarm task
	// has a generated name, but its default hostname is its container ID.
	if errdefs.IsNotFound(err) && d.ControlContainer == "openbot-control" {
		if hostname, hostnameErr := os.Hostname(); hostnameErr == nil && (len(hostname) == 12 || len(hostname) == 64) {
			if _, decodeErr := hex.DecodeString(hostname); decodeErr == nil {
				if self, selfErr := d.Client.ContainerInspect(ctx, hostname, client.ContainerInspectOptions{}); selfErr == nil && strings.HasPrefix(self.Container.ID, hostname) {
					control, err = self, nil
				}
			}
		}
	}
	if errdefs.IsNotFound(err) {
		return control, stageError("Docker control container", fmt.Sprintf("Control container %q was not found", d.ControlContainer), err)
	}
	if err != nil {
		return control, operationError("Docker control container", "Inspect control container", err)
	}
	if control.Container.State == nil || !control.Container.State.Running || control.Container.NetworkSettings == nil {
		return control, stageError("Docker control container", fmt.Sprintf("Control container %q is not running or has no network", d.ControlContainer), nil)
	}
	return control, nil
}

func (d *DockerRuntime) checkImage(ctx context.Context) (client.ImageInspectResult, error) {
	if d.Client == nil || d.Image == "" {
		return client.ImageInspectResult{}, stageError("Docker runtime image", "Docker client or runtime image is not configured", nil)
	}
	image, err := d.Client.ImageInspect(ctx, d.Image)
	if errdefs.IsNotFound(err) {
		return image, stageError("Docker runtime image", fmt.Sprintf("Runtime image %q was not found", d.Image), err)
	}
	if err != nil {
		return image, operationError("Docker runtime image", "Inspect runtime image", err)
	}
	return image, nil
}

func (d *DockerRuntime) Checks(ctx context.Context) []RuntimeCheck {
	imageCheck := d.runtimeImageCheck(ctx)
	if d.HostMode {
		_, _, storageErr := d.hostStorageSources()
		storageCheck := RuntimeCheck{Name: "Host runtime", Ready: storageErr == nil, Detail: "Local data and shared skills directories are ready"}
		if storageErr != nil {
			storageCheck.Detail = "Unable to prepare local data or shared skills directories"
		}
		return []RuntimeCheck{storageCheck, imageCheck}
	}
	control, controlErr := d.checkControl(ctx)
	if controlErr == nil {
		_, _, controlErr = d.storageSources(control)
	}
	checks := []RuntimeCheck{
		{Name: "Control container", Ready: controlErr == nil, Detail: d.ControlContainer},
		imageCheck,
	}
	if controlErr != nil {
		checks[0].Detail = describeFailure(checks[0].Name, controlErr).Detail
	}
	if controlErr == nil && control.Container.Name != "" {
		checks[0].Detail = strings.TrimPrefix(control.Container.Name, "/")
	}
	return checks
}

func (d *DockerRuntime) ensureNetwork(ctx context.Context, bot models.Bot, control client.ContainerInspectResult) (string, error) {
	name := d.networkName(bot)
	result, err := d.Client.NetworkInspect(ctx, name, client.NetworkInspectOptions{})
	if errdefs.IsNotFound(err) {
		if _, err := d.Client.NetworkCreate(ctx, name, client.NetworkCreateOptions{Driver: "bridge", Labels: labels(owner(bot))}); err != nil {
			return "", err
		}
		result, err = d.Client.NetworkInspect(ctx, name, client.NetworkInspectOptions{})
	}
	if err != nil {
		return "", err
	}
	if err := verifyLabels(result.Network.Labels, owner(bot)); err != nil {
		return "", err
	}
	if !d.HostMode {
		if _, ok := control.Container.NetworkSettings.Networks[name]; !ok {
			if _, err := d.Client.NetworkConnect(ctx, result.Network.ID, client.NetworkConnectOptions{Container: control.Container.ID, EndpointConfig: &network.EndpointSettings{Aliases: []string{controlHostAlias}}}); err != nil {
				return "", err
			}
		}
	}
	return name, nil
}

func (d *DockerRuntime) prepare(ctx context.Context, bot models.Bot) error {
	return d.prepareForImage(ctx, bot, "")
}

func (d *DockerRuntime) prepareForImage(ctx context.Context, bot models.Bot, expectedImage string) error {
	// Host workspaces and Docker networks are shared by a user's Bots.
	d.provision.Lock()
	defer d.provision.Unlock()
	storage, err := storageForBot(bot)
	if err != nil {
		return operationError("Docker bind mount", "Resolve Bot storage paths", err)
	}
	var control client.ContainerInspectResult
	if !d.HostMode {
		control, err = d.checkControl(ctx)
		if err != nil {
			return err
		}
	}
	image, err := d.checkImage(ctx)
	if err != nil {
		return err
	}
	if expectedImage != "" && image.ID != expectedImage {
		return stageError("Docker runtime image upgrade", "Runtime image changed during container upgrade", ErrConflict)
	}
	dataSource, sharedSkillsSource, err := d.storageSources(control)
	if err != nil {
		return operationError("Docker bind mount", "Resolve host storage paths", err)
	}
	groups, err := d.groupsForBot(bot)
	if err != nil {
		return operationError("Docker bind mount", "Load Bot groups", err)
	}
	mounts := storage.mounts(dataSource, sharedSkillsSource, groups...)
	dataRoot := controlDataPath
	if d.HostMode {
		dataRoot = dataSource
	}
	root, err := os.OpenRoot(dataRoot)
	if err != nil {
		return operationError("Docker bind mount", "Open control data directory", err)
	}
	defer root.Close()
	exists, err := d.inspectContainer(ctx, bot)
	if err != nil {
		return operationError("Docker container", "Inspect Bot container", err)
	}
	memory := int64(d.MemoryMB) << 20
	if memory <= 0 {
		memory = 512 << 20
	}
	pids := int64(512)
	var actual client.ContainerInspectResult
	if exists {
		actual, err = d.Client.ContainerInspect(ctx, d.containerName(bot), client.ContainerInspectOptions{})
		if err != nil {
			return operationError("Docker container", "Inspect existing Bot container", err)
		}
		if actual.Container.State != nil && actual.Container.State.Running {
			return stageError("Docker container cleanup", "Previous Bot container is still running", ErrCleanupPending)
		}
	}
	var prepareErr error
	if d.HostMode {
		prepareErr = storage.prepareHost(root, groups...)
	} else {
		prepareErr = storage.prepare(root, botUID, botGID, groups...)
	}
	if prepareErr != nil {
		return operationError("Docker bind mount", "Prepare Bot directories", prepareErr)
	}
	netName, err := d.ensureNetwork(ctx, bot, control)
	if err != nil {
		return operationError("Docker network", "Prepare Bot network", err)
	}
	var extraHosts []string
	if d.HostMode {
		extraHosts = []string{controlHostAlias + ":host-gateway"}
	}
	if exists {
		if actual.Container.Image == image.ID && actual.Container.HostConfig != nil && actual.Container.HostConfig.Memory == memory && actual.Container.HostConfig.PidsLimit != nil && *actual.Container.HostConfig.PidsLimit == pids && sameMounts(actual.Container.Mounts, mounts) && (!d.HostMode || slices.Contains(actual.Container.HostConfig.ExtraHosts, extraHosts[0])) {
			return nil
		}
		// Recreate when the image, resource limits or mount paths change.
		if err := d.removeContainer(ctx, d.runtimeContainerName(ctx, bot)); err != nil {
			return operationError("Docker container", "Replace existing Bot container", err)
		}
	}
	tmpfs := "rw,nosuid,nodev,size=64m"
	if memory >= 1024<<20 {
		tmpfs = "rw,nosuid,nodev,size=256m"
	}
	_, err = d.Client.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name:   d.runtimeContainerName(ctx, bot),
		Config: &container.Config{Image: image.ID, Cmd: []string{"--idle"}, User: fmt.Sprintf("%d:%d", botUID, botGID), Labels: labels(owner(bot))},
		HostConfig: &container.HostConfig{
			NetworkMode: container.NetworkMode(netName), ReadonlyRootfs: true,
			CapDrop: []string{"ALL"}, SecurityOpt: []string{"no-new-privileges"},
			Mounts: mounts, ExtraHosts: extraHosts, Tmpfs: map[string]string{"/tmp": tmpfs}, ShmSize: 128 << 20,
			Resources: container.Resources{Memory: memory, NanoCPUs: 1_000_000_000, PidsLimit: &pids},
		},
		NetworkingConfig: &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{netName: {}}},
	})
	if err != nil {
		return operationError("Docker container", "Create Bot container", err)
	}
	return nil
}

func (d *DockerRuntime) stop(ctx context.Context, name string) error {
	timeout := 2
	_, err := d.Client.ContainerStop(ctx, name, client.ContainerStopOptions{Timeout: &timeout})
	if errdefs.IsNotFound(err) {
		return nil
	}
	return err
}

func (d *DockerRuntime) Run(ctx context.Context, bot models.Bot, boot Bootstrap) (err error) {
	if err = d.prepare(ctx, bot); err != nil {
		return err
	}
	name := d.runtimeContainerName(ctx, bot)
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		stopErr := d.stop(cleanup, name)
		if stopErr != nil {
			stopErr = d.stop(cleanup, name)
		}
		removeErr := d.removeContainer(cleanup, name)
		if removeErr != nil {
			removeErr = d.removeContainer(cleanup, name)
		}
		if removeErr != nil {
			err = errors.Join(err, ErrCleanupPending, operationError("Docker container cleanup", "Remove Bot container", removeErr))
		}
		_ = stopErr
	}()
	if _, err := d.Client.ContainerStart(ctx, name, client.ContainerStartOptions{}); err != nil {
		return operationError("Docker container start", "Start Bot container", err)
	}
	boot.URL = fmt.Sprintf("http://%s:%d%s", controlHostAlias, d.Port, boot.URL)
	return d.execRuntime(ctx, name, []string{"/usr/local/bin/openbot-runtime"}, boot, io.Discard)
}

func (d *DockerRuntime) execRuntime(ctx context.Context, name string, command []string, input any, stdout io.Writer) error {
	data, err := json.Marshal(input)
	if err != nil {
		return operationError("Runtime execution", "Encode runtime request", err)
	}
	return d.execRuntimeStream(ctx, name, command, bytes.NewReader(append(data, '\n')), stdout)
}

type runtimeErrorOutput struct{ bytes.Buffer }

func (w *runtimeErrorOutput) Write(p []byte) (int, error) {
	if remaining := 1024 - w.Len(); remaining > 0 {
		_, _ = w.Buffer.Write(p[:min(remaining, len(p))])
	}
	return len(p), nil
}

func runtimeExitDetail(code int, stderr string) string {
	for _, message := range []string{"invalid run bootstrap", "invalid run endpoint", "run request timed out", "run request failed", "run was not completed"} {
		if strings.Contains(stderr, message) {
			return fmt.Sprintf("Runtime exited with code %d: %s", code, message)
		}
	}
	if _, suffix, ok := strings.Cut(stderr, "control service returned HTTP "); ok {
		if fields := strings.Fields(suffix); len(fields) > 0 {
			if status, err := strconv.Atoi(fields[0]); err == nil && status >= 100 && status <= 599 {
				return fmt.Sprintf("Runtime exited with code %d: control service returned HTTP %d", code, status)
			}
		}
	}
	trimmed := strings.TrimSpace(stderr)
	if trimmed != "" {
		if len(trimmed) > 300 {
			trimmed = trimmed[:300] + "…"
		}
		return fmt.Sprintf("Runtime process exited with code %d: %s", code, trimmed)
	}
	return fmt.Sprintf("Runtime process exited with code %d", code)
}

func (d *DockerRuntime) execRuntimeStream(ctx context.Context, name string, command []string, input io.Reader, stdout io.Writer) error {
	process, err := d.Client.ExecCreate(ctx, name, client.ExecCreateOptions{Cmd: command, AttachStdin: true, AttachStdout: true, AttachStderr: true})
	if err != nil {
		return operationError("Runtime execution", "Create container execution process", err)
	}
	stream, err := d.Client.ExecAttach(ctx, process.ID, client.ExecAttachOptions{})
	if err != nil {
		return operationError("Runtime execution", "Attach to container execution process", err)
	}
	defer stream.Close()
	cancelStream := context.AfterFunc(ctx, stream.Close)
	defer cancelStream()
	if _, err := io.Copy(stream.Conn, input); err != nil {
		return operationError("Runtime execution", "Send runtime request", err)
	}
	if err := stream.CloseWrite(); err != nil {
		return operationError("Runtime execution", "Close runtime request stream", err)
	}
	var stderr runtimeErrorOutput
	if _, err := stdcopy.StdCopy(stdout, &stderr, stream.Reader); err != nil {
		return operationError("Runtime execution", "Read runtime response", err)
	}
	result, err := d.Client.ExecInspect(ctx, process.ID, client.ExecInspectOptions{})
	if err != nil {
		return operationError("Runtime execution", "Inspect runtime process", err)
	}
	if result.Running {
		return stageError("Runtime execution", "Runtime process remained running after the execution stream closed", nil)
	}
	if result.ExitCode != 0 {
		return stageError("Runtime execution", runtimeExitDetail(result.ExitCode, stderr.String()), nil)
	}
	return nil
}

func (d *DockerRuntime) ReadSkill(ctx context.Context, bot models.Bot, scope, name, path string) (string, error) {
	exists, err := d.inspectContainer(ctx, bot)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", errors.New("Bot container unavailable")
	}
	var output bytes.Buffer
	request := map[string]string{"scope": scope, "name": name, "path": path}
	err = d.execRuntime(ctx, d.runtimeContainerName(ctx, bot), []string{"/usr/local/bin/openbot-runtime", "--read-skill"}, request, &output)
	return output.String(), err
}

func (d *DockerRuntime) SaveSkill(ctx context.Context, bot models.Bot, name, content string) error {
	exists, err := d.inspectContainer(ctx, bot)
	if err != nil {
		return err
	}
	if !exists {
		return errors.New("Bot container unavailable")
	}
	request := map[string]string{"name": name, "content": content}
	return d.execRuntime(ctx, d.runtimeContainerName(ctx, bot), []string{"/usr/local/bin/openbot-runtime", "--save-skill"}, request, io.Discard)
}

func (d *DockerRuntime) RunningBotCount(ctx context.Context) (int, error) {
	result, err := d.Client.ContainerList(ctx, client.ContainerListOptions{Filters: client.Filters{}.Add("label", managedLabel+"=true").Add("status", "running")})
	if err != nil {
		return 0, operationError("Docker container", "List running Bot containers", err)
	}
	prefix := d.namespace() + "-bot-"
	count := 0
	for _, item := range result.Items {
		for _, raw := range item.Names {
			if strings.HasPrefix(strings.TrimPrefix(raw, "/"), prefix) {
				count++
				break
			}
		}
	}
	return count, nil
}

func (d *DockerRuntime) Delete(ctx context.Context, bot models.Bot) error {
	// A Bot scheduled for deletion must not be recreated by an image retry.
	d.imageMaintenance.Lock()
	delete(d.pendingUpgrades, bot.ID)
	d.imageMaintenance.Unlock()
	storage, err := storageForBot(bot)
	if err != nil {
		return err
	}
	control, err := d.checkControl(ctx)
	if err != nil {
		return err
	}
	if _, err := bindSource(control.Container.Mounts, controlDataPath, true); err != nil {
		return err
	}
	root, err := os.OpenRoot(controlDataPath)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := d.removeBotContainers(ctx, bot); err != nil {
		return err
	}
	return storage.remove(root)
}

func (d *DockerRuntime) Recover(ctx context.Context) error {
	result, err := d.Client.ContainerList(ctx, client.ContainerListOptions{Filters: client.Filters{}.Add("label", managedLabel+"=true")})
	if err != nil {
		return operationError("Docker recovery", "List managed containers", err)
	}
	for _, item := range result.Items {
		if len(item.Names) == 0 || !strings.HasPrefix(strings.TrimPrefix(item.Names[0], "/"), d.namespace()+"-bot-") {
			continue
		}
		if err := d.stop(ctx, item.ID); err != nil {
			return operationError("Docker recovery", "Stop residual Bot container", err)
		}
		if err := d.removeContainer(ctx, item.ID); err != nil {
			return operationError("Docker recovery", "Remove residual Bot container", err)
		}
	}
	return nil
}
