package gst

import (
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// MessageType mirrors GstMessageType, only the bits the binding reacts to.
type MessageType uint32

// The values are GStreamer's own: EOS, ERROR, WARNING, INFO, TAG, BUFFERING
// and STATE_CHANGED, in that order. STATE_CHANGED is bit 6, not bit 3 — the
// binding had it on INFO, so a caller waiting for the pipeline to play never
// saw it and fell back on a timeout.
const (
	MessageUnknown      MessageType = 0
	MessageEOS          MessageType = 1 << 0
	MessageError        MessageType = 1 << 1
	MessageTag          MessageType = 1 << 4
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
	if m == nil || m.ptr == 0 {
		return MessageUnknown
	}
	// GstMessage embeds a GstMiniObject, and its own GstMessageType field
	// follows it. Reading offset 0 returned the mini-object GType, which is the
	// same for every message: the type looked random and a switch on it never
	// matched. GStreamer keeps this layout since 1.20.
	message := *(*unsafe.Pointer)(unsafe.Pointer(&m.ptr))
	kind := *(*uint32)(unsafe.Add(message, miniObjectSize))

	return MessageType(kind)
}

// gstMiniObject mirrors GstMiniObject up to the field that follows it in
// GstMessage. Its size is the offset of GstMessageType: 64 bytes where pointers
// are 64-bit, 36 where they are 32-bit.
type gstMiniObject struct {
	gtype       uintptr
	refcount    int32
	lockstate   int32
	flags       uint32
	copy        uintptr
	dispose     uintptr
	free        uintptr
	privUint    uint32
	privPointer uintptr
}

// miniObjectSize is sizeof(GstMiniObject). It is computed from the mirror
// struct rather than hardcoded, because the padding differs with the pointer
// size.
var miniObjectSize = unsafe.Sizeof(gstMiniObject{})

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

// ParseTag reads a string tag (a title, an artist, a genre...) out of a
// MessageTag. The second result reports whether the tag was present: a stream
// without a title is not an error.
func (m *Message) ParseTag(name string) (string, bool, error) {
	if m == nil || m.ptr == 0 {
		return "", false, fmt.Errorf("gst: no message")
	}
	parseAddr, err := dlsym("gst_message_parse_tag")
	if err != nil {
		return "", false, err
	}
	getAddr, err := dlsym("gst_tag_list_get_string")
	if err != nil {
		return "", false, err
	}
	unrefAddr, err := dlsym("gst_tag_list_unref")
	if err != nil {
		return "", false, err
	}

	var list uintptr
	purego.SyscallN(parseAddr, m.ptr, uintptr(unsafe.Pointer(&list)))
	if list == 0 {
		return "", false, nil
	}
	defer purego.SyscallN(unrefAddr, list)

	cname := cstring(name)
	var value *byte
	ok, _, _ := purego.SyscallN(getAddr, list, uintptr(unsafe.Pointer(&cname[0])), uintptr(unsafe.Pointer(&value)))
	runtime.KeepAlive(cname)
	if ok == 0 || value == nil {
		return "", false, nil
	}

	text := gostring(value)
	if freeAddr, err := dlsym("g_free"); err == nil {
		purego.SyscallN(freeAddr, uintptr(unsafe.Pointer(value)))
	}

	return text, true, nil
}
