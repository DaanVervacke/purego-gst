package gst

import "runtime"

// The shared objects have a different name on every platform, and some
// installers keep them in a directory the dynamic loader does not search. The
// lists below are tried in order: the plain name first, so that an environment
// that is already configured (LD_LIBRARY_PATH, DYLD_FALLBACK_LIBRARY_PATH,
// PATH) keeps working, then the absolute paths the official installers and
// Homebrew use.
//
// Nothing else in the binding is platform specific: purego.Dlopen maps to
// LoadLibrary on Windows and to dlopen elsewhere, and both accept a full path.

// darwinLibraryDirs are the directories the macOS installers use:
//   - Homebrew on Apple silicon and on Intel;
//   - the official GStreamer framework, which does not install anything on the
//     loader path on purpose (a signed application must embed it).
var darwinLibraryDirs = []string{
	"/opt/homebrew/lib",
	"/usr/local/lib",
	"/Library/Frameworks/GStreamer.framework/Versions/1.0/lib",
}

// gstreamerLibraryNames returns the candidates for libgstreamer.
func gstreamerLibraryNames() []string {
	switch runtime.GOOS {
	case "windows":
		// MSVC installers drop the "lib" prefix, MinGW builds keep it.
		return []string{"gstreamer-1.0-0.dll", "libgstreamer-1.0-0.dll"}
	case "darwin":
		return expandDarwin("libgstreamer-1.0.0.dylib", "libgstreamer-1.0.dylib")
	default:
		return []string{"libgstreamer-1.0.so.0", "libgstreamer-1.0.so"}
	}
}

// gstappLibraryNames returns the candidates for libgstapp, the appsink API.
func gstappLibraryNames() []string {
	switch runtime.GOOS {
	case "windows":
		return []string{"gstapp-1.0-0.dll", "libgstapp-1.0-0.dll"}
	case "darwin":
		return expandDarwin("libgstapp-1.0.0.dylib", "libgstapp-1.0.dylib")
	default:
		return []string{"libgstapp-1.0.so.0", "libgstapp-1.0.so"}
	}
}

// gobjectLibraryNames returns the candidates for libgobject, used to read the
// properties through a GValue.
func gobjectLibraryNames() []string {
	switch runtime.GOOS {
	case "windows":
		return []string{"gobject-2.0-0.dll", "libgobject-2.0-0.dll"}
	case "darwin":
		return expandDarwin("libgobject-2.0.0.dylib", "libgobject-2.0.dylib")
	default:
		return []string{"libgobject-2.0.so.0", "libgobject-2.0.so"}
	}
}

// expandDarwin puts the bare names first, then the same names in the directories
// the macOS installers use.
func expandDarwin(names ...string) []string {
	all := append([]string(nil), names...)
	for _, dir := range darwinLibraryDirs {
		for _, name := range names {
			all = append(all, dir+"/"+name)
		}
	}

	return all
}
