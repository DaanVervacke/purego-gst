package gst

import (
	"fmt"
	"runtime"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
)

// State mirrors GstState. The numbers are the C values.
type State int32

const (
	StateVoidPending State = 0
	StateNull        State = 1
	StateReady       State = 2
	StatePaused      State = 3
	StatePlaying     State = 4
)

// StateChangeReturn mirrors GstStateChangeReturn.
type StateChangeReturn int32

const (
	StateChangeFailure   StateChangeReturn = 0
	StateChangeSuccess   StateChangeReturn = 1
	StateChangeAsync     StateChangeReturn = 2
	StateChangeNoPreroll StateChangeReturn = 3
)

// MissingPluginError is returned when the pipeline description names an element
// that no installed plugin provides. It is a parse failure in GStreamer's own
// wording ("no element \"opusenc\""), but the caller needs to tell it apart from
// a typo: one is fixed by installing a package, the other by fixing the code.
type MissingPluginError struct {
	Element string
	Detail  string
}

func (e *MissingPluginError) Error() string {
	return fmt.Sprintf("gst: no plugin provides %q (install the GStreamer plugin that ships it): %s",
		e.Element, e.Detail)
}

// Element is a GstElement. Only pipelines are exposed: the binding has no use
// for elements outside one.
type Element struct {
	ptr uintptr
}

// ParseLaunch builds a pipeline from its description.
//
// This is the one place where a missing plugin is diagnosed precisely: GStreamer
// answers with "no element \"<name>\"", and that message is turned into a
// MissingPluginError naming the element, because that is what a user can act on.
func ParseLaunch(description string) (*Element, error) {
	if err := Init(); err != nil {
		return nil, err
	}
	addr, err := dlsym("gst_parse_launch")
	if err != nil {
		return nil, err
	}

	cdesc := cstring(description)
	var gerr *gError
	ptr, _, _ := purego.SyscallN(addr, uintptr(unsafe.Pointer(&cdesc[0])), uintptr(unsafe.Pointer(&gerr)))
	runtime.KeepAlive(cdesc)
	if gerr != nil {
		detail := gerr.messageText()
		gerr.free()

		if name, ok := missingElement(detail); ok {
			return nil, &MissingPluginError{Element: name, Detail: detail}
		}

		return nil, fmt.Errorf("gst: parse %q: %s", description, detail)
	}
	if ptr == 0 {
		return nil, fmt.Errorf("gst: parse %q: empty pipeline", description)
	}

	return &Element{ptr: ptr}, nil
}

// missingElement reads the element name out of GStreamer's own message, which
// is stable enough: `no element "opusenc"`.
func missingElement(detail string) (string, bool) {
	const marker = `no element "`
	_, after, ok := strings.Cut(detail, marker)
	if !ok {
		return "", false
	}
	rest := after
	before, _, ok := strings.Cut(rest, "\"")
	if !ok {
		return "", false
	}

	return before, true
}

// SetState asks the pipeline to move to state, and reports a refusal.
//
// The call is asynchronous by design in GStreamer: a caller that needs to know
// when the microphone is really running polls the bus (see Bus).
func (e *Element) SetState(state State) error {
	addr, err := dlsym("gst_element_set_state")
	if err != nil {
		return err
	}
	ret, _, _ := purego.SyscallN(addr, e.ptr, uintptr(state))
	switch StateChangeReturn(ret) {
	case StateChangeSuccess, StateChangeAsync, StateChangeNoPreroll:
		return nil
	default:
		return fmt.Errorf("gst: cannot move the pipeline to state %d", state)
	}
}

// Close releases the pipeline. Calling it twice is harmless; the pointer is
// cleared after the first call.
func (e *Element) Close() {
	if e == nil || e.ptr == 0 {
		return
	}
	addr, err := dlsym("gst_object_unref")
	if err == nil {
		purego.SyscallN(addr, e.ptr)
	}
	e.ptr = 0
}
