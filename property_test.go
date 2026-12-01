package gst

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// Reading a float property is what a player does to show the volume slider at
// the right place. Writing goes through SetArg; reading needs a GValue.
func TestFloatProperty(t *testing.T) {
	requireGst(t)

	pipeline, err := ParseLaunch("videotestsrc ! videobalance name=balance ! fakesink")
	if err != nil {
		var missing *MissingPluginError
		if ok := asMissing(err, &missing); ok {
			t.Skipf("a plugin is missing: %v", err)
		}
		t.Fatalf("parse: %v", err)
	}
	defer pipeline.Close()

	balance, err := pipeline.GetByName("balance")
	if err != nil {
		t.Fatalf("balance: %v", err)
	}
	defer balance.Close()

	if err := balance.SetArg("brightness", "0.75"); err != nil {
		t.Fatalf("set: %v", err)
	}
	value, err := balance.GetFloat("brightness")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if value < 0.74 || value > 0.76 {
		t.Fatalf("brightness = %v, want 0.75", value)
	}
}

// A boolean property is not a float: the GValue has to be read as one, or the
// binding returns 1.0 for true.
func TestBoolProperty(t *testing.T) {
	requireGst(t)

	pipeline, err := ParseLaunch("audiotestsrc ! volume name=volume ! fakesink")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	defer pipeline.Close()

	volume, err := pipeline.GetByName("volume")
	if err != nil {
		t.Fatalf("volume: %v", err)
	}
	defer volume.Close()

	if err := volume.SetArg("mute", "true"); err != nil {
		t.Fatalf("set: %v", err)
	}
	muted, err := volume.GetBool("mute")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if !muted {
		t.Fatal("mute = false, want true")
	}

	if err := volume.SetArg("mute", "false"); err != nil {
		t.Fatalf("set: %v", err)
	}
	muted, err = volume.GetBool("mute")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if muted {
		t.Fatal("mute = true, want false")
	}
}

func TestStringAndIntProperty(t *testing.T) {
	requireGst(t)

	pipeline, err := ParseLaunch("videotestsrc ! videoscale name=scale ! fakesink")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	defer pipeline.Close()

	scale, err := pipeline.GetByName("scale")
	if err != nil {
		t.Fatalf("scale: %v", err)
	}
	defer scale.Close()

	// "method" is an enum, which gst_util_set_object_arg accepts by name.
	if err := scale.SetArg("method", "nearest-neighbour"); err != nil {
		t.Fatalf("set: %v", err)
	}
	method, err := scale.GetInt("method")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if method < 0 {
		t.Fatalf("method = %d, want an enum value", method)
	}
}

// The factory name is how a caller tells jpegenc from pngenc without inspecting
// the pipeline description it wrote itself.
func TestFactoryName(t *testing.T) {
	requireGst(t)

	pipeline, err := ParseLaunch("videotestsrc ! jpegenc name=encoder ! fakesink")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	defer pipeline.Close()

	encoder, err := pipeline.GetByName("encoder")
	if err != nil {
		t.Fatalf("encoder: %v", err)
	}
	defer encoder.Close()

	name, err := encoder.FactoryName()
	if err != nil {
		t.Fatalf("factory: %v", err)
	}
	if name != "jpegenc" {
		t.Fatalf("factory = %q, want jpegenc", name)
	}
}

// A stream without a title must come back as "no tag", not as an error: a tag is
// a bonus, and the player keeps its window title when it is absent.
//
// The file is an MP3: ID3 stores the tag written by taginject, and id3demux posts
// it on the bus when the file is read back. A WAV or an Ogg container created the
// same way keeps no title, so the message never appears.
func TestParseTag(t *testing.T) {
	requireGst(t)

	path := filepath.Join(t.TempDir(), "tagged.mp3")
	recorder, err := ParseLaunch(`audiotestsrc num-buffers=50 ! taginject tags="title=Hello" ` +
		`! audioconvert ! lamemp3enc ! id3v2mux ! filesink location=` + path)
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

	pipeline, err := ParseLaunch("filesrc location=" + path + " ! id3demux ! fakesink")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	defer pipeline.Close()
	// PLAYING, not PAUSED: the demuxer only pushes the tag event once the data
	// flows, so the message never appears on a prerolled pipeline.
	if err := pipeline.SetState(StatePlaying); err != nil {
		t.Fatalf("play: %v", err)
	}
	defer pipeline.SetState(StateNull)

	bus, err = pipeline.GetBus()
	if err != nil {
		t.Fatalf("bus: %v", err)
	}
	msg, err := bus.TimedPopFiltered(5*time.Second, MessageTag)
	if err != nil {
		t.Fatalf("pop: %v", err)
	}
	if msg == nil {
		t.Fatal("no tag message")
	}
	defer msg.Close()

	title, ok, err := msg.ParseTag("title")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !ok || title != "Hello" {
		t.Fatalf("title = %q (present: %v), want %q", title, ok, "Hello")
	}
	if _, ok, _ := msg.ParseTag("artist"); ok {
		t.Fatal("an absent tag was reported as present")
	}
}
