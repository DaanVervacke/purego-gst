package gst

import (
	"errors"
	"testing"
)

// The tests skip on a machine without GStreamer: the module must stay testable
// where the library is not installed, which is also the state of the CI image
// before the package is added to it.
func requireGst(t *testing.T) {
	t.Helper()
	if !Available() {
		t.Skip("libgstreamer is not installed")
	}
	if err := Init(); err != nil {
		t.Fatalf("init: %v", err)
	}
}

func TestVersion(t *testing.T) {
	requireGst(t)

	major, minor, micro, err := Version()
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	if major < 1 {
		t.Fatalf("version = %d.%d.%d, want a 1.x release", major, minor, micro)
	}
}

// A description naming an element nobody provides must come back as a
// MissingPluginError naming it: the caller has to tell "install this package"
// apart from "fix that typo".
func TestMissingPlugin(t *testing.T) {
	requireGst(t)

	_, err := ParseLaunch("nosuchsource ! fakesink")
	if err == nil {
		t.Fatal("parsing an unknown element succeeded")
	}
	var missing *MissingPluginError
	if !errors.As(err, &missing) {
		t.Fatalf("error = %v, want a MissingPluginError", err)
	}
	if missing.Element != "nosuchsource" {
		t.Fatalf("element = %q, want nosuchsource", missing.Element)
	}
}

// The pipeline the voice message recorder uses, minus the capture device, so
// the test does not need a microphone.
func TestPipelineStates(t *testing.T) {
	requireGst(t)

	pipeline, err := ParseLaunch("audiotestsrc ! audioconvert ! fakesink")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	defer pipeline.Close()

	if err := pipeline.SetState(StatePlaying); err != nil {
		t.Fatalf("play: %v", err)
	}
	if err := pipeline.SetState(StateNull); err != nil {
		t.Fatalf("stop: %v", err)
	}
}

// A waveform is read by pulling samples out of an appsink. The test is bounded
// on purpose: an ended pipeline gives nothing, and waiting forever on it once
// left a machine at full load.
func TestPullSample(t *testing.T) {
	requireGst(t)

	pipeline, err := ParseLaunch("audiotestsrc num-buffers=4 samplesperbuffer=1024 " +
		"! audioconvert ! audio/x-raw,format=S16LE,channels=1 ! appsink name=sink")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	defer pipeline.Close()
	if err := pipeline.SetState(StatePlaying); err != nil {
		t.Fatalf("play: %v", err)
	}
	sink, err := pipeline.GetByName("sink")
	if err != nil {
		t.Fatalf("sink: %v", err)
	}
	defer sink.Close()

	pulled := 0
	for attempt := 0; attempt < 20 && pulled < 4; attempt++ {
		sample, err := sink.PullSample()
		if err != nil {
			t.Fatalf("sample: %v", err)
		}
		if sample == nil {
			continue
		}
		if len(sample.Bytes()) == 0 {
			t.Fatal("empty sample")
		}
		pulled++
		sample.Close()
	}
	if pulled == 0 {
		t.Fatal("no sample was pulled")
	}
}
