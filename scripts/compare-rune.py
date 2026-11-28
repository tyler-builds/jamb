#!/usr/bin/env python3
"""Reproduces the jamb and Rune hello-world comparison on Linux (docs/comparison-rune.md).

    python3 scripts/compare-rune.py [--runs 3] [--warm 5] [--idle 60] [--clean-builds]
                                    [--rune-dir DIR] [--rune-rev REV] [--out FILE.json]

Builds two identical hello apps, jamb's examples/hello and a Rune app with the same
content (a centered "Hello, world!" and a button that counts its clicks, in an
800 x 600 window), and measures:

  - project size: the app's lines, the framework's own packages and lines, and the
    resolved dependency count;
  - binary size: jamb stripped (-s -w, -trimpath) and with default flags; Rune's
    release binary as built and stripped;
  - incremental build times: a text change, then a whitespace-only change, to the
    app's main file, restored byte for byte afterwards;
  - with --clean-builds, clean build times with an empty Go build cache or Cargo
    target directory (dependencies already downloaded);
  - startup: for each run, the binary is copied to a new directory and launched once
    (discarded, so both start with the file in the page cache), then --warm more
    times. Each launch runs behind scripts/wl-first-frame.py, a Wayland proxy that
    records when the app commits its first buffer to its toplevel surface;
  - idle CPU, context switches, memory and GPU memory of the last warm launch, after
    an 8 s settle, over --idle seconds. The compositor focuses a new window, so this
    is the focused idle sample.

Temporary files (Go build caches and Cargo target directories for the clean builds, about
2 GB) go in a new directory under --work-dir, or the system temporary directory.

The Rune app is created in --rune-dir (default: a sibling folder named rune-hello)
if it is missing, pinned to --rune-rev. Rune links libwayland-client and libxkbcommon
through pkg-config; on a system without their development packages (an image-based
distribution, for instance) the script points pkg-config and the linker at the
installed runtime libraries through a shim in its work directory.

Requirements: Linux with a Wayland compositor, Go 1.27 or later, Rust and Cargo,
a C compiler and linker, Python 3. Optional: nvidia-smi for GPU memory.
Windows open on the desktop and take the focus while the runtime phase runs.
"""

import argparse
import glob
import json
import os
import shutil
import signal
import statistics
import subprocess
import sys
import tempfile
import time

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
PROXY = os.path.join(ROOT, "scripts", "wl-first-frame.py")
JAMB_HELLO = os.path.join(ROOT, "examples", "hello")
DEFAULT_REV = "3489337bca058737e600fcbb10ecfc122f7e1091"
RUNE_URL = "https://github.com/anomalyco/rune"
PATCHED = ["winit", "sctk-adwaita", "parley_engine", "wgpu-hal", "naga",
           "accesskit_windows", "accesskit_macos", "accesskit_atspi_common"]

RUNE_MAIN = '''//! rune-hello: the same app as jamb's examples/hello, a centered greeting and a
//! button that counts its clicks, in an 800 x 600 window.

use rune::tok::{self, type_};
use rune::{AppSpec, Cx, El, col, row, text};

#[derive(Default)]
struct State {
    clicks: u32,
}

fn view(s: &State, cx: &mut Cx<State>) -> El {
    let t = tok::theme(cx.system_dark());
    let button = row().key("button").role("button").focusable(true)
        .h(32.0).px(12.0).center_y().radius(6.0)
        .fill(t.control_off).hover_fill(t.card_border)
        .on_press(|s: &mut State| s.clicks += 1)
        .child(text(format!("Clicked {} times", s.clicks)).font(type_::LABEL).color(t.text));
    col().w_full().h_full().center().gap(24.0).fill(t.bg)
        .child(text("Hello, world!").font(type_::TITLE).color(t.text))
        .child(button)
}

fn main() {
    rune::run(AppSpec::new("Hello", (800.0, 600.0), State::default, view));
}
'''


def rune_manifest(rev):
    lines = ['[package]', 'name = "rune-hello"', 'version = "0.1.0"', 'edition = "2024"', '',
             '[dependencies]', f'rune = {{ git = "{RUNE_URL}", rev = "{rev}" }}', '', '[patch.crates-io]']
    lines += [f'{p} = {{ git = "{RUNE_URL}", rev = "{rev}" }}' for p in PATCHED]
    return "\n".join(lines) + "\n"


def log(*a):
    print(*a, file=sys.stderr, flush=True)


def run(cmd, cwd, env=None, check=True):
    t0 = time.perf_counter()
    p = subprocess.run(cmd, cwd=cwd, env=env, capture_output=True, text=True)
    dt = time.perf_counter() - t0
    if check and p.returncode != 0:
        sys.exit(f"{' '.join(cmd)} failed in {cwd}:\n{p.stderr[-4000:]}")
    return dt, p.stdout


