package bots

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/moby/moby/client"
)

const botIdleTimeout = 10 * time.Minute

func (d *DockerRuntime) memoryLimit() int64 {
	if d.MemoryMB <= 0 {
		return 512 << 20
	}
	return int64(d.MemoryMB) << 20
}

// On a Linux host or control container, leave headroom for one more Bot.
// When host metrics are unavailable the worker budget and TTL still apply.
func (d *DockerRuntime) lowMemory() bool {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return false
	}
	for line := range strings.Lines(string(data)) {
		if strings.HasPrefix(line, "MemAvailable:") {
			var kb int64
			_, err := fmt.Sscanf(line, "MemAvailable: %d kB", &kb)
			return err == nil && kb < d.memoryLimit()>>10
		}
	}
	return false
}

// The container is already scoped to a single Bot. Only interactive turns
// in the same conversation can share processes. Routine runs are independent.
func containerSession(groupID, routineID, runID string) string {
	if routineID != "" {
		return "run:" + runID
	}
	if groupID != "" {
		return "group:" + groupID
	}
	return "private"
}

type pausedBot struct {
	containerID string
	session     string
	since       time.Time
}

func (p pausedBot) matches(id, session string, now time.Time) bool {
	return session != "" && p.session == session && p.containerID == id && now.Sub(p.since) < botIdleTimeout
}

type preparedBot struct {
	id     string
	resume bool
}

func (d *DockerRuntime) startBot(ctx context.Context, target preparedBot) error {
	if target.resume {
		if _, err := d.Client.ContainerUnpause(ctx, target.id, client.ContainerUnpauseOptions{}); err == nil {
			return nil
		} else if stopErr := d.stop(ctx, target.id); stopErr != nil {
			return errors.Join(ErrCleanupPending, err, stopErr)
		}
	}
	if _, err := d.Client.ContainerStart(ctx, target.id, client.ContainerStartOptions{}); err != nil {
		return operationError("Docker container start", "Start Bot container", err)
	}
	return nil
}

func (d *DockerRuntime) pauseBot(ctx context.Context, botID, id, session string) error {
	if _, err := d.Client.ContainerPause(ctx, id, client.ContainerPauseOptions{}); err != nil {
		return err
	}
	d.paused.Store(botID, pausedBot{containerID: id, session: session, since: time.Now()})
	return nil
}

// Reclaim the oldest containers first. A turn may have resumed and paused
// the same container again since the snapshot, so recheck under Bot ownership.
func (d *DockerRuntime) reapPaused(ctx context.Context, now time.Time, limit int) error {
	type candidate struct {
		id string
		pausedBot
	}
	var idle []candidate
	d.paused.Range(func(key, value any) bool {
		idle = append(idle, candidate{key.(string), value.(pausedBot)})
		return true
	})
	if len(idle) == 0 {
		return nil
	}
	if limit > 0 && d.lowMemory() {
		limit = min(limit, len(idle)-1)
	}
	sort.Slice(idle, func(i, j int) bool { return idle[i].since.Before(idle[j].since) })
	var cleanupErr error
	for i, item := range idle {
		if len(idle)-i <= limit && now.Sub(item.since) < botIdleTimeout {
			break
		}
		done := make(chan struct{})
		if _, busy := d.activeContainers.LoadOrStore(item.id, done); busy {
			continue
		}
		var err error
		if current, ok := d.paused.Load(item.id); ok && current == item.pausedBot {
			err = d.stop(ctx, item.containerID)
			if err == nil {
				d.paused.Delete(item.id)
			}
		}
		d.releaseBot(item.id, done)
		if err != nil {
			cleanupErr = errors.Join(cleanupErr, err)
		}
	}
	return cleanupErr
}
