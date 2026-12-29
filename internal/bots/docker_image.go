package bots

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"project/internal/models"

	"github.com/containerd/errdefs"
	"github.com/distribution/reference"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

const (
	runtimeVersionLabel = "org.opencontainers.image.version"
	runtimeImageLabel   = "com.openbot.runtime.image"
	runtimeVersionArg   = "ARG OPENBOT_RUNTIME_VERSION="
	imageBuildTimeout   = 45 * time.Minute
)

type runtimeVersion [3]uint64

func parseRuntimeVersion(value string) (runtimeVersion, error) {
	var version runtimeVersion
	parts := strings.Split(value, ".")
	if len(parts) != len(version) {
		return version, fmt.Errorf("invalid runtime version %q; expected MAJOR.MINOR.PATCH", value)
	}
	for i, part := range parts {
		n, err := strconv.ParseUint(part, 10, 64)
		if err != nil || strconv.FormatUint(n, 10) != part {
			return runtimeVersion{}, fmt.Errorf("invalid runtime version %q; expected MAJOR.MINOR.PATCH", value)
		}
		version[i] = n
	}
	return version, nil
}

func (v runtimeVersion) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

func (v runtimeVersion) compare(other runtimeVersion) int { return slices.Compare(v[:], other[:]) }

func dockerfileRuntimeVersion(root *os.Root) (runtimeVersion, error) {
	if err := validateRuntimeBuildPath(root, "Dockerfile.bot"); err != nil {
		return runtimeVersion{}, err
	}
	data, err := root.ReadFile("Dockerfile.bot")
	if err != nil {
		return runtimeVersion{}, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), runtimeVersionArg); ok {
			return parseRuntimeVersion(value)
		}
	}
	return runtimeVersion{}, errors.New("Dockerfile.bot is missing ARG OPENBOT_RUNTIME_VERSION")
}

func runtimeImageVersion(image client.ImageInspectResult) (runtimeVersion, error) {
	if image.ID == "" {
		return runtimeVersion{}, nil
	}
	if image.Config == nil || image.Config.Labels[runtimeVersionLabel] == "" {
		return runtimeVersion{}, errors.New("runtime image is missing a version label")
	}
	return parseRuntimeVersion(image.Config.Labels[runtimeVersionLabel])
}

func runtimeVersionTag(image string, version runtimeVersion) (string, error) {
	named, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return "", err
	}
	if _, ok := named.(reference.Digested); ok {
		return "", errors.New("runtime image must have a mutable tag")
	}
	tagged := reference.TagNameOnly(named).(reference.Tagged)
	versioned, err := reference.WithTag(reference.TrimNamed(named), tagged.Tag()+"-"+version.String())
	if err != nil {
		return "", err
	}
	return reference.FamiliarString(versioned), nil
}

// These are the inputs copied by Dockerfile.bot. Server configuration, user
// data and other source directories are deliberately outside the build context.
var runtimeBuildPaths = []string{
	"Dockerfile.bot", "go.mod", "go.sum",
	"cmd/bot-runtime", "internal/skills", "internal/workspace", "internal/localfiles", "internal/mcpclient",
}

func validateRuntimeBuildPath(root *os.Root, name string) error {
	parts := strings.Split(name, "/")
	for i := range parts {
		info, err := root.Lstat(strings.Join(parts[:i+1], "/"))
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("runtime build input %s must not be a symlink", name)
		}
	}
	return nil
}

func runtimeBuildContext(root *os.Root) (*bytes.Buffer, error) {
	var archive bytes.Buffer
	w := tar.NewWriter(&archive)
	for _, source := range runtimeBuildPaths {
		if err := validateRuntimeBuildPath(root, source); err != nil {
			return nil, err
		}
		err := fs.WalkDir(root.FS(), source, func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.Name() == ".env" || strings.HasPrefix(entry.Name(), ".env.") {
				if entry.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if entry.IsDir() {
				return w.WriteHeader(&tar.Header{Name: name + "/", Mode: 0755, Typeflag: tar.TypeDir})
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("unsupported runtime build input %s", name)
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0644, Size: info.Size(), Typeflag: tar.TypeReg}); err != nil {
				return err
			}
			file, err := root.Open(name)
			if err != nil {
				return err
			}
			_, err = io.Copy(w, file)
			return errors.Join(err, file.Close())
		})
		if err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return &archive, nil
}