def summary(xs):
    xs = [x for x in xs if x is not None]
    if not xs:
        return None
    return {"median": round(statistics.median(xs), 2), "min": round(min(xs), 2), "max": round(max(xs), 2), "n": len(xs)}


def lines_of(paths):
    n = 0
    for p in paths:
        with open(p, "rb") as f:
            n += f.read().count(b"\n")
    return n


# ---- environment -------------------------------------------------------------------------

def pkg_config_shim(work):
    """Returns env additions so Rune finds libwayland-client and libxkbcommon without -devel packages."""
    if subprocess.run(["pkg-config", "--exists", "wayland-client", "xkbcommon"]).returncode == 0:
        return {}
    lib, pc = os.path.join(work, "shim", "lib"), os.path.join(work, "shim", "pkgconfig")
    os.makedirs(lib), os.makedirs(pc)
    for name, version in [("wayland-client", "1.24.0"), ("xkbcommon", "1.13.1"), ("xkbcommon-x11", "1.13.1")]:
        # 64-bit directories first: /usr/lib holds 32-bit libraries on Fedora.
        found = [p for d in ("/usr/lib64", f"/usr/lib/{os.uname().machine}-linux-gnu", "/usr/lib")
                 for p in sorted(glob.glob(f"{d}/lib{name}.so.*"))]
        if not found:
            sys.exit(f"lib{name}.so is not installed")
        os.symlink(found[0], os.path.join(lib, f"lib{name}.so"))
        with open(os.path.join(pc, f"{name}.pc"), "w") as f:
            f.write(f"Name: {name}\nDescription: runtime library shim\nVersion: {version}\n"
                    f"Libs: -L{lib} -l{name}\nCflags:\n")
    log(f"pkg-config shim for wayland-client and xkbcommon in {pc}")
    return {"PKG_CONFIG_PATH": pc, "LIBRARY_PATH": lib}


def ensure_rune_project(d, rev):
    main = os.path.join(d, "src", "main.rs")
    if not os.path.exists(main):
        os.makedirs(os.path.dirname(main), exist_ok=True)
        with open(os.path.join(d, "Cargo.toml"), "w") as f:
            f.write(rune_manifest(rev))
        with open(main, "w") as f:
            f.write(RUNE_MAIN)
        log(f"created {d} at Rune {rev}")
    return main


# ---- project size ------------------------------------------------------------------------

def jamb_project():
    env = dict(os.environ, CGO_ENABLED="0")
    _, out = run(["go", "list", "-deps", "-f", "{{.ImportPath}}\t{{.Dir}}\t{{join .GoFiles \",\"}}", "."], JAMB_HELLO, env)
    pkgs, files = 0, []
    for line in out.splitlines():
        path, d, gofiles = line.split("\t")
        if path.startswith("github.com/tyler-builds/jamb") and gofiles:
            pkgs += 1
            files += [os.path.join(d, g) for g in gofiles.split(",")]
    _, mods = run(["go", "list", "-m", "all"], JAMB_HELLO, dict(env, GOWORK="off"))
    app = glob.glob(os.path.join(JAMB_HELLO, "*.go"))
    return {"app_files": len(app), "app_lines": lines_of(app), "framework_packages": pkgs,
            "framework_lines_non_test": lines_of(files), "modules": len(mods.splitlines())}


def rune_project(d, env):
    _, out = run(["cargo", "metadata", "--format-version", "1", "--locked"], d, env)
    meta = json.loads(out)
    rune_pkgs = [p for p in meta["packages"] if (p.get("source") or "").startswith("git+" + RUNE_URL)
                 and p["name"] not in PATCHED]
    files = []
    for p in rune_pkgs:
        src = os.path.join(os.path.dirname(p["manifest_path"]), "src")
        files += glob.glob(os.path.join(src, "**", "*.rs"), recursive=True)
    app = glob.glob(os.path.join(d, "src", "*.rs"))
    return {"app_files": len(app), "app_lines": lines_of(app), "framework_packages": len(rune_pkgs),
            "framework_lines_with_inline_tests": lines_of(files), "packages": len(meta["packages"])}


# ---- builds ------------------------------------------------------------------------------

def jamb_build(out, env, stripped=True):
    cmd = ["go", "build", "-o", out]
    if stripped:
        cmd[2:2] = ["-trimpath", "-ldflags=-s -w"]
    return run(cmd + ["."], JAMB_HELLO, dict(os.environ, CGO_ENABLED="0", **env))[0]


def rune_build(d, env):
    return run(["cargo", "build", "--release"], d, env)[0]


