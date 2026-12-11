package gst

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// The appsink API lives in its own library: libgstapp, not libgstreamer. It is
// opened separately, and only when a caller actually pulls a sample.
var (
	appOnce   sync.Once
	appHandle uintptr
	appErr    error
)

func dlsymApp(name string) (uintptr, error) {
	appOnce.Do(func() {
		var errs []error
		for _, soname := range gstappLibraryNames() {
			handle, err := openLibrary(soname)
			if err == nil {
				appHandle = handle

				return
			}
			errs = append(errs, err)
		}
		appErr = fmt.Errorf("gst: cannot open libgstapp: %w", errors.Join(errs...))
	})
	if appErr != nil {
		return 0, appErr
	}
	addr, err := lookupSymbol(appHandle, name)
	if err != nil {
		return 0, fmt.Errorf("gst: %s: %w", name, err)
	}

	return addr, nil
}

// mapInfo mirrors GstMapInfo. The layout is the one of GStreamer 1.20 and
// later; it is spelled out instead of being guessed, because a wrong offset
// here reads a buffer that is not there.
type mapInfo struct {
	memory   uintptr
	flags    int32
	_        int32
	data     *byte
	size     uintptr
	maxsize  uintptr
	userData [4]uintptr
	reserved [4]uintptr
}

// Sample is a decoded buffer handed over by an appsink. Its bytes are copied
// into Go memory: the caller never holds a pointer into GStreamer's buffers.
type Sample struct {
	ptr  uintptr
	data []byte
}

// PullSample takes the next sample, waiting at most one second. It returns
// (nil, nil) when the pipeline has nothing to give, which is what an ended
// stream looks like from here.
func (e *Element) PullSample() (*Sample, error) {
	addr, err := dlsymApp("gst_app_sink_pull_sample")
	if err != nil {
		return nil, err
	}
	ptr, _, _ := purego.SyscallN(addr, e.ptr)
	if ptr == 0 {
		return nil, nil
	}

	sample := &Sample{ptr: ptr}
	if err := sample.mapBuffer(); err != nil {
		sample.Close()

		return nil, err
	}

	return sample, nil
}

// mapBuffer reads the bytes of a pulled sample. The buffer APIs are core
// libgstreamer symbols: unix dlsym would find them through the gstapp handle's
// dependencies, but GetProcAddress searches one DLL only, so they are resolved
// through the libgstreamer handle.
func (s *Sample) mapBuffer() error {
	getBuffer, err := dlsym("gst_sample_get_buffer")
	if err != nil {
		return err
	}
	buf, _, _ := purego.SyscallN(getBuffer, s.ptr)
	if buf == 0 {
		return nil
	}

	mapAddr, err := dlsym("gst_buffer_map")
	if err != nil {
		return err
	}
	unmapAddr, err := dlsym("gst_buffer_unmap")
	if err != nil {
		return err
	}

	var info mapInfo
	// 1 is GST_MAP_READ.
	ok, _, _ := purego.SyscallN(mapAddr, buf, uintptr(unsafe.Pointer(&info)), 1)
	if ok == 0 {
		return fmt.Errorf("gst: cannot map the sample buffer")
	}
	if info.data != nil && info.size > 0 {
		s.data = append([]byte(nil), unsafe.Slice(info.data, info.size)...)
	}
	purego.SyscallN(unmapAddr, buf, uintptr(unsafe.Pointer(&info)))

	return nil
}

// Bytes returns the decoded samples, little-endian.
func (s *Sample) Bytes() []byte {
	if s == nil {
		return nil
	}

	return s.data
}

// Close releases the sample.
func (s *Sample) Close() {
	if s == nil || s.ptr == 0 {
		return
	}
	if addr, err := dlsym("gst_sample_unref"); err == nil {
		purego.SyscallN(addr, s.ptr)
	}
	s.ptr = 0
}

// GetByName returns a named element of the pipeline, with its own reference.
// An appsink has to be reached this way: gst_parse_launch gives back the
// pipeline, and pulling from a pipeline is not pulling from a sink.
func (e *Element) GetByName(name string) (*Element, error) {
	addr, err := dlsym("gst_bin_get_by_name")
	if err != nil {
		return nil, err
	}
	cname := cstring(name)
	ptr, _, _ := purego.SyscallN(addr, e.ptr, uintptr(unsafe.Pointer(&cname[0])))
	runtime.KeepAlive(cname)
	if ptr == 0 {
		return nil, fmt.Errorf("gst: no element named %q", name)
	}

	return &Element{ptr: ptr}, nil
}