func (d *DockerRuntime) runtimeImageStatus() RuntimeCheck {
	d.imageMu.RLock()
	defer d.imageMu.RUnlock()
	if d.imageStatus.Name == "" {
		return RuntimeCheck{Name: "Runtime image", Pending: true, Detail: "Waiting for runtime image check"}
	}
	return d.imageStatus
}

func (d *DockerRuntime) setRuntimeImageStatus(ready, pending bool, detail string) {
	d.imageMu.Lock()
	d.imageStatus = RuntimeCheck{Name: "Runtime image", Ready: ready, Pending: pending, Detail: detail}
	d.imageMu.Unlock()
}

type runtimeImageBuilder func(ctx context.Context, host, tag, image string, archive io.Reader) error

// Keep the end of the build output, which contains BuildKit's failure reason.
type buildOutputTail struct{ buffer bytes.Buffer }

func (w *buildOutputTail) Write(p []byte) (int, error) {
	const limit = 8192
	size := len(p)
	if size >= limit {
		w.buffer.Reset()
		p = p[size-limit:]
	} else if excess := w.buffer.Len() + size - limit; excess > 0 {
		w.buffer.Next(excess)
	}
	_, err := w.buffer.Write(p)
	return size, err
}

func (w *buildOutputTail) String() string { return w.buffer.String() }

func buildFailureDetail(output string) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "ERROR:") {
			return clip(strings.TrimSpace(lines[i]), 600)
		}
	}
	return clip(strings.TrimSpace(lines[len(lines)-1]), 600)
}

// Buildx establishes the registry authentication session that the raw Engine
// ImageBuild request lacks, including when resolving public GHCR images.
func buildWithDockerCLI(ctx context.Context, host, tag, image string, archive io.Reader) error {
	cmd := exec.CommandContext(ctx, "docker", "--host", host, "buildx", "build",
		"--builder", "default", "--load", "--pull", "--progress", "plain",
		"--file", "Dockerfile.bot", "--tag", tag, "--label", runtimeImageLabel+"="+image, "-")
	cmd.Stdin = archive
	var output buildOutputTail
	cmd.Stdout, cmd.Stderr = &output, &output
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 10 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return operationError("Docker runtime image build", "Build interrupted", ctx.Err())
		}
		if detail := buildFailureDetail(output.String()); detail != "" {
			return stageError("Docker runtime image build", detail, err)
		}
		return stageError("Docker runtime image build", "Run Docker Buildx: "+err.Error(), err)
	}
	return nil
}

func (d *DockerRuntime) buildRuntimeImage(ctx context.Context, root *os.Root, version runtimeVersion) (client.ImageInspectResult, error) {
	var result client.ImageInspectResult
	tag, err := runtimeVersionTag(d.Image, version)
	if err != nil {
		return result, err
	}
	archive, err := runtimeBuildContext(root)
	if err != nil {
		return result, operationError("Docker runtime image build", "Prepare build context", err)
	}
	ctx, cancel := context.WithTimeout(ctx, imageBuildTimeout)
	defer cancel()
	builder := d.imageBuilder
	if builder == nil {
		builder = buildWithDockerCLI
	}
	if err := builder(ctx, d.Client.DaemonHost(), tag, d.Image, archive); err != nil {
		return result, operationError("Docker runtime image build", "Build failed", err)
	}
	result, err = d.Client.ImageInspect(ctx, tag)
	if err != nil {
		return result, operationError("Docker runtime image build", "Inspect built image", err)
	}
	actual, err := runtimeImageVersion(result)
	if err != nil || actual != version || result.Config == nil || result.Config.Labels[runtimeImageLabel] != d.Image {
		return result, stageError("Docker runtime image build", "Built image has unexpected version or ownership labels", err)
	}
	return result, nil
}

