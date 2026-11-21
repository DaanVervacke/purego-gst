package gst

import (
	"unsafe"

	"github.com/ebitengine/purego"
)

// gError mirrors the head of GError: domain, code, message. The struct is
// allocated by GStreamer, so we only read it and hand it back to g_error_free.
type gError struct {
	domain uint32
	code   int32
	msg    *byte
}

func (e *gError) messageText() string {
	if e == nil || e.msg == nil {
		return ""
	}

	return gostring(e.msg)
}

// free gives the error back to GLib. Leaking it would be a slow leak on every
// bad pipeline, which is exactly the path a user hits while typing one.
func (e *gError) free() {
	if e == nil {
		return
	}
	addr, err := dlsym("g_error_free")
	if err != nil {
		return
	}
	purego.SyscallN(addr, uintptr(unsafe.Pointer(e)))
}

// cstring copies text into a NUL-terminated Go byte slice. GStreamer only
// reads it during the call, so the caller keeps it alive with
// runtime.KeepAlive instead of handing C an allocation to free.
func cstring(text string) []byte {
	return append([]byte(text), 0)
}

// gostring copies a NUL-terminated C string into Go memory.
func gostring(ptr *byte) string {
	if ptr == nil {
		return ""
	}
	length := 0
	for *(*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(ptr)) + uintptr(length))) != 0 {
		length++
	}

	return string(unsafe.Slice(ptr, length))
}
