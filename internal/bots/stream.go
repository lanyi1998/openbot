package bots

import (
	"strings"
	"sync"
)

// StreamHub fans out assistant reply segments to subscribers for each active run.
// Subscribers always read the full reply snapshot, so slow clients never drop tokens.
type StreamHub struct {
	mu   sync.Mutex
	runs map[string]*runStream
}

type runStream struct {
	segments []string
	done     bool
	status   string
	waiters  map[chan struct{}]struct{}
}

// StreamSubscription exposes incremental reply updates for one run.
type StreamSubscription struct {
	hub  *StreamHub
	id   string
	run  *runStream
	wake chan struct{}
}

func NewStreamHub() *StreamHub {
	return &StreamHub{runs: map[string]*runStream{}}
}

func (h *StreamHub) find(runID string) *runStream {
	if run := h.runs[runID]; run != nil {
		return run
	}
	run := &runStream{waiters: map[chan struct{}]struct{}{}}
	h.runs[runID] = run
	return run
}

func (run *runStream) notify() {
	for waiter := range run.waiters {
		select {
		case waiter <- struct{}{}:
		default:
		}
	}
}

// Write appends text to a specific assistant message segment of a run.
func (h *StreamHub) Write(runID string, segment int, delta string) {
	if delta == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	run := h.find(runID)
	if run.done {
		return
	}
	for len(run.segments) <= segment {
		run.segments = append(run.segments, "")
	}
	run.segments[segment] += delta
	run.notify()
}

// Writer appends text to the first segment of a run.
func (h *StreamHub) Writer(runID string) func(string) {
	return h.SegmentWriter(runID, 0)
}

// SegmentWriter appends text to one assistant message segment of a run.
func (h *StreamHub) SegmentWriter(runID string, segment int) func(string) {
	return func(delta string) {
		h.Write(runID, segment, delta)
	}
}

func joinSegments(segments []string) string {
	parts := make([]string, 0, len(segments))
	for _, segment := range segments {
		if strings.TrimSpace(segment) != "" {
			parts = append(parts, segment)
		}
	}
	return strings.Join(parts, "\n\n")
}

// Finalize persists the visible text before closing the stream. Concurrent writes
// cannot change the snapshot after the terminal status has been saved.
func (h *StreamHub) Finalize(runID, status string, persist func(string) error) error {
	return h.FinalizeSegments(runID, status, func(segments []string) error {
		return persist(joinSegments(segments))
	})
}

// FinalizeSegments persists the visible assistant message segments before closing the stream.
func (h *StreamHub) FinalizeSegments(runID, status string, persist func([]string) error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	run := h.runs[runID]
	var segments []string
	if run != nil {
		segments = append([]string(nil), run.segments...)
	}
	if err := persist(segments); err != nil {
		return err
	}
	if run == nil {
		return nil
	}
	if !run.done {
		run.done, run.status = true, status
		run.notify()
	}
	delete(h.runs, runID)
	return nil
}

// Subscribe attaches to a run stream. Call Close when the subscriber leaves.
func (h *StreamHub) Subscribe(runID string) *StreamSubscription {
	h.mu.Lock()
	defer h.mu.Unlock()
	run := h.find(runID)
	wake := make(chan struct{}, 1)
	run.waiters[wake] = struct{}{}
	return &StreamSubscription{hub: h, id: runID, run: run, wake: wake}
}

func (s *StreamSubscription) Snapshot() (text string, done bool, status string) {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	return joinSegments(s.run.segments), s.run.done, s.run.status
}

func (s *StreamSubscription) SnapshotSegments() (segments []string, done bool, status string) {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	return append([]string(nil), s.run.segments...), s.run.done, s.run.status
}

func (s *StreamSubscription) Notify() <-chan struct{} { return s.wake }

func (s *StreamSubscription) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	delete(s.run.waiters, s.wake)
}
