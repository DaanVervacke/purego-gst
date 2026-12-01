//go:build !windows

package gst

import "github.com/ebitengine/purego"

// openLibrary loads a shared object. On the Unix-like systems purego hands the
// name to dlopen, which is what makes LD_LIBRARY_PATH and
// DYLD_FALLBACK_LIBRARY_PATH work.
func openLibrary(name string) (uintptr, error) {
	return purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_GLOBAL)
}

// lookupSymbol resolves a symbol in a library opened by openLibrary.
func lookupSymbol(handle uintptr, name string) (uintptr, error) {
	return purego.Dlsym(handle, name)
}
