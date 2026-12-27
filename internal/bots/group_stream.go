package bots

import (
	"strings"
	"sync"
	"time"
)

type GroupStreamEvent struct {
	Segment   int    `json:"segment,omitempty"`
	CreatedAt int64  `json:"createdAt,omitempty"`
	Type      string `json:"type"`
	TurnID    string `json:"turnId,omitempty"`
	BotID     string `json:"botId,omitempty"`
	BotName   string `json:"botName,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Delta     string `json:"delta,omitempty"`
	Content   string `json:"content,omitempty"`
	MessageID uint64 `json:"messageId,omitempty"`
	Status    string `json:"status,omitempty"`
	Error     string `json:"error,omitempty"`
}

type groupStreamState struct {
	events  []GroupStreamEvent
	done    bool
	status  string
	waiters map[chan struct{}]struct{}
}

type GroupStreamHub struct {
	mu   sync.Mutex
	runs map[string]*groupStreamState
}

type GroupStreamSubscription struct {
	hub   *GroupStreamHub
	state *groupStreamState
	wake  chan struct{}
}

func NewGroupStreamHub() *GroupStreamHub {
	return &GroupStreamHub{runs: map[string]*groupStreamState{}}
}

func (h *GroupStreamHub) find(runID string) *groupStreamState {
	if state := h.runs[runID]; state != nil {
		return state
	}
	state := &groupStreamState{waiters: map[chan struct{}]struct{}{}}
	h.runs[runID] = state
	return state
}

func (state *groupStreamState) notify() {
	for waiter := range state.waiters {
		select {
		case waiter <- struct{}{}:
		default:
		}
	}
}

func (h *GroupStreamHub) Publish(runID string, event GroupStreamEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.find(runID)
	if state.done {
		return
	}
	state.events = append(state.events, event)
	state.notify()
}

// Keep the first visible delta's time through stream replay and message persistence.
func (h *GroupStreamHub) replyOutput(runID, turnID string, visible bool) (*replyOutput, map[int]time.Time) {
	started := make(map[int]time.Time)
	output := &replyOutput{emit: func(index int, delta string) {
		if started[index].IsZero() && strings.TrimSpace(delta) != "" {
			started[index] = time.Now()
		}
		if !visible || started[index].IsZero() {
			return
		}
		h.Publish(runID, GroupStreamEvent{Type: "turn_delta", TurnID: turnID, Segment: index, CreatedAt: started[index].UnixMilli(), Delta: delta})
	}}
	return output, started
}

func (h *GroupStreamHub) Finish(runID, status, errorMessage string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.find(runID)
	if state.done {
		return
	}
	state.events = append(state.events, GroupStreamEvent{Type: "run_end", Status: status, Error: errorMessage})
	state.done, state.status = true, status
	state.notify()
	delete(h.runs, runID)
}

func (h *GroupStreamHub) Subscribe(runID string) *GroupStreamSubscription {
	h.mu.Lock()
	defer h.mu.Unlock()
	state := h.find(runID)
	wake := make(chan struct{}, 1)
	state.waiters[wake] = struct{}{}
	return &GroupStreamSubscription{hub: h, state: state, wake: wake}
}

func (s *GroupStreamSubscription) EventsFrom(index int) ([]GroupStreamEvent, bool) {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	if index < 0 {
		index = 0
	}
	if index > len(s.state.events) {
		index = len(s.state.events)
	}
	events := append([]GroupStreamEvent(nil), s.state.events[index:]...)
	return events, s.state.done
}

func (s *GroupStreamSubscription) Notify() <-chan struct{} { return s.wake }

func (s *GroupStreamSubscription) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	delete(s.state.waiters, s.wake)
}
