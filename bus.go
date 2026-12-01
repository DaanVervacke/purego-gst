package gst

import (
	"fmt"
	"time"

	"github.com/ebitengine/purego"
	"unsafe"
)

// MessageType mirrors GstMessageType, only the bits the binding reacts to.
type MessageType uint32

// The values are GStreamer's own: EOS, ERROR, WARNING, INFO, TAG, BUFFERING
// and STATE_CHANGED, in that order. STATE_CHANGED is bit 6, not bit 3 — the
// binding had it on INFO, so a caller waiting for the pipeline to play never
// saw it and fell back on a timeout.
const (
	MessageEOS          MessageType = 1 << 0
	MessageError        MessageType = 1 << 1
	MessageStateChanged MessageType = 1 << 6
)

// Bus carries the pipeline's diagnostics: an element that cannot open the
// microphone reports it there, not in the return value of SetState.
type Bus struct {
	ptr uintptr
}

// Message is one bus message. It is released by Message.Close.
type Message struct {
	ptr uintptr
}

// GetBus returns the bus of the pipeline. It is owned by the pipeline and must
// not be unreffed separately.
func (e *Element) GetBus() (*Bus, error) {
	addr, err := dlsym("gst_element_get_bus")
	if err != nil {
		return nil, err
	}
	ptr, _, _ := purego.SyscallN(addr, e.ptr)
	if ptr == 0 {
		return nil, fmt.Errorf("gst: the pipeline has no bus")
	}

	return &Bus{ptr: ptr}, nil
}

// TimedPopFiltered waits for a message of one of the given types. A zero
// timeout blocks forever; the binding always passes a timeout so a caller can
// keep its UI responsive.
func (b *Bus) TimedPopFiltered(timeout time.Duration, types MessageType) (*Message, error) {
	addr, err := dlsym("gst_bus_timed_pop_filtered")
	if err != nil {
		return nil, err
	}
	ptr, _, _ := purego.SyscallN(addr, b.ptr, uintptr(timeout.Nanoseconds()), uintptr(types))
	if ptr == 0 {
		return nil, nil
	}

	return &Message{ptr: ptr}, nil
}

// Type reports what kind of message this is.
func (m *Message) Type() MessageType {
	// gst_message_type is a macro over the GstMessage struct: the type field
	// is the first member. The pointer is stored as a uintptr, so it is read
	// back through its storage instead of being converted directly, which
	// go vet rejects.
	message := *(*unsafe.Pointer)(unsafe.Pointer(&m.ptr))
	kind := *(*uint32)(message)

	return MessageType(kind)
}

// ParseError returns the message an element posted with MessageError.
func (m *Message) ParseError() error {
	addr, err := dlsym("gst_message_parse_error")
	if err != nil {
		return err
	}
	var gerr *gError
	purego.SyscallN(addr, m.ptr, uintptr(unsafe.Pointer(&gerr)), 0)
	if gerr == nil {
		return fmt.Errorf("gst: the pipeline failed without a message")
	}
	detail := gerr.messageText()
	gerr.free()

	if name, ok := missingElement(detail); ok {
		return &MissingPluginError{Element: name, Detail: detail}
	}

	return fmt.Errorf("gst: %s", detail)
}

// Close releases the message.
func (m *Message) Close() {
	if m == nil || m.ptr == 0 {
		return
	}
	if addr, err := dlsym("gst_message_unref"); err == nil {
		purego.SyscallN(addr, m.ptr)
	}
	m.ptr = 0
}

// ParseStateChanged reads the states a MessageStateChanged carries.
//
// A pipeline reaches its state asynchronously, and a caller that waits for the
// microphone has to know when it is really playing: polling the bus for any
// message is not the same thing.
func (m *Message) ParseStateChanged() (old, current, pending State, err error) {
	addr, err := dlsym("gst_message_parse_state_changed")
	if err != nil {
		return 0, 0, 0, err
	}
	var from, to, next int32
	purego.SyscallN(addr, m.ptr,
		uintptr(unsafe.Pointer(&from)), uintptr(unsafe.Pointer(&to)), uintptr(unsafe.Pointer(&next)))

	return State(from), State(to), State(next), nil
}
