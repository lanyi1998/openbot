package bots

import (
	"testing"
	"time"
)

func TestGroupReplySegmentTimes(t *testing.T) {
	hub := NewGroupStreamHub()
	sub := hub.Subscribe("run")
	defer sub.Close()
	output, times := hub.replyOutput("run", "member", true)
	first := output.segment()
	first("one")
	output.segment()("two")
	interjection := time.Now()
	first("!")
	output.segment()("three")

	events, _ := sub.EventsFrom(0)
	if len(events) != 4 {
		t.Fatalf("unexpected stream events: %+v", events)
	}
	for i, segment := range []int{0, 1, 0, 2} {
		if events[i].Segment != segment || events[i].CreatedAt != times[segment].UnixMilli() {
			t.Fatalf("stream and persisted segment times differ: %+v", events[i])
		}
	}
	if times[0].After(interjection) || times[1].After(interjection) || times[2].Before(interjection) {
		t.Fatalf("incorrect order around user message: %v", times)
	}

	private, _ := hub.replyOutput("run", "private", false)
	private.segment()("hidden")
	if extra, _ := sub.EventsFrom(len(events)); len(extra) != 0 {
		t.Fatal("private reply appeared in group stream")
	}
}
