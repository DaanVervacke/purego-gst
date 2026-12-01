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

// SendEOS tells the pipeline that the stream ended.
//
// A live capture never ends on its own, and a muxer only writes what it still
// holds once it sees the end-of-stream event: a recording stopped by tearing the
// pipeline down loses its last page. Measured with a three-second capture, the
// file came out at 2.58 s — the end of the last sentence, gone.
func (e *Element) SendEOS() error {
	if e == nil || e.ptr == 0 {
		return fmt.Errorf("gst: no pipeline")
	}
	newEOS, err := dlsym("gst_event_new_eos")
	if err != nil {
		return err
	}
	sendEvent, err := dlsym("gst_element_send_event")
	if err != nil {
		return err
	}
	evt, _, _ := purego.SyscallN(newEOS)
	if evt == 0 {
		return fmt.Errorf("gst: cannot create the end-of-stream event")
	}
	// gst_element_send_event takes ownership of the event.
	if ret, _, _ := purego.SyscallN(sendEvent, e.ptr, evt); ret == 0 {
		return fmt.Errorf("gst: the pipeline refused the end-of-stream event")
	}

	return nil
}

// SetArg sets a property from its string form.
//
// GObject properties are a varargs API, which purego cannot call: a double
// travels in a floating-point register, not in an integer one.
// gst_util_set_object_arg takes the value as text, which is what a caller that
// knows the property wants — "volume" to "0.4", an enum to its name.
func (e *Element) SetArg(name, value string) error {
	if e == nil || e.ptr == 0 {
		return fmt.Errorf("gst: no element")
	}
	addr, err := dlsym("gst_util_set_object_arg")
	if err != nil {
		return err
	}
	cname, cvalue := cstring(name), cstring(value)
	purego.SyscallN(addr, e.ptr, uintptr(unsafe.Pointer(&cname[0])), uintptr(unsafe.Pointer(&cvalue[0])))
	runtime.KeepAlive(cname)
	runtime.KeepAlive(cvalue)

	return nil
}

// FactoryName returns the name of the factory that created the element, for
// example "jpegenc" or "pngenc".
//
// A caller that only knows the element name "fyne-imageencoder" has no way to
// tell two encoders apart, and they do not share their quality property: jpegenc
// has "quality", pngenc has "compression-level".
func (e *Element) FactoryName() (string, error) {
	if e == nil || e.ptr == 0 {
		return "", fmt.Errorf("gst: no element")
	}
	getFactory, err := dlsym("gst_element_get_factory")
	if err != nil {
		return "", err
	}
	getName, err := dlsym("gst_object_get_name")
	if err != nil {
		return "", err
	}
	factory, _, _ := purego.SyscallN(getFactory, e.ptr)
	if factory == 0 {
		return "", fmt.Errorf("gst: the element has no factory")
	}
	name, _, _ := purego.SyscallN(getName, factory)
	if name == 0 {
		return "", fmt.Errorf("gst: the factory has no name")
	}

	return gostring(*(**byte)(unsafe.Pointer(&name))), nil
}
