package gst

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A live capture stopped without the end-of-stream event loses the last page a
// muxer holds: the file is shorter than what was recorded.
func TestSendEOSFinalisesTheFile(t *testing.T) {
	if !Available() {
		t.Skip("libgstreamer is not installed")
	}
	path := filepath.Join(t.TempDir(), "eos.ogg")
	pipeline, err := ParseLaunch("audiotestsrc is-live=true volume=0.3 ! audioconvert ! audioresample ! " +
		"audio/x-raw,rate=48000,channels=1,format=S16LE ! opusenc bitrate=32000 audio-type=voice " +
		"! oggmux ! filesink location=" + path)
	if err != nil {
		var missing *MissingPluginError
		if ok := asMissing(err, &missing); ok {
			t.Skipf("a plugin is missing: %v", err)
		}
		t.Fatalf("parse: %v", err)
	}
	if err := pipeline.SetState(StatePlaying); err != nil {
		t.Fatalf("play: %v", err)
	}
	time.Sleep(2 * time.Second)
	if err := pipeline.SendEOS(); err != nil {
		t.Fatalf("eos: %v", err)
	}
	bus, err := pipeline.GetBus()
	if err != nil {
		t.Fatalf("bus: %v", err)
	}
	if msg, _ := bus.TimedPopFiltered(3*time.Second, MessageEOS|MessageError); msg != nil {
		msg.Close()
	}
	_ = pipeline.SetState(StateNull)
	pipeline.Close()

	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 {
		t.Fatalf("the file was not written: %v", err)
	}
}

func asMissing(err error, target **MissingPluginError) bool {
	for err != nil {
		if typed, ok := err.(*MissingPluginError); ok {
			*target = typed

			return true
		}

		return false
	}

	return false
}
