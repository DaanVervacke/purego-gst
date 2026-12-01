package gst

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// A player needs to know where it is and how long the stream is. The position of
// a live pipeline is available; its duration is not, and that must be an answer
// rather than a wait.
func TestQueryPositionAndDuration(t *testing.T) {
	requireGst(t)

	pipeline, err := ParseLaunch("videotestsrc is-live=true ! fakesink")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	defer pipeline.Close()
	if err := pipeline.SetState(StatePlaying); err != nil {
		t.Fatalf("play: %v", err)
	}
	defer pipeline.SetState(StateNull)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		position, err := pipeline.QueryPosition(FormatTime)
		if err == nil && position > 0 {
			if _, err := pipeline.QueryDuration(FormatTime); !errors.Is(err, ErrQueryFailed) {
				t.Fatalf("duration of a live stream = %v, want ErrQueryFailed", err)
			}

			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the pipeline never reported a position")
}

// Seeking a stream that cannot seek must be reported, not silently ignored: the
// controls of a player have to know whether the cursor means anything.
func TestSeekWithAnUnsupportedFormatFails(t *testing.T) {
	requireGst(t)

	// A pipeline that was never started has no position to seek to, and
	// GStreamer refuses the call.
	pipeline, err := ParseLaunch("audiotestsrc ! fakesink")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	defer pipeline.Close()
	if err := pipeline.SeekSimple(FormatTime, SeekFlagFlush, int64(time.Second)); !errors.Is(err, ErrSeekFailed) {
		t.Fatalf("seek = %v, want ErrSeekFailed", err)
	}
}

// A file is seekable, so the same three calls work: read its duration, move the
// cursor, read the position back.
//
// The position is polled, and the sink is synchronous: a fakesink that does not
// sync consumes the whole file in a few milliseconds, so a check made after
// PLAYING can land on the end of the stream on a fast machine.
func TestSeekInAFile(t *testing.T) {
	requireGst(t)

	path := filepath.Join(t.TempDir(), "tone.wav")
	recorder, err := ParseLaunch("audiotestsrc num-buffers=100 samplesperbuffer=1024 ! " +
		"audioconvert ! audio/x-raw,format=S16LE,rate=8000,channels=1 ! wavenc ! filesink location=" + path)
	if err != nil {
		var missing *MissingPluginError
		if errors.As(err, &missing) {
			t.Skipf("a plugin is missing: %v", err)
		}
		t.Fatalf("parse recorder: %v", err)
	}
	if err := recorder.SetState(StatePlaying); err != nil {
		t.Fatalf("record: %v", err)
	}
	bus, err := recorder.GetBus()
	if err != nil {
		t.Fatalf("bus: %v", err)
	}
	if msg, _ := bus.TimedPopFiltered(5*time.Second, MessageEOS|MessageError); msg != nil {
		msg.Close()
	}
	_ = recorder.SetState(StateNull)
	recorder.Close()

	player, err := ParseLaunch("filesrc location=" + path + " ! wavparse ! fakesink sync=true")
	if err != nil {
		t.Fatalf("parse player: %v", err)
	}
	defer player.Close()
	if err := player.SetState(StatePaused); err != nil {
		t.Fatalf("preroll: %v", err)
	}
	// The state change is asynchronous: the duration is only known once the
	// pipeline is prerolled.
	if _, _, err := player.GetState(5 * time.Second); err != nil {
		t.Fatalf("preroll state: %v", err)
	}

	duration, err := player.QueryDuration(FormatTime)
	if err != nil || duration <= 0 {
		t.Fatalf("duration = %d, %v; want a positive value", duration, err)
	}

	target := duration / 2
	if err := player.SeekSimple(FormatTime, SeekFlagFlush|SeekFlagAccurate, target); err != nil {
		t.Fatalf("seek: %v", err)
	}

	// A seek is applied asynchronously. Some GStreamer versions report the new
	// position on the prerolled pipeline directly; the older ones need the
	// stream to run, which is why the synchronous sink is there.
	if position, ok := waitForPosition(player, target); ok {
		assertNear(t, position, target, int64(time.Second))

		return
	}
	if err := player.SetState(StatePlaying); err != nil {
		t.Fatalf("play: %v", err)
	}
	if position, ok := waitForPosition(player, target); ok {
		assertNear(t, position, target, int64(2*time.Second))

		return
	}
	t.Fatal("the position was never reported after the seek")
}

// assertNear fails when got is further than tolerance from want.
func assertNear(t *testing.T, got, want, tolerance int64) {
	t.Helper()
	delta := got - want
	if delta < 0 {
		delta = -delta
	}
	if delta > tolerance {
		t.Fatalf("position = %v, want about %v", time.Duration(got), time.Duration(want))
	}
}

// waitForPosition polls the pipeline until it reports a position, and returns
// false when it never does.
func waitForPosition(pipeline *Element, target int64) (int64, bool) {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		position, err := pipeline.QueryPosition(FormatTime)
		if err == nil && position > 0 {
			return position, true
		}
		time.Sleep(20 * time.Millisecond)
	}

	return 0, false
}

// The state is what tells a player whether the pause button did something.
func TestGetState(t *testing.T) {
	requireGst(t)

	pipeline, err := ParseLaunch("videotestsrc ! fakesink")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	defer pipeline.Close()

	state, _, err := pipeline.GetState(0)
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if state != StateNull {
		t.Fatalf("initial state = %d, want NULL", state)
	}

	if err := pipeline.SetState(StatePlaying); err != nil {
		t.Fatalf("play: %v", err)
	}
	state, change, err := pipeline.GetState(5 * time.Second)
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if state != StatePlaying {
		t.Fatalf("state = %d, want PLAYING", state)
	}
	if change != StateChangeSuccess {
		t.Fatalf("change = %d, want success", change)
	}
}