// EnsureRuntimeImage is called by the scheduler while no Bot is running. The
// web server can serve requests during this operation and Runs remain queued.
func (d *DockerRuntime) EnsureRuntimeImage(ctx context.Context) (err error) {
	if d.ImageBuildRoot == "" {
		return nil
	}
	d.imageMaintenance.Lock()
	defer d.imageMaintenance.Unlock()
	if d.obsoleteImages == nil {
		d.obsoleteImages = make(map[string]bool)
	}
	if d.pendingUpgrades == nil {
		d.pendingUpgrades = make(map[string]models.Bot)
	}
	d.setRuntimeImageStatus(false, true, "Checking runtime image version")
	defer func() {
		if err != nil {
			d.setRuntimeImageStatus(false, false, describeFailure("Docker runtime image", err).Detail)
		}
	}()
	if d.Client == nil || d.Image == "" {
		return stageError("Docker runtime image", "Docker client or runtime image is not configured", nil)
	}
	root, err := os.OpenRoot(d.ImageBuildRoot)
	if err != nil {
		return operationError("Docker runtime image build", "Open build context", err)
	}
	defer root.Close()
	desired, err := dockerfileRuntimeVersion(root)
	if err != nil {
		return stageError("Docker runtime image", err.Error(), err)
	}
	current, err := d.Client.ImageInspect(ctx, d.Image)
	if err != nil && !errdefs.IsNotFound(err) {
		return operationError("Docker runtime image", "Inspect configured image", err)
	}
	currentVersion, err := runtimeImageVersion(current)
	if err != nil {
		return stageError("Docker runtime image", err.Error(), err)
	}
	previousID := current.ID
	managed, err := d.Client.ImageList(ctx, client.ImageListOptions{All: true, Filters: client.Filters{}.Add("label", runtimeImageLabel+"="+d.Image)})
	if err != nil {
		return operationError("Docker runtime image", "List runtime image versions", err)
	}
	// A version may already have been built before the control process was
	// interrupted. Reuse the highest version and never roll an image back.
	for _, item := range managed.Items {
		if item.Labels[runtimeImageLabel] != d.Image {
			continue
		}
		version, versionErr := parseRuntimeVersion(item.Labels[runtimeVersionLabel])
		if versionErr == nil && (current.ID == "" || version.compare(currentVersion) > 0) {
			current, err = d.Client.ImageInspect(ctx, item.ID)
			if err != nil {
				return operationError("Docker runtime image", "Inspect existing runtime version", err)
			}
			currentVersion, err = runtimeImageVersion(current)
			if err != nil || currentVersion != version || current.Config == nil || current.Config.Labels[runtimeImageLabel] != d.Image {
				return stageError("Docker runtime image", "Installed runtime image has unexpected version or ownership labels", err)
			}
		}
	}
	if current.ID == "" || desired.compare(currentVersion) > 0 {
		d.setRuntimeImageStatus(false, true, "Building runtime image "+desired.String())
		current, err = d.buildRuntimeImage(ctx, root, desired)
		if err != nil {
			return err
		}
		currentVersion = desired
	}
	if previousID != current.ID {
		if _, err := d.Client.ImageTag(ctx, client.ImageTagOptions{Source: current.ID, Target: d.Image}); err != nil {
			return operationError("Docker runtime image", "Activate built image", err)
		}
	}
	d.setRuntimeImageStatus(false, true, "Upgrading Bot containers to "+currentVersion.String())
	if previousID != "" && previousID != current.ID {
		d.obsoleteImages[previousID] = true
	}
	for _, item := range managed.Items {
		if version, err := parseRuntimeVersion(item.Labels[runtimeVersionLabel]); item.Labels[runtimeImageLabel] == d.Image && err == nil && version.compare(currentVersion) < 0 {
			d.obsoleteImages[item.ID] = true
		}
	}
	if err := d.upgradeRuntimeContainers(ctx, current.ID, currentVersion); err != nil {
		return err
	}
	deferred := 0
	for id := range d.obsoleteImages {
		if id == current.ID || d.removeOldRuntimeImage(ctx, id) {
			delete(d.obsoleteImages, id)
		} else {
			deferred++
		}
	}
	detail := fmt.Sprintf("%s · version %s", d.Image, currentVersion.String())
	if deferred > 0 {
		detail += fmt.Sprintf(" · %d old image(s) awaiting cleanup", deferred)
	}
	d.setRuntimeImageStatus(true, false, detail)
	return nil
}