def edited(path, transform, build):
    with open(path, "rb") as f:
        original = f.read()
    try:
        with open(path, "wb") as f:
            f.write(transform(original))
        return build()
    finally:
        with open(path, "wb") as f:
            f.write(original)


def incremental(path, build, k):
    text = edited(path, lambda b: b.replace(b"Hello, world!", f"Hello, world {k}!".encode()), build)
    space = edited(path, lambda b: b + b"\n\n\n", build)
    build()  # back to the original, outside the timing
    return text, space


# ---- runtime -----------------------------------------------------------------------------

def proc_ticks(pid):
    with open(f"/proc/{pid}/stat") as f:
        fields = f.read().rsplit(")", 1)[1].split()
    return int(fields[11]) + int(fields[12])


def ctx_switches(pid):
    n = 0
    for status in glob.glob(f"/proc/{pid}/task/*/status"):
        try:
            with open(status) as f:
                for line in f:
                    if "ctxt_switches" in line:
                        n += int(line.split()[1])
        except OSError:
            pass
    return n


def memory(pid):
    m = {}
    with open(f"/proc/{pid}/smaps_rollup") as f:
        for line in f:
            parts = line.split()
            if len(parts) >= 3 and parts[1].isdigit():
                m[parts[0].rstrip(":")] = int(parts[1]) / 1024
    threads = len(os.listdir(f"/proc/{pid}/task"))
    fds = len(os.listdir(f"/proc/{pid}/fd"))
    gpu = None
    if shutil.which("nvidia-smi"):
        p = subprocess.run(["nvidia-smi", "--query-compute-apps=pid,used_memory", "--format=csv,noheader,nounits"],
                           capture_output=True, text=True)
        for line in p.stdout.splitlines():
            a, b = [x.strip() for x in line.split(",")]
            if a == str(pid):
                gpu = float(b)
    return {"rss_mb": m.get("Rss"), "pss_mb": m.get("Pss"),
            "private_mb": m.get("Private_Clean", 0) + m.get("Private_Dirty", 0),
            "threads": threads, "fds": fds, "gpu_mb": gpu}


def child_of(pid):
    try:
        with open(f"/proc/{pid}/task/{pid}/children") as f:
            kids = f.read().split()
        return int(kids[0]) if kids else None
    except OSError:
        return None


