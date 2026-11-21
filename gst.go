// Package gst is a cgo-free binding for GStreamer, opened at run time.
//
// It covers building a pipeline from its description, driving its state, reading
// its bus, and pulling decoded samples from an appsink: see docs/DESIGN.md for
// the list and the reasons.
package gst

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// sonames are tried in order. The versioned object is the one a distribution
// installs; the plain .so is the development symlink, which only exists when
// the -devel package is present.
var sonames = []string{
	"libgstreamer-1.0.so.0",
	"libgstreamer-1.0.so",
}

var (
	openOnce sync.Once
	handle   uintptr
	openErr  error

	initOnce sync.Once
	initErr  error
)

// Available reports whether libgstreamer could be opened. It is cheap, it is
// idempotent, and it says nothing about plugins: those are only known when a
// pipeline is parsed.
func Available() bool {
	return open() == nil
}

func open() error {
	openOnce.Do(func() {
		var errs []error
		for _, name := range sonames {
			h, err := purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err == nil {
				handle = h

				return
			}
			errs = append(errs, err)
		}
		openErr = fmt.Errorf("gst: cannot open libgstreamer: %w", errors.Join(errs...))
	})

	return openErr
}

// dlsym resolves a symbol at call time. A symbol a newer GStreamer added is
// then an error for the caller that needs it, instead of a panic at start-up
// for everybody.
func dlsym(name string) (uintptr, error) {
	if err := open(); err != nil {
		return 0, err
	}
	addr, err := purego.Dlsym(handle, name)
	if err != nil {
		return 0, fmt.Errorf("gst: %s: %w", name, err)
	}

	return addr, nil
}

// Init initialises GStreamer. It is safe to call several times; the work is
// done once. Calling any other function without Init is not an error: the
// binding inits on demand, because a caller that only asks for the version
// should not pay for the plugin registry.
func Init() error {
	initOnce.Do(func() {
		addr, err := dlsym("gst_init")
		if err != nil {
			initErr = err

			return
		}
		// nil argc/argv: we do not parse the command line, the application owns it.
		purego.SyscallN(addr, 0, 0)
	})

	return initErr
}

// Version returns the runtime version of GStreamer. It initialises the library
// if that has not happened yet.
func Version() (major, minor, micro int, err error) {
	if err = Init(); err != nil {
		return 0, 0, 0, err
	}
	addr, err := dlsym("gst_version")
	if err != nil {
		return 0, 0, 0, err
	}
	// gst_version takes four pointers: major, minor, micro and nano.
	var major32, minor32, micro32, nano uint32
	purego.SyscallN(addr,
		uintptr(unsafe.Pointer(&major32)), uintptr(unsafe.Pointer(&minor32)),
		uintptr(unsafe.Pointer(&micro32)), uintptr(unsafe.Pointer(&nano)))

	return int(major32), int(minor32), int(micro32), nil
}
