#!/usr/bin/env python3
"""Runs a Wayland app behind a proxy and reports when its window first shows a frame.

    wl-first-frame.py REPORT.json -- APP [ARGS...]

The proxy listens on a socket of its own in XDG_RUNTIME_DIR, starts APP with
WAYLAND_DISPLAY pointing at it, and passes every message and file descriptor
through to the real compositor unchanged. It reads the client's requests to find
the surface given the xdg_toplevel role, and records, in milliseconds from just
before APP is started:

  connected     the app's first connection to the proxy;
  toplevel      the xdg_wm_base.get_xdg_surface request for the window's surface;
  first_commit  the first wl_surface.commit on that surface (the initial, empty
                commit that asks the compositor to configure the window);
  first_frame   the first wl_surface.commit on that surface after a non-null
                wl_surface.attach: the first frame the app hands to the compositor.

It writes REPORT as JSON as soon as first_frame is seen, and again when APP exits.
APP keeps running behind the proxy until it exits or the proxy is sent SIGTERM,
which it passes on. The proxy measures what the app sends, so it works the same for
an app that uses libwayland and for one that speaks the protocol itself. It does
not measure when the compositor puts the frame on the screen.
"""

import json
import os
import selectors
import signal
import socket
import struct
import subprocess
import sys
import time

MAX_FDS = 28


def wl_string(buf, off):
    n = struct.unpack_from("<I", buf, off)[0]
    s = buf[off + 4: off + 4 + n - 1].decode("utf-8", "replace") if n else ""
    return s, off + 4 + ((n + 3) & ~3)


class Tracker:
    """Follows the objects needed to find the toplevel surface's first frame."""

    def __init__(self, report):
        self.report = report
        self.registries = set()
        self.compositors = set()
        self.wm_bases = set()
        self.surfaces = set()
        self.toplevel_surface = None
        self.attached = False

    def request(self, obj, opcode, args):
        if obj == 1 and opcode == 1:  # wl_display.get_registry(new_id)
            self.registries.add(struct.unpack_from("<I", args, 0)[0])
        elif obj in self.registries and opcode == 0:  # wl_registry.bind(name, interface, version, id)
            iface, off = wl_string(args, 4)
            new_id = struct.unpack_from("<I", args, off + 4)[0]
            if iface == "wl_compositor":
                self.compositors.add(new_id)
            elif iface == "xdg_wm_base":
                self.wm_bases.add(new_id)
        elif obj in self.compositors and opcode == 0:  # wl_compositor.create_surface(id)
            self.surfaces.add(struct.unpack_from("<I", args, 0)[0])
        elif obj in self.wm_bases and opcode == 2:  # xdg_wm_base.get_xdg_surface(id, surface)
            surface = struct.unpack_from("<I", args, 4)[0]
            if self.toplevel_surface is None:
                self.toplevel_surface = surface
                self.report.mark("toplevel")
        elif obj == self.toplevel_surface and obj is not None:
            if opcode == 1:  # wl_surface.attach(buffer, x, y)
                self.attached = struct.unpack_from("<I", args, 0)[0] != 0
            elif opcode == 6:  # wl_surface.commit
                self.report.mark("first_commit")
                if self.attached:
                    self.report.mark("first_frame")


class Report:
    def __init__(self, path, t0):
        self.path, self.t0, self.times = path, t0, {}

    def mark(self, name):
        if name not in self.times:
            self.times[name] = round((time.perf_counter() - self.t0) * 1000, 2)
            if name == "first_frame":
                self.write()

    def write(self, **extra):
        tmp = self.path + ".tmp"
        with open(tmp, "w") as f:
            json.dump({**self.times, **extra}, f)
        os.replace(tmp, self.path)


class Conn:
    """One client connection and its upstream connection to the compositor."""

    def __init__(self, client, upstream, report):
        self.client, self.upstream = client, upstream
        self.tracker = Tracker(report)
        self.pending = b""

    def parse(self, data):
        buf = self.pending + data
        off = 0
        while len(buf) - off >= 8:
            obj, word = struct.unpack_from("<II", buf, off)
            size, opcode = word >> 16, word & 0xFFFF
            if size < 8 or len(buf) - off < size:
                break
            self.tracker.request(obj, opcode, buf[off + 8: off + size])
            off += size
        self.pending = buf[off:]


def pump(src, dst):
    data, anc, _, _ = src.recvmsg(65536, socket.CMSG_SPACE(MAX_FDS * 4))
    fds = []
    for level, kind, payload in anc:
        if level == socket.SOL_SOCKET and kind == socket.SCM_RIGHTS:
            fds.extend(struct.unpack(f"<{len(payload) // 4}i", payload[: len(payload) // 4 * 4]))
    if not data and not fds:
        return None
    if fds:
        dst.sendmsg([data], [(socket.SOL_SOCKET, socket.SCM_RIGHTS, struct.pack(f"<{len(fds)}i", *fds))])
        for fd in fds:
            os.close(fd)
    else:
        dst.sendall(data)
    return data


def main():
    if len(sys.argv) < 4 or sys.argv[2] != "--":
        sys.exit(__doc__)
    report_path, cmd = sys.argv[1], sys.argv[3:]
    runtime = os.environ["XDG_RUNTIME_DIR"]
    real = os.environ.get("WAYLAND_DISPLAY", "wayland-0")
    real_path = real if real.startswith("/") else os.path.join(runtime, real)
    name = f"wl-first-frame-{os.getpid()}"
    path = os.path.join(runtime, name)

    listener = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    listener.bind(path)
    listener.listen(8)
    sel = selectors.DefaultSelector()
    sel.register(listener, selectors.EVENT_READ, None)

    env = dict(os.environ, WAYLAND_DISPLAY=name)
    t0 = time.perf_counter()
    report = Report(report_path, t0)
    child = subprocess.Popen(cmd, env=env)
    signal.signal(signal.SIGTERM, lambda *_: child.terminate())
    signal.signal(signal.SIGINT, lambda *_: child.terminate())

    try:
        while child.poll() is None:
            for key, _ in sel.select(timeout=0.2):
                if key.data is None:
                    client, _ = listener.accept()
                    report.mark("connected")
                    upstream = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
                    upstream.connect(real_path)
                    conn = Conn(client, upstream, report)
                    sel.register(client, selectors.EVENT_READ, (conn, True))
                    sel.register(upstream, selectors.EVENT_READ, (conn, False))
                    continue
                conn, from_client = key.data
                src, dst = (conn.client, conn.upstream) if from_client else (conn.upstream, conn.client)
                try:
                    data = pump(src, dst)
                except OSError:
                    data = None
                if data is None:
                    for s in (conn.client, conn.upstream):
                        try:
                            sel.unregister(s)
                        except (KeyError, ValueError):
                            pass
                        s.close()
                    continue
                if from_client:
                    conn.parse(data)
    finally:
        child.wait()
        os.unlink(path)
        report.write(exit=child.returncode)


if __name__ == "__main__":
    main()
