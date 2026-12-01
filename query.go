package gst

import (
	"errors"
	"fmt"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Format mirrors GstFormat: the unit a position, a duration or a seek is
// expressed in. Only the values a player uses are named.
type Format int32

const (
	FormatUndefined Format = 0
	FormatDefault   Format = 1
	FormatBytes     Format = 2
	FormatTime      Format = 3
	FormatBuffers   Format = 4
	FormatPercent   Format = 5
)

// SeekFlag mirrors GstSeekFlags. A flushing seek is what a player wants when the
// user drags the cursor: it drops what is already queued instead of replaying it.
type SeekFlag uint32

const (
	SeekFlagNone     SeekFlag = 0
	SeekFlagFlush    SeekFlag = 1 << 0
	SeekFlagAccurate SeekFlag = 1 << 1
	SeekFlagKeyUnit  SeekFlag = 1 << 2
)

// ErrQueryFailed is returned when the pipeline cannot answer a position or
// duration query. A live stream has no duration, and a stream that has not
// prerolled yet has no position: that is a normal answer, not a binding error.
var ErrQueryFailed = errors.New("gst: the pipeline cannot answer the query")

// ErrSeekFailed is returned when GStreamer refuses the seek, which is what a
// source that is not seekable does.
var ErrSeekFailed = errors.New("gst: the pipeline refused the seek")

// QueryPosition returns the current position in the given format. With
// FormatTime the value is in nanoseconds, so it converts to a time.Duration
// directly.
func (e *Element) QueryPosition(format Format) (int64, error) {
	return e.query("gst_element_query_position", format)
}

// QueryDuration returns the length of the stream in the given format.
//
// A live stream has no duration: GStreamer answers GST_CLOCK_TIME_NONE (-1) to
// say so, which is reported as ErrQueryFailed rather than as a huge duration.
func (e *Element) QueryDuration(format Format) (int64, error) {
	value, err := e.query("gst_element_query_duration", format)
	if err != nil {
		return 0, err
	}
	if value < 0 {
		return 0, ErrQueryFailed
	}

	return value, nil
}

func (e *Element) query(symbol string, format Format) (int64, error) {
	if e == nil || e.ptr == 0 {
		return 0, fmt.Errorf("gst: no element")
	}
	addr, err := dlsym(symbol)
	if err != nil {
		return 0, err
	}

	var value int64
	ok, _, _ := purego.SyscallN(addr, e.ptr, uintptr(format), uintptr(unsafe.Pointer(&value)))
	if ok == 0 {
		return 0, ErrQueryFailed
	}

	return value, nil
}

// SeekSimple moves the stream to position, in the given format.
//
// The call is synchronous as far as GStreamer is concerned: it returns once the
// seek was accepted, not once the frame is displayed. The next sample pulled
// from the appsink is the one at the new position.
func (e *Element) SeekSimple(format Format, flags SeekFlag, position int64) error {
	if e == nil || e.ptr == 0 {
		return fmt.Errorf("gst: no element")
	}
	addr, err := dlsym("gst_element_seek_simple")
	if err != nil {
		return err
	}
	ok, _, _ := purego.SyscallN(addr, e.ptr, uintptr(format), uintptr(flags), uintptr(position))
	if ok == 0 {
		return ErrSeekFailed
	}

	return nil
}

// GetState asks the element for its current state, waiting at most timeout for
// an asynchronous change to settle.
//
// This is the call a caller uses instead of polling SetState in a loop: with a
// zero timeout it reports the state right now, and the returned
// StateChangeReturn says whether the pipeline is still moving.
func (e *Element) GetState(timeout time.Duration) (State, StateChangeReturn, error) {
	if e == nil || e.ptr == 0 {
		return StateVoidPending, StateChangeFailure, fmt.Errorf("gst: no element")
	}
	addr, err := dlsym("gst_element_get_state")
	if err != nil {
		return StateVoidPending, StateChangeFailure, err
	}

	var state, pending int32
	ret, _, _ := purego.SyscallN(addr, e.ptr,
		uintptr(unsafe.Pointer(&state)), uintptr(unsafe.Pointer(&pending)),
		uintptr(timeout.Nanoseconds()))

	return State(state), StateChangeReturn(ret), nil
}
