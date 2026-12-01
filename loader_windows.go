//go:build windows

package gst

import "syscall"

// openLibrary loads a DLL. purego has no Dlopen on Windows: the standard
// library already wraps LoadLibrary, and GetProcAddress for the symbols.
//
// LoadLibrary searches the directory of the executable and then PATH, which is
// where the GStreamer installer expects its "bin" directory to be.
func openLibrary(name string) (uintptr, error) {
	handle, err := syscall.LoadLibrary(name)
	if err != nil {
		return 0, err
	}

	return uintptr(handle), nil
}

// lookupSymbol resolves a symbol in a DLL opened by openLibrary.
func lookupSymbol(handle uintptr, name string) (uintptr, error) {
	address, err := syscall.GetProcAddress(syscall.Handle(handle), name)
	if err != nil {
		return 0, err
	}

	return address, nil
}
