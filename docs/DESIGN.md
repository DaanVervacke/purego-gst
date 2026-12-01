# Design

A cgo-free binding for [GStreamer](https://gstreamer.freedesktop.org/). It is
written in the same spirit as
[`gtk4-purego`](https://gitlab.com/metal3d/gtk4-purego) — shared object opened at
run time with [purego](https://github.com/ebitengine/purego), symbols resolved
when first needed, no C linked at build time — but it is about GStreamer and
nothing else.

The goal is not to mirror every GStreamer API. It is to make the part a Go
program actually uses reachable without cgo: build a pipeline from a
description, drive its state, read its errors and end-of-stream from the bus,
and pull decoded samples when the program wants the data rather than a file or a
device.

## One library, one binding

GStreamer has its own GIR, its own ABI, its own release cycle and its own plugin
registry. Keeping it in its own module means this binding depends on GStreamer,
not on a toolkit or an application: a program that needs media imports one
module, and the API stops at the media boundary.

The module is also useful to anything that shells out to `gst-launch-1.0` today
— a recorder, a player, a transcoder, a visualiser — which can describe the same
pipeline in Go and get its data and errors back as values.

## Scope

### Core, from `libgstreamer-1.0.so.0`

| symbol | why |
| --- | --- |
| `gst_init` | once, lazily, on first use |
| `gst_version` | log line, bug reports |
| `gst_parse_launch` | the pipeline builder: the caller writes the description |
| `gst_element_set_state` | play, stop, pause |
| `gst_element_get_state` | wait for the asynchronous change to settle |
| `gst_element_query_position` / `gst_element_query_duration` | where the stream is, how long it is |
| `gst_element_seek_simple` | move the cursor |
| `gst_bin_get_by_name` | reach a named element, typically an `appsink` |
| `gst_element_get_factory`, `gst_object_get_name` | tell `jpegenc` from `pngenc` |
| `gst_element_get_bus` | errors, warnings and end-of-stream |
| `gst_bus_timed_pop_filtered` | waits with a timeout, so a UI thread is never stuck |
| `gst_message_parse_error` | turn a bus message into a Go error |
| `gst_message_parse_tag`, `gst_tag_list_get_string` | the title of a stream |
| `gst_message_unref`, `gst_object_unref`, `gst_sample_unref` | release what was handed to us |
| `g_error_free`, `g_free` | give a `GError` or a tag string back to GLib |

### Properties, from `libgobject-2.0.so.0`

| symbol | why |
| --- | --- |
| `g_object_get_property` | read a property: the varargs `g_object_get` cannot be called from Go |
| `g_value_init`, `g_value_unset`, `g_value_get_*` | the GValue that carries the answer |
| `g_type_from_name` | the GType of "gfloat", "gboolean"... without hardcoding numbers |

Writing a property does not need GObject: `gst_util_set_object_arg` takes the
value in its text form.

### Samples, from `libgstapp-1.0.so.0`

| symbol | why |
| --- | --- |
| `gst_app_sink_pull_sample` | take a decoded buffer out of an `appsink` |
| `gst_sample_get_buffer` | get the buffer the sample wraps |
| `gst_buffer_map` / `gst_buffer_unmap` | read the bytes, then unmap |
| `gst_sample_unref` | release the sample |

`libgstapp` is a separate shared object, so it is opened separately and only
when a caller pulls a sample: a program that never touches an `appsink` does not
need the library installed.

### Deliberately not bound

The plugin registry, pad and caps introspection, `GstStructure` / `GstCaps`
getters, the editing services, and the GLib main loop. A caller that needs to
enumerate devices, negotiate caps by hand, or build dynamic pipelines is writing
GStreamer, not using this binding. The same applies to `GstBuffer` and
`GstSample` beyond the pull path: the bytes are copied into Go memory and the C
object is released before `PullSample` returns, so no GStreamer pointer outlives
the call.

## The one struct that is read directly

`GstMessageType` has no accessor: `GST_MESSAGE_TYPE` is a macro over the struct,
and the field sits after the `GstMiniObject` that every message embeds. The
binding mirrors `GstMiniObject` to compute the offset (64 bytes where pointers
are 64-bit, 36 where they are 32-bit) instead of hardcoding it. This is the only
place where a C layout leaks into the binding, and it is covered by a test that
checks a known message reports the type it was filtered on.

GStreamer has kept that layout since 1.20. Reading offset 0 — what the first
version of the binding did — returns the mini-object `GType`, which is identical
for every message: a `switch` on it silently matched nothing.

## Shapes

- Elements and buses are `*Element` and `*Bus` wrapping a `uintptr`, with a
  `Close` that unrefs exactly once. No `runtime.SetFinalizer`: a leaked pipeline
  keeps the microphone open, which must be visible, not silently cleaned up.
- Loading is behind `openLibrary` / `lookupSymbol` (`loader_unix.go`,
  `loader_windows.go`): purego has `Dlopen` everywhere except Windows, where the
  standard library already wraps `LoadLibrary` and `GetProcAddress`. The
  candidate names, and the absolute paths the macOS installers use, live in
  `library.go`.
- A float property is read from the `GValue` storage rather than through
  `g_value_get_float`: its result comes back in a floating-point register, which
  `SyscallN` cannot read on Windows.
- `ParseLaunch` takes a `GError**`. We allocate a `GError*`, read `domain`,
  `code` and `message`, free it with `g_error_free`, and return a Go error — the
  C detail never escapes.
- A missing plugin is a `*MissingPluginError`, not a string: the caller must be
  able to tell "install the package that ships `opusenc`" from "fix that typo in
  the description".
- A `Sample` owns a copy of the bytes. `Bytes()` returns a plain `[]byte`;
  `Close()` unrefs the `GstSample`.
- States are a Go `State` type with the four C values, so `SetState` cannot be
  called with an arbitrary int.
- Timeouts are `time.Duration`, converted to nanoseconds.

## Failure

- `Available()` is cheap and idempotent. It reports whether the shared object
  could be opened, not whether a pipeline can run: missing plugins only show up
  when `gst_parse_launch` or the state change fails, and the error carries
  GStreamer's message.
- A symbol missing from the installed library is an error at call time, never a
  panic at init: distributions ship GStreamer 1.18 to 1.28 and a newer symbol
  must not stop an application from starting.
- `SetState` is asynchronous, as it is in C. Callers that need to know when the
  pipeline is really running wait on the bus; the binding does not hide that.

## Pipelines are strings

The binding has no opinion about what the application does with them. A
description is passed through to GStreamer, and the same three calls drive all
of them:

```go
gst.Init()
pipeline, err := gst.ParseLaunch("pipewiresrc ! audioconvert ! opusenc ! oggmux ! filesink location=note.ogg")
// ...
pipeline, err := gst.ParseLaunch("videotestsrc ! autovideosink")
// ...
pipeline, err := gst.ParseLaunch("audiotestsrc ! audioconvert ! audio/x-raw,format=S16LE ! appsink name=sink")
```

The last one is how an application gets the audio itself, for a waveform, a
level meter or an encoder of its own: `pipeline.GetByName("sink")`, then
`PullSample` and `Bytes`.

## Tests

They skip when `libgstreamer-1.0.so.0` is missing, so the module stays testable
on a bare machine. The real tests cover loading, parsing, state changes, the
bus, and pulling samples from an `appsink`, without touching a microphone or a
device that may be absent.
