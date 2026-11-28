# jamb and Rune: hello-world comparison on Linux

This document compares jamb (Go) with Rune (Rust), the GPU UI framework from Anomaly that OpenCode (Rune), the rewrite of
the OpenCode desktop app, is built on. Rune is at [github.com/anomalyco/rune](https://github.com/anomalyco/rune) and the
app at [github.com/anomalyco/opencode-rune](https://github.com/anomalyco/opencode-rune). The first part measures the
same small app built with each, on one Linux machine running GNOME on Wayland: a window with a centered greeting and a
button that counts its clicks. It measures project size, binary size, build times, startup, idle CPU and memory.
[The two frameworks](#the-two-frameworks) compares their features, and
[What jamb could take from Rune](#what-jamb-could-take-from-rune) lists ideas from Rune and from the OpenCode app.

Unlike [the GPUI comparison](comparison-gpui.md), which ran on Windows, this one runs on Linux, where jamb's support
is experimental (see [Status](status.md)) and Rune's is one of its main desktop targets. Measured with
`scripts/compare-rune.py` on 2026-11-27, three runs per measurement. Results are shown as median [minimum–maximum].

## Summary

- **Startup.** Rune's window received its first frame 21.6 ms [19.9–25.8] after launch, and jamb's 25.6 ms [23.9–34.8]
  (15 warm launches each). The two apps don't draw with the same font by default: Rune uses Inter compiled into its
  binary and asks fontconfig for nothing at launch, while jamb asks fontconfig for the desktop's sans-serif font (Noto
  Sans, a variable font, on this machine). With Rune's Inter files registered as its UI font, jamb's first frame came
  in 16.9 ms [13.1–22.1], against Rune's 21.7 ms [20.6–25.4] in the same session. See
  [Fonts and startup](#fonts-and-startup), which also covers the font loading changes this comparison led to: before
  them, jamb's first frame took 35.6 ms.
- **Idle CPU.** Both were idle: in 60 s neither used more than about one 10 ms clock tick (0.03% of a core at most).
  jamb had 4.5 context switches per second and Rune 6.5.
- **Memory.** jamb used less memory: 53.0 MB [52.7–53.0] private and 98.0 MB [97.6–98.2] resident, against Rune's
  77.2 MB [76.8–77.5] and 117.1 MB [116.7–117.5]. Rune uses more GPU memory (23 MiB against 9 MiB). jamb has more
  threads (20 against 12), idle Go runtime threads that cost under 1 MB. Before jamb loaded only the compositor's Vulkan
  driver, its resident set was 129.6 MB; see [Memory and Vulkan drivers](#memory-and-vulkan-drivers).
- **Binary size.** jamb's stripped binary is 11.21 MB and Rune's is 35.20 MB. Unstripped, they are 15.71 MB and 44.28 MB.
- **Build time.** After a one-line change, jamb rebuilt in 0.23 s [0.21–0.23] and Rune in 3.81 s [3.80–3.91]. A clean
  build took 6.9 s [6.9–7.1] for jamb and 172.8 s [172.8–174.0], almost three minutes, for Rune.
- **Dependencies.** jamb's hello resolves 14 Go modules. Rune's resolves 440 packages in `Cargo.lock`.
- **Not measured.** Pointer movement and resizing were not measured: on Wayland, a script can't post input to another
  client's window or resize it without moving the real pointer.

<p>
  <img src="screenshots/comparison-rune-jamb-hello.png" alt="jamb's hello app" width="49%">
  <img src="screenshots/comparison-rune-rune-hello.png" alt="Rune's hello app" width="49%">
</p>

jamb's hello (left) and Rune's (right), drawn headless (`JAMB_SCRIPT` and `--snap`). The headless Rune shot uses its
dark theme at scale 2, shown here at half size; see [Caveats](#caveats) for how the two apps differ.

## Setup

| Item | Value |
|---|---|
| Machine | Intel Core i5-11600K (6 cores, 12 logical processors), NVIDIA GeForce RTX 3070 Ti (driver 620.70.06), 32 GB RAM |
| System | Bazzite 45 (Fedora Silverblue), Linux 7.3.3, GNOME Shell 51.1 on Wayland |
| jamb | Commit `9d5d40e` with the changes described in [Fonts and startup](#fonts-and-startup) and [Memory and Vulkan drivers](#memory-and-vulkan-drivers), Go 1.27.4; `examples/hello` built with `CGO_ENABLED=0` |
| Rune | Revision `3489337` of `dev`, Rust 1.100.0 (Homebrew; Rune pins 1.99.1); `rune-hello` built with `cargo build --release` and Rune's default features |
| Rune app | `rune-hello`, 26 lines, made by the script: a column filled with the theme's background, "Hello, world!" in `type_::TITLE`, and a button built from `row()` with `role("button")`, a hover colour and a counter |
| jamb app | `examples/hello`, 28 lines: the same content, with `ui.Button` |
| Displays | Two monitors at scale 1: the primary at 165 Hz, the other at 144 Hz. The windows opened where GNOME placed them |
| Window | 800 x 600 logical pixels |

## Method

- **Startup.** For each run, the binary is copied to a new directory and launched once, and that launch is discarded,
  so both apps start with the file in the page cache. It is then launched five more times. Each launch runs behind
  `scripts/wl-first-frame.py`, a Wayland proxy that passes every message and file descriptor through to the
  compositor and reads the app's requests. The time is from just before the app starts to the first
  `wl_surface.commit` on the window's surface after it attaches a buffer: the first frame the app hands to the
  compositor. It doesn't include the compositor putting that frame on the screen. jamb speaks Wayland in pure Go and
  Rune through libwayland, so `WAYLAND_DEBUG` would see only Rune; the proxy measures both the same way. In a test run,
  the proxy put jamb's first frame at 42.6 ms and jamb's own trace at 40.5 ms after process start.
- **Idle CPU and context switches.** The last warm launch stays open. After 8 s, the process's user and system time
  (`/proc/PID/stat`) and the sum of its threads' voluntary and involuntary context switches are read before and after
  60 s. GNOME focuses a new window, so this is the focused sample. Time is counted in 10 ms clock ticks.
- **Memory.** At the end of the idle sample: resident set, proportional set and private memory (clean plus dirty) from
  `/proc/PID/smaps_rollup`, the thread and file descriptor counts, and the GPU memory `nvidia-smi` reports for the
  process.
- **Binary size.** jamb with `-trimpath -ldflags="-s -w"` and with default flags. Rune's release binary as built and
  after `strip`.
- **Incremental builds.** Each run changes the app's main file twice and rebuilds once after each change: first a new
  text (`Hello, world N!`), then three added newlines. The file is restored byte for byte afterwards.
- **Clean builds.** An empty `GOCACHE` for jamb and an empty `CARGO_TARGET_DIR` for Rune, with the dependencies already
  downloaded. Both on the same disk.
- **Project size.** jamb: the non-test `.go` files of the jamb packages in `go list -deps` of the app, and
  `go list -m all` with `GOWORK=off`. Rune: the packages in `cargo metadata --locked`, and the `.rs` files under `src`
  of the Rune crates among them (Rust keeps unit tests in the same files, so these lines include tests).

## Results

Three runs each. Startup pools the fifteen warm launches; the other runtime figures have one value per run. The
runtime figures are from a third run of the script, on 2026-11-28, after jamb's font and Vulkan driver changes; the
build figures are from the first, on 2026-11-27, since the changes don't affect them (the later runs' incremental
builds agreed within 0.05 s).

### Runtime

| | jamb | Rune |
|---|---|---|
| First frame (ms) | 25.63 [23.89–34.80] | 21.56 [19.92–25.79] |
| Toplevel created (ms) | 4.86 [4.68–5.45] | 5.63 [5.18–5.92] |
| Idle CPU (% of one core, 60 s) | 0.02 [0.00–0.02] | 0.00 [0.00–0.03] |
| Idle context switches per second | 4.53 [4.53–4.53] | 6.53 [6.52–6.55] |
| Private memory (MB) | 52.95 [52.71–53.04] | 77.15 [76.75–77.48] |
| Proportional set (MB) | 60.86 [60.63–60.99] | 84.22 [83.77–84.56] |
| Resident set (MB) | 98.00 [97.55–98.18] | 117.14 [116.66–117.48] |
| Threads | 20 [20–20] | 12 [12–12] |
| File descriptors | 41 | 55 |
| GPU memory (MiB) | 9 | 23 |

### Builds and size

| | jamb | Rune |
|---|---|---|
| Binary, stripped (MB) | 11.21 | 35.20 |
| Binary, default flags or as built (MB) | 15.71 | 44.28 |
| Incremental build, text change (s) | 0.23 [0.21–0.23] | 3.81 [3.80–3.91] |
| Incremental build, whitespace change (s) | 0.21 [0.21–0.21] | 3.81 [3.81–3.82] |
| Clean build (s) | 6.89 [6.88–7.12] | 172.80 [172.79–173.96] |
| App source | 1 file, 28 lines | 1 file, 26 lines |
| Framework packages linked | 27 jamb packages, 98,471 lines without tests | 12 Rune crates, 570,560 lines with their unit tests |
| Dependencies resolved | 14 Go modules | 440 packages |

### Fonts and startup

The first run put jamb's first frame 14 ms behind Rune's, and `JAMB_TRACE=1` showed jamb waiting 13.9 ms for its
fonts. jamb sets up its text on a background thread while the window and GPU device are created, and the first frame
waits for it. Timed on its own, that setup took about 23 ms:

- about 8 ms to start fontconfig (`FcInit`) and 4 ms to look up the sans-serif and monospace faces and the emoji font;
- 3.4 ms to parse Noto Sans for the Regular weight, and about 3 ms more for each of Medium and Semibold, because each
  weight of a variable font parsed the whole file again (go-text reads every glyph outline when it parses a font).

It also showed that an app registering its own UI font with `app.Font("", ...)` still waited for fontconfig, and that
the weights it gave no face for were drawn in the system's font, so one window could mix two typefaces. Three changes
followed:

- **The system's fonts are looked up when text first needs them**, not when the text system is created. An app that
  registers its own UI font doesn't wait for fontconfig; the lookup runs on a background thread once the first window's
  text is ready, for the first text that falls back to a system font.
- **Registering a face of a built-in family replaces the whole family.** A weight the app gave no face for uses the
  nearest weight it gave, never the system's face.
- **A variable font is parsed once for all its weights.** Each weight gets its own shaping face, and the parsed tables
  are shared.

Font setup on its own, median of nine launches:

| | Before | After |
|---|---|---|
| Default (Noto Sans from fontconfig) | 22.9 ms | 16.8 ms |
| Inter registered as the UI font | 17.5 ms | 4.2 ms |

And the first frame, measured as in [Method](#method), three runs of five warm launches each in one session:

| App | First frame (ms) | Private memory (MB) |
|---|---|---|
| jamb, before the changes (first run) | 35.62 [33.70–40.16] | 76.1 |
| jamb, Noto Sans (default) | 28.16 [24.78–39.03] | 70.1 |
| jamb, Inter registered as the UI font | 16.89 [13.08–22.14] | 71.5 |
| Rune, Inter (default) | 21.73 [20.60–25.41] | 78.5 |

The Inter app is `examples/hello` with Rune's `Inter-Regular.ttf`, `Inter-Medium.ttf` and `Inter-SemiBold.ttf`
embedded and passed to `app.Font("", ...)`; it isn't part of the repository. Rune's private memory in this session was
3 MB above its first run's, which gives an idea of the noise between sessions.

### Memory and Vulkan drivers

After the font changes, jamb's resident set was still 12 MB above Rune's (129.6 MB against 117.8 MB). Grouping
`/proc/PID/smaps` by mapping showed where:

| Mapping | jamb before | Rune |
|---|---|---|
| NVIDIA driver libraries and `/dev/nvidiactl` | ~59 MB | ~70 MB (Rune also maps `libnvidia-rtcore`) |
| Mesa's lavapipe and Dozen drivers, and LLVM | ~28 MB (15 MB private) | none |
| The app binary | 8.7 MB | 23.5 MB |
| Heap and other anonymous memory | 18 MB | 14 MB |

The Vulkan loader opens every installed driver when an instance is created and keeps each one loaded. Fedora installs
Mesa's drivers for every GPU family; lavapipe, Mesa's software driver, links the 24 MB LLVM library. jamb never draws
with lavapipe (it skips software rasterizers), but it stayed mapped. Rune avoids this: it finds the compositor's GPU,
loads that GPU's driver itself, and hands it to the loader with `VK_LUNARG_direct_driver_loading` in exclusive mode,
so the loader opens nothing else. jamb now does the same (see [Vulkan on Linux](architecture.md#vulkan-on-linux)),
falling back to every driver on any doubt.

| | Before | After |
|---|---|---|
| Resident set (MB) | 129.56 [128.39–130.01] | 98.00 [97.55–98.18] |
| Private memory (MB) | 70.07 [68.92–70.81] | 52.95 [52.71–53.04] |
| `vkCreateInstance` (ms, from temporary timing points) | 57–108 | about 33 |
| Window moved to the GPU (ms after start, `JAMB_TRACE`, median of 8) | about 155 | about 117 |

The first frame, drawn on the CPU before the GPU is ready, moved from 28.0 ms to 25.6 ms between the two runs; the
change shouldn't affect it much, and the Wayland connection's setup varies by several milliseconds from launch to
launch. jamb's 20 threads against Rune's 12 are Go runtime threads, about one per logical processor, started while
the font and GPU goroutines run during startup. With `GOMAXPROCS=4` there are 11, and the memory differs by under
1 MB; they sleep while the app is idle.

## Caveats

- **The apps are not identical.** Rune's hello uses `type_::TITLE` (13 points, semibold) for the greeting, where jamb's
  uses 24 pixels, and its button is a `row()` in the theme's control colour, where jamb's is `ui.Button` in the
  primary colour. Rune's kit button was left out so the Rune app depends on `rune` alone, as GPUI's did in
  [the GPUI comparison](comparison-gpui.md). The amount of text and the number of elements are about the same.
- **The fonts differ.** Rune uses its embedded Inter; jamb uses the desktop's sans-serif font through fontconfig,
  Noto Sans here. The main results keep each framework's default; [Fonts and startup](#fonts-and-startup) compares the
  two with the same font.
- **First frame, not first pixels.** The proxy times when the app commits a buffer, not when the compositor shows it,
  and it doesn't check that the frame has content. jamb's first frame on Linux is drawn on the CPU and the window moves
  to Vulkan about 300 ms later (from `JAMB_TRACE`). Which renderer drew Rune's first frame was not checked.
- **Rune's default features.** The Rune app builds `rune` with its default features (accessibility, Metal on Apple,
  SVG and the rest), as the README's "Add it" does. A build with fewer features would be smaller and faster to
  compile.
- **Toolchain version.** Rust 1.100.0 from Homebrew was used, not the 1.99.1 Rune pins, because the machine has no
  rustup.
- **Development packages.** The system has no `-devel` packages for libwayland-client and libxkbcommon. The script
  points pkg-config and the linker at the installed libraries instead; the binary links the same libraries either way.
- **Focus.** GNOME focuses each new window, so the idle sample is the focused one. Neither app draws a caret, so focus
  should not wake it.
- **Measurement noise.** The machine was not dedicated to benchmarking: the desktop and other applications were
  running. Three runs each.
- **Linux only.** jamb's Linux support is experimental and Windows is its main platform. A Windows pass would compare
  jamb's Direct3D 11 renderer with Rune's Direct3D 12 path; it was not run.

## Reproducing

```
python3 scripts/compare-rune.py --clean-builds --work-dir out/compare-rune --out results.json
```

The script creates the Rune app in a folder named `rune-hello` next to the jamb repository (`--rune-dir` to change)
if it is missing, pinned to `--rune-rev`. `--runs`, `--warm`, `--settle` and `--idle` set the lengths;
`--clean-builds` adds the clean builds, about 9 minutes; `--skip-runtime` skips the launches. It needs a Wayland
session, Go, Rust, a C compiler and Python 3, and `nvidia-smi` for GPU memory. The hello windows open and take the
focus while it runs. It edits only `examples/hello/main.go` and `rune-hello/src/main.rs`, and restores each byte for
byte. It writes results to `--out` after each phase, and its build caches to a temporary directory under `--work-dir`
(about 2 GB at a time for the clean builds), which it removes when it exits. The run above, with `--clean-builds`
and Rune's first build, took about 20 minutes.

## The two frameworks

Read from both repositories on 2026-11-27: Rune at `3489337`, OpenCode (Rune) at the head of its default branch. This
section describes what each framework has, from its code and documentation; nothing in it was measured.

### Size and process

| | jamb | Rune | OpenCode (Rune) |
|---|---|---|---|
| What it is | A UI framework | A UI framework | An app built on Rune |
| Language | Go | Rust | Rust, plus `--!strict` Luau plugins |
| Code | About 246,000 lines of Go, tests included | About 793,000 lines of Rust, tests included | About 400,000 lines of Rust and 34,000 of Luau |
| Tests | About 2,760 `Test` functions | About 7,400 `#[test]` functions | None, by policy ("Application code is truth", its `AGENTS.md`) |
| Releases | Tagged Go modules (`v0.8.3`) | A pinned git revision of the `dev` branch; development snapshots on crates.io as `rune-ui` | Signed `dev` builds for macOS, Windows and Linux |
| Contributions | Pull requests | Issues only: "We don't take pull requests" | |

### Platforms

| | jamb | Rune |
|---|---|---|
| Windows | Supported: Direct3D 11 | Supported: Direct3D 12 through wgpu, with a CPU-drawn first frame and WARP as a fallback |
| macOS | Planned | Supported: Rune's own Metal backend, system materials (`NSGlassEffectView`) |
| Linux | Experimental: Wayland only, Vulkan into dma-bufs or the CPU, no accessibility, no input methods | Supported: Wayland and X11, Vulkan, CPU fallback, AT-SPI accessibility, layer-shell overlays |
| Web | Experimental: WebGL 2 | WebGPU, or WebGL 2 with a feature, with a DOM mirror for accessibility and a hidden `textarea` for input methods |
| iOS | No | Through `LayerHost` on a `CAMetalLayer` |

### Programming model

Both build a tree of elements with chained calls, and the code reads alike: Rune's
`col().w_full().h_full().center().gap(16.0)` is jamb's `ui.Div().Column().Center().Gap(24)`. State works differently:

- **jamb** keeps state in signals. Reading a signal in a component subscribes that component, and only dirty components
  run again, each rebuilding its own subtree.
- **Rune** keeps one state value per window. `view(&S, &mut Cx<S>) -> El` builds the whole tree, handlers take
  `&mut S`, and `Tracked<T>` fields with `region` memoize parts of the view. Hover and press retarget animation tracks
  without running the view, as in jamb.
- **Rune** has a type for state machines, `rune::machine`: one enum of states and a pure
  `step(state, event) -> Effects`, with `Attempt` tokens so a stale timer or a late reply is ignored. jamb has none.

### Rendering, text and motion

| | jamb | Rune |
|---|---|---|
| Renderer | Instanced quads with rounded corners, borders and Gaussian shadows computed in the shader; a glyph atlas; a separate image pipeline. Direct3D 11, Vulkan, and a CPU renderer in pure Go | One instanced "uber-quad" pipeline over 128-byte instances, with gradients, dashed borders, vector paths and layer composites as well. wgpu (D3D12, Vulkan, WebGPU) and its own Metal backend |
| Text | go-text/typesetting (HarfBuzz shaping), ClearType on Windows | Parley; DirectWrite on Windows and CoreGraphics-matched smoothing on macOS; Windfoil, which draws each glyph's coverage from its outline on the GPU; LCD subpixel text |
| Effects | Shadows, gradients, opacity, scale and offset | Backdrop blur, frosted panels, system materials, isolated opacity, subtree blur, custom `Compositor` passes, `rune-fx` effects and `rune-light` SDF lighting |
| Motion | Transitions, `Animate`, enter and exit motion, springs, shared elements | Springs, presence, shared elements, streaming word reveals, text flights, growth stacks, and springs evaluated on the GPU |
| Layout | jamb's own flexbox, grid and docking | Taffy (flexbox, grid and block) |
| Threads | One UI thread; signals are safe from any goroutine | One UI thread; `rune::task`, and `rune::Latest` for searches where only the newest answer counts |

### Widgets

jamb has more form and data widgets: date, time and date range pickers, a calendar, a color picker, a data grid with
editing, a stepper, a one-time code input, ratings, range sliders, forms with validation, and charts. rune-kit is built
around developer tools: a split diff, Markdown with math and Mermaid diagrams, syntax highlighting, a tree, zoom and pan,
and image zoom. Both have code editing with syntax highlighting (76 languages in jamb's `codeedit`, 80 in
`rune-highlights`), Markdown, menus, a command palette and toasts.

### OS integration

| | jamb | Rune |
|---|---|---|
| Both | Tray icon, OS notifications, file dialogs, menu bars and context menus (jamb draws its own; Rune also has native menus), clipboard, dropping files in, multiple windows | |
| Only jamb | Jump lists, taskbar progress, single instance, `jamb package` (zip, NSIS installer, MSIX) | |
| Only Rune | | Global shortcuts, dragging content out to other apps, a credential store, haptics, platform spellcheck, always-on-top overlay panels, video and audio playback and audio recording (`rune-media`) |

### Tools for coding agents

Both frameworks are built to be checked by an agent without a person at the screen.

| | jamb | Rune |
|---|---|---|
| Headless runs | `JAMB_HEADLESS`, `JAMB_SCRIPT` with screenshots and the accessibility tree | `--snap`, `--tree`, `--script`, `--trace`, `--video`, `--html` on a fixed virtual clock |
| A running app | `jamb ctl`: read the tree, find, click, type, take screenshots and drive the clock of a live app | No equivalent |
| Inspection | A visual inspector in the window | A story playground; `Dev › Rewind` in the OpenCode app replays the last minute of frames |
| Development loop | `jamb dev` rebuilds and restarts on save, keeping signals, locals, focus, carets and scroll | `rune dev` patches Rust into the running app where the edit allows it; the OpenCode app reloads Luau plugins in place |
| Tests | The `uitest` package | `Runtime::new` and `Runtime::frame` drive a view headless in a test |

### Toolchain

| | jamb (Go) | Rune (Rust) |
|---|---|---|
| Install | Go 1.27 or later | Rust 1.99.1 (pinned by `rust-toolchain.toml`) and a C compiler and linker; on Linux the development packages of libwayland-client and libxkbcommon |
| cgo | Not needed; the app builds with `CGO_ENABLED=0` | Links C libraries; some dependencies have `cc` build scripts |
| Patched dependencies | None | Eight crates (`winit`, `wgpu-hal`, `naga`, `parley_engine`, `sctk-adwaita` and three AccessKit adapters) that every app must patch in its own workspace, at the same revision as Rune |
| Large app builds | | OpenCode (Rune)'s README gives 25 to 60 minutes and about 10 GB of memory for a plain `cargo build --release` |

## What jamb could take from Rune

- **macOS and Linux as first-class targets.** This is the largest gap. Rune's Linux backend has X11, input methods and
  AT-SPI, which jamb's lacks (see [Status](status.md)).
- **A state machine type.** Rune's `rune::machine` and OpenCode's rule that "any behaviour with modes or phases is an
  explicit state machine" keep timed and async UI logic out of combinations of flags. A small `ui.Machine` with
  stale-event tokens would fit jamb's signals.
- **Layers and key order for overlays, checked at start.** OpenCode (Rune) declares overlay layers, the order in which
  they take keys, and the order in which Escape closes them, and its kernel validates the graph once at start (it
  panics on cycles and unknown names). That answers two limits in jamb's [Status](status.md): a key binding can't pass a
  key on, and Escape closes only an overlay with `OnClickOutside`.
- **Latest-wins requests.** `rune::Latest` runs a debounced query off the UI thread and drops stale answers. jamb's
  `ui.Query` covers part of this.
- **Effects.** Backdrop blur and system materials (Mica and Acrylic on Windows) are what desktop apps reach for next.
- **Architecture checks.** OpenCode (Rune)'s guardrail scripts enforce crate layers, file size caps, folder breadth and
  dialog sizes before a push. They are cheap to copy.

OpenCode (Rune)'s rule of no automated tests belongs to that app. Rune itself is tested, and jamb has no reason to
follow it.
