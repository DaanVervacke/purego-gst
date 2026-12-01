package gst

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// GObject properties are a varargs API: a double travels in a floating-point
// register, not in an integer one, so purego cannot call g_object_set /
// g_object_get directly. Writing goes through SetArg, which takes the value in
// its text form; reading needs a GValue and lives here.
//
// GValue is a plain struct with a stable layout: a GType (pointer-sized) and two
// pointer-sized words of payload. It is spelled out instead of guessed, because
// a wrong offset here reads a value that is not there.

// gValue mirrors GValue. The payload union holds at least two 64-bit members
// (gdouble, gint64), hence [2]uint64: 16 bytes on i386, 24 on amd64.
type gValue struct {
	gType uintptr
	data  [2]uint64
}

var (
	gobjectOnce   sync.Once
	gobjectHandle uintptr
	gobjectErr    error
)

// dlsymGObject resolves a symbol of libgobject. The properties themselves are
// defined by whoever registered them, but the generic accessor is GObject's.
func dlsymGObject(name string) (uintptr, error) {
	gobjectOnce.Do(func() {
		var errs []error
		for _, soname := range []string{"libgobject-2.0.so.0", "libgobject-2.0.so"} {
			handle, err := purego.Dlopen(soname, purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err == nil {
				gobjectHandle = handle

				return
			}
			errs = append(errs, err)
		}
		gobjectErr = fmt.Errorf("gst: cannot open libgobject: %w", errors.Join(errs...))
	})
	if gobjectErr != nil {
		return 0, gobjectErr
	}
	addr, err := purego.Dlsym(gobjectHandle, name)
	if err != nil {
		return 0, fmt.Errorf("gst: %s: %w", name, err)
	}

	return addr, nil
}

// gTypeFromName asks GObject for the GType registered under that name ("gfloat",
// "gboolean", "gint", "gchararray"...). Using names keeps the magic numbers out
// of the binding; the lookup runs on property reads, not per frame.
func gTypeFromName(name string) (uintptr, error) {
	addr, err := dlsymGObject("g_type_from_name")
	if err != nil {
		return 0, err
	}
	cname := cstring(name)
	gtype, _, _ := purego.SyscallN(addr, uintptr(unsafe.Pointer(&cname[0])))
	runtime.KeepAlive(cname)
	if gtype == 0 {
		return 0, fmt.Errorf("gst: unknown GType %q", name)
	}

	return gtype, nil
}

// readProperty copies a property into a GValue. The caller must call unset on
// the result: a GValue holding a string or an object owns a reference.
func (e *Element) readProperty(name, typeName string) (*gValue, error) {
	if e == nil || e.ptr == 0 {
		return nil, fmt.Errorf("gst: no element")
	}
	gtype, err := gTypeFromName(typeName)
	if err != nil {
		return nil, err
	}
	initAddr, err := dlsymGObject("g_value_init")
	if err != nil {
		return nil, err
	}
	getAddr, err := dlsymGObject("g_object_get_property")
	if err != nil {
		return nil, err
	}

	value := &gValue{}
	purego.SyscallN(initAddr, uintptr(unsafe.Pointer(value)), gtype)

	cname := cstring(name)
	purego.SyscallN(getAddr, e.ptr, uintptr(unsafe.Pointer(&cname[0])), uintptr(unsafe.Pointer(value)))
	runtime.KeepAlive(cname)

	return value, nil
}

// unset gives the GValue back to GObject. Not calling it leaks whatever the
// value holds, which is a reference to an object for an object property.
func (v *gValue) unset() {
	if v == nil {
		return
	}
	if addr, err := dlsymGObject("g_value_unset"); err == nil {
		purego.SyscallN(addr, uintptr(unsafe.Pointer(v)))
	}
}

// GetFloat reads a float or double property, for example the "volume",
// "brightness" or "saturation" of an element.
func (e *Element) GetFloat(name string) (float64, error) {
	value, err := e.readProperty(name, "gfloat")
	if err != nil {
		return 0, err
	}
	defer value.unset()

	get, err := gValueGetFloat()
	if err != nil {
		return 0, err
	}

	return float64(get(value)), nil
}

// GetBool reads a boolean property, for example the "mute" of a volume element.
func (e *Element) GetBool(name string) (bool, error) {
	value, err := e.readProperty(name, "gboolean")
	if err != nil {
		return false, err
	}
	defer value.unset()

	addr, err := dlsymGObject("g_value_get_boolean")
	if err != nil {
		return false, err
	}
	result, _, _ := purego.SyscallN(addr, uintptr(unsafe.Pointer(value)))

	return result != 0, nil
}

// GetInt reads an integer property.
func (e *Element) GetInt(name string) (int, error) {
	value, err := e.readProperty(name, "gint")
	if err != nil {
		return 0, err
	}
	defer value.unset()

	addr, err := dlsymGObject("g_value_get_int")
	if err != nil {
		return 0, err
	}
	result, _, _ := purego.SyscallN(addr, uintptr(unsafe.Pointer(value)))

	return int(int32(result)), nil
}

// GetString reads a string property, for example the "location" of a filesrc.
// The text is copied into Go memory before the GValue is released.
func (e *Element) GetString(name string) (string, error) {
	value, err := e.readProperty(name, "gchararray")
	if err != nil {
		return "", err
	}
	defer value.unset()

	addr, err := dlsymGObject("g_value_get_string")
	if err != nil {
		return "", err
	}
	result, _, _ := purego.SyscallN(addr, uintptr(unsafe.Pointer(value)))
	if result == 0 {
		return "", nil
	}

	return gostring(*(**byte)(unsafe.Pointer(&result))), nil
}

var (
	getFloatOnce sync.Once
	getFloatFunc func(*gValue) float32
	getFloatErr  error
)

// gValueGetFloat wraps g_value_get_float. Its result comes back in a
// floating-point register, which SyscallN does not read (it only captures the
// integer ones): RegisterFunc goes through libffi and handles it.
func gValueGetFloat() (func(*gValue) float32, error) {
	getFloatOnce.Do(func() {
		addr, err := dlsymGObject("g_value_get_float")
		if err != nil {
			getFloatErr = err

			return
		}
		// RegisterFunc panics on a signature it cannot map; that is a binding
		// bug, but it must not take the caller's process down.
		defer func() {
			if r := recover(); r != nil {
				getFloatErr = fmt.Errorf("gst: g_value_get_float: %v", r)
			}
		}()
		purego.RegisterFunc(&getFloatFunc, addr)
	})

	return getFloatFunc, getFloatErr
}