def launch(exe, report):
    p = subprocess.Popen([sys.executable, PROXY, report, "--", exe],
                         stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    deadline = time.time() + 60
    while time.time() < deadline:
        if os.path.exists(report):
            with open(report) as f:
                r = json.load(f)
            if "first_frame" in r:
                return p, r
        if p.poll() is not None:
            sys.exit(f"{exe} exited before its first frame")
        time.sleep(0.01)
    stop(p)
    sys.exit(f"{exe}: no frame within 60 s")


def stop(p):
    p.send_signal(signal.SIGTERM)
    try:
        p.wait(10)
    except subprocess.TimeoutExpired:
        p.kill()
        p.wait()
    time.sleep(0.5)


def measure(exe, work, key, run_no, warm, settle, idle):
    d = os.path.join(work, f"run-{key}-{run_no}")
    os.makedirs(d)
    copy = os.path.join(d, os.path.basename(exe))
    shutil.copy2(exe, copy)
    first, r = launch(copy, os.path.join(d, "first.json"))
    stop(first)
    starts = []
    for k in range(warm):
        p, r = launch(copy, os.path.join(d, f"warm{k}.json"))
        starts.append(r)
        if k < warm - 1:
            stop(p)
    app = child_of(p.pid)
    time.sleep(settle)
    hz = os.sysconf("SC_CLK_TCK")
    t0, c0, s0 = proc_ticks(app), ctx_switches(app), time.perf_counter()
    time.sleep(idle)
    t1, c1, s1 = proc_ticks(app), ctx_switches(app), time.perf_counter()
    mem = memory(app)
    stop(p)
    return {"warm": starts,
            "idle_cpu_pct": (t1 - t0) / hz / (s1 - s0) * 100,
            "idle_ctx_per_s": (c1 - c0) / (s1 - s0), "memory": mem}


# ---- main --------------------------------------------------------------------------------

def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--runs", type=int, default=3)
    ap.add_argument("--warm", type=int, default=5)
    ap.add_argument("--settle", type=float, default=8)
    ap.add_argument("--idle", type=float, default=60)
    ap.add_argument("--clean-builds", action="store_true")
    ap.add_argument("--skip-runtime", action="store_true")
    ap.add_argument("--rune-dir", default=os.path.join(os.path.dirname(ROOT), "rune-hello"))
    ap.add_argument("--rune-rev", default=DEFAULT_REV)
    ap.add_argument("--work-dir", help="parent of the temporary work directory; clean Rune builds need about 2 GB")
    ap.add_argument("--out")
    a = ap.parse_args()

    if a.work_dir:
        os.makedirs(a.work_dir, exist_ok=True)
    work = tempfile.mkdtemp(prefix="compare-rune-", dir=a.work_dir)
    res = {}

    def save():
        # Written after each phase, so a failure later keeps what was measured.
        if a.out:
            with open(a.out, "w") as f:
                json.dump(res, f, indent=2)
                f.write("\n")
    try:
        cargo_env = dict(os.environ, **pkg_config_shim(work))
        rune_main = ensure_rune_project(a.rune_dir, a.rune_rev)
        rune_bin = os.path.join(a.rune_dir, "target", "release", "rune-hello")
        res.update({"date": time.strftime("%Y-%m-%d"), "rune_rev": a.rune_rev})
        res["toolchain"] = {
            "go": run(["go", "version"], ROOT)[1].strip(),
            "rustc": run(["rustc", "--version"], ROOT)[1].strip(),
            "jamb_commit": run(["git", "rev-parse", "--short", "HEAD"], ROOT)[1].strip(),
            "kernel": os.uname().release,
        }

        log("== first builds")
        jamb_bin = os.path.join(work, "jamb-hello")
        jamb_build(jamb_bin, {})
        jamb_build(os.path.join(work, "jamb-hello-default"), {}, stripped=False)
        run(["cargo", "fetch"], a.rune_dir, cargo_env)
        rune_build(a.rune_dir, cargo_env)
        rune_stripped = os.path.join(work, "rune-hello-stripped")
        run(["strip", "-o", rune_stripped, rune_bin], ROOT)

        log("== project size")
        res["project"] = {"jamb": jamb_project(), "rune": rune_project(a.rune_dir, cargo_env)}
        mb = lambda p: round(os.path.getsize(p) / 1e6, 2)
        res["binary_mb"] = {"jamb_stripped": mb(jamb_bin), "jamb_default": mb(os.path.join(work, "jamb-hello-default")),
                            "rune_release": mb(rune_bin), "rune_release_stripped": mb(rune_stripped)}
        save()

        log("== incremental builds")
        inc = {"jamb": {"text": [], "space": []}, "rune": {"text": [], "space": []}}
        for k in range(a.runs):
            t, s = incremental(os.path.join(JAMB_HELLO, "main.go"), lambda: jamb_build(jamb_bin, {}), k)
            inc["jamb"]["text"].append(t), inc["jamb"]["space"].append(s)
            t, s = incremental(rune_main, lambda: rune_build(a.rune_dir, cargo_env), k)
            inc["rune"]["text"].append(t), inc["rune"]["space"].append(s)
        res["incremental_s"] = {app: {kind: summary(v) for kind, v in kinds.items()} for app, kinds in inc.items()}
        save()

        if a.clean_builds:
            log("== clean builds")
            clean = {"jamb": [], "rune": []}
            for k in range(a.runs):
                cache = os.path.join(work, f"gocache{k}")
                clean["jamb"].append(jamb_build(os.path.join(work, "clean-jamb"), {"GOCACHE": cache}))
                shutil.rmtree(cache, ignore_errors=True)
                target = os.path.join(work, f"target{k}")
                clean["rune"].append(rune_build(a.rune_dir, dict(cargo_env, CARGO_TARGET_DIR=target)))
                shutil.rmtree(target, ignore_errors=True)
            res["clean_s"] = {app: summary(v) for app, v in clean.items()}
            save()

        if not a.skip_runtime:
            log("== runtime")
            runtime = {"jamb": [], "rune": []}
            for k in range(a.runs):
                for key, exe in (("jamb", jamb_bin), ("rune", rune_stripped)):
                    log(f"   {key} run {k + 1}")
                    runtime[key].append(measure(exe, work, key, k, a.warm, a.settle, a.idle))
            res["runtime_raw"] = runtime
            res["runtime"] = {}
            for key, runs in runtime.items():
                warm = [w for r in runs for w in r["warm"]]
                mem = [r["memory"] for r in runs]
                res["runtime"][key] = {
                    "first_frame_ms": summary([w["first_frame"] for w in warm]),
                    "toplevel_ms": summary([w["toplevel"] for w in warm]),
                    "idle_cpu_pct": summary([r["idle_cpu_pct"] for r in runs]),
                    "idle_ctx_per_s": summary([r["idle_ctx_per_s"] for r in runs]),
                    **{f: summary([m[f] for m in mem]) for f in mem[0]},
                }

        save()
        print(json.dumps(res, indent=2))
    finally:
        shutil.rmtree(work, ignore_errors=True)


if __name__ == "__main__":
    main()
