package gst

import (
	"testing"
	"time"
)

// The pipeline reaches PLAYING asynchronously and says so on the bus. A caller
// that waits for that message instead of a timeout starts recording when the
// microphone does, not two seconds later.
func TestStateChangedIsReported(t *testing.T) {
	if !Available() {
		t.Skip("libgstreamer is not installed")
	}
	pipeline, err := ParseLaunch("audiotestsrc is-live=true ! fakesink")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	t.Cleanup(pipeline.Close)
	if err := pipeline.SetState(StatePlaying); err != nil {
		t.Fatalf("play: %v", err)
	}

	bus, err := pipeline.GetBus()
	if err != nil {
		t.Fatalf("bus: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		msg, err := bus.TimedPopFiltered(time.Second, MessageStateChanged|MessageError)
		if err != nil {
			t.Fatalf("pop: %v", err)
		}
		if msg == nil {
			continue
		}
		_, current, pending, parseErr := msg.ParseStateChanged()
		msg.Close()
		if parseErr != nil {
			continue
		}
		if current == StatePlaying && pending == StateVoidPending {
			_ = pipeline.SetState(StateNull)

			return
		}
	}
	t.Fatal("no message said the pipeline reached PLAYING")
}