func (d *DockerRuntime) upgradeRuntimeContainers(ctx context.Context, imageID string, version runtimeVersion) error {
	result, err := d.Client.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: client.Filters{}.Add("label", managedLabel+"=true")})
	if err != nil {
		return operationError("Docker runtime image upgrade", "List Bot containers", err)
	}
	for _, item := range result.Items {
		if item.ImageID == imageID || len(item.Names) == 0 || item.Labels[managedLabel] != "true" {
			continue
		}
		name := strings.TrimPrefix(item.Names[0], "/")
		if !strings.HasPrefix(name, d.namespace()+"-bot-") {
			continue
		}
		if _, err := strconv.ParseUint(item.Labels[ownerLabel], 10, 64); err != nil {
			return stageError("Docker runtime image upgrade", "Bot container has invalid ownership labels", err)
		}
		if item.State == container.StatePaused {
			if err := d.stop(ctx, item.ID); err != nil {
				return operationError("Docker runtime image upgrade", "Stop paused Bot container", err)
			}
			d.paused.Delete(strings.TrimPrefix(name, d.namespace()+"-bot-"))
		} else if item.State == container.StateRunning || item.State == container.StateRestarting {
			return stageError("Docker runtime image upgrade", "Waiting for the previous Bot container to stop", ErrCleanupPending)
		}
		if item.ImageID != "" {
			old, err := d.Client.ImageInspect(ctx, item.ImageID)
			if err != nil && !errdefs.IsNotFound(err) {
				return operationError("Docker runtime image upgrade", "Inspect previous Bot image", err)
			}
			oldVersion, err := runtimeImageVersion(old)
			if err != nil {
				return stageError("Docker runtime image upgrade", err.Error(), err)
			}
			if oldVersion.compare(version) > 0 {
				return stageError("Docker runtime image upgrade", "A Bot container uses a newer runtime image", ErrConflict)
			}
			d.obsoleteImages[item.ImageID] = true
		}
		if err := d.removeContainer(ctx, item.ID); err != nil {
			return operationError("Docker runtime image upgrade", "Remove previous Bot container", err)
		}
	}
	return nil
}

// Remove only obsolete runtime image tags and unreferenced images. Docker's
// non-forced removal preserves images still referenced by other containers.
func (d *DockerRuntime) removeOldRuntimeImage(ctx context.Context, id string) bool {
	image, err := d.Client.ImageInspect(ctx, id)
	if errdefs.IsNotFound(err) {
		return true
	}
	if err != nil {
		return false
	}
	if len(image.RepoTags) == 0 {
		_, err := d.Client.ImageRemove(ctx, id, client.ImageRemoveOptions{})
		return err == nil || errdefs.IsNotFound(err)
	}
	if image.Config == nil || image.Config.Labels[runtimeImageLabel] != d.Image {
		return true // Leave images owned by another configuration untouched.
	}
	version, err := runtimeImageVersion(image)
	if err != nil {
		return false
	}
	tag, err := runtimeVersionTag(d.Image, version)
	if err != nil {
		return false
	}
	if !slices.Contains(image.RepoTags, tag) {
		return true
	}
	_, err = d.Client.ImageRemove(ctx, tag, client.ImageRemoveOptions{})
	return err == nil || errdefs.IsNotFound(err)
}
