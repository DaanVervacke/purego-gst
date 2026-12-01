# gst-purego

A cgo-free binding for [GStreamer](https://gstreamer.freedesktop.org/), loaded at
run time with [purego](https://github.com/ebitengine/purego), in the same spirit
as [gtk4-purego](https://gitlab.com/metal3d/gtk4-purego).

The binding is deliberately small: it covers building a pipeline from its
description, driving its state, reading its bus, moving the cursor, reading
properties, and pulling decoded samples from an `appsink` — not every GStreamer
API. `docs/DESIGN.md` lists the functions that are in scope and the decisions
behind them.

```go
gst.Init()
pipeline, err := gst.ParseLaunch("pipewiresrc ! audioconvert ! opusenc ! oggmux ! filesink location=note.ogg")
if err != nil {
    return err
}
defer pipeline.Close()

if err := pipeline.SetState(gst.StatePlaying); err != nil {
    return err
}
defer pipeline.SetState(gst.StateNull)
```

## Rules

- **No cgo.** `CGO_ENABLED=0` is pinned by the Makefile; the library is opened
  with `purego.Dlopen` and its symbols are resolved lazily.
- **A missing library is not a crash.** `gst.Available()` reports whether
  GStreamer could be loaded; a caller that only plays media keeps working
  without it.
- **One C function, one Go function.** No clever wrapper layers: the generated
  and hand-written names mirror the C ones, like the GTK binding does.
- **Nothing here knows about GTK.** The pipeline is a string built by the
  caller; this package returns errors, it does not open dialogs.
- **No build tag, no plugin.** GStreamer plugins are loaded by GStreamer
  itself; the binding never guesses which ones are installed.

## Build and test

```sh
make check          # build, vet, lint, tests
make test           # tests only: they skip when libgstreamer is absent
```

The tests need `gstreamer1` and a couple of plugins
(`gst-plugins-base`, `gst-plugins-good`, `gst-plugins-bad` for `opusenc`):

```sh
sudo dnf install gstreamer1 gstreamer1-plugins-base gstreamer1-plugins-good \
                 gstreamer1-plugins-bad-free
```

## Related projects

[gtk4-purego](https://gitlab.com/metal3d/gtk4-purego) is the GTK4 binding this
project is modelled on. The two divide the work: `gtk4-purego` owns the window
and its widgets, `gst-purego` runs the pipeline, and neither imports the other.
An application that needs both depends on both and keeps the rendering between
them — for example by pulling samples from an `appsink`.

## Licence

MIT, like the GTK binding.
