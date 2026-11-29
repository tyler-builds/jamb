package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.13.0", "0.12.2", true},
		{"0.12.10", "0.12.9", true},
		{"1.0.0", "0.99.99", true},
		{"0.12.2", "0.12.2", false},
		{"0.12.1", "0.12.2", false},
		{"0.13.0", "0.13.0-rc.1", true},
		{"0.13.0-rc.1", "0.13.0", false},
	} {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
	for v, want := range map[string]bool{
		"0.12.2": true, "0.13.0-rc.1": true,
		"0.12.2-3-gcb015ff": false, "0.12.2-dirty": false, "dev": false, "": false, "cb015ff": false,
	} {
		if isRelease(v) != want {
			t.Errorf("isRelease(%q) = %v", v, !want)
		}
	}
	if New(Config{Name: "Notes", Current: "0.12.2-3-gcb015ff", Source: &GitHub{Repo: "example/notes"}}) != nil {
		t.Fatal("a build between releases checks for updates")
	}
	if New(Config{Name: "Notes", Current: "0.12.2"}) != nil {
		t.Fatal("an updater without a source")
	}
}

// fakeGitHub serves a latest release with its files, and counts the full answers it gives.
type fakeGitHub struct {
	*httptest.Server
	version string
	files   map[string][]byte
	sums    string // SHA256SUMS; computed from files when ""
	full    atomic.Int32
	agent   atomic.Value // the User-Agent of the last request for the latest release
}

// source is the fake as a Source.
func (g *fakeGitHub) source() Source { return &GitHub{Repo: "example/notes", API: g.URL} }

func newFakeGitHub(t *testing.T, version string, files map[string][]byte) *fakeGitHub {
	g := &fakeGitHub{version: version, files: files}
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/example/notes/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		g.agent.Store(r.Header.Get("User-Agent"))
		etag := `"` + g.version + `"`
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		g.full.Add(1)
		type asset struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		}
		rel := struct {
			Tag    string  `json:"tag_name"`
			URL    string  `json:"html_url"`
			Assets []asset `json:"assets"`
		}{Tag: "v" + g.version, URL: "https://github.com/example/notes/releases/tag/v" + g.version}
		for name := range g.files {
			rel.Assets = append(rel.Assets, asset{Name: name, URL: g.URL + "/files/" + name})
		}
		rel.Assets = append(rel.Assets, asset{Name: "SHA256SUMS", URL: g.URL + "/files/SHA256SUMS"})
		w.Header().Set("ETag", etag)
		json.NewEncoder(w).Encode(rel)
	})
	mux.HandleFunc("/files/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/files/")
		if name == "SHA256SUMS" {
			sums := g.sums
			if sums == "" {
				for n, b := range g.files {
					s := sha256.Sum256(b)
					sums += hex.EncodeToString(s[:]) + "  " + n + "\n"
				}
			}
			w.Write([]byte(sums))
			return
		}
		b, ok := g.files[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	})
	g.Server = httptest.NewServer(mux)
	t.Cleanup(g.Close)
	return g
}

// waitState waits for the updater's state to satisfy ok.
func waitState(t *testing.T, u *Updater, ok func(State) bool) State {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s := u.State()
		if ok(s) {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("state %+v", s)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitIdle waits for the running check to end.
func waitIdle(u *Updater) {
	for {
		u.mu.Lock()
		busy := u.checking
		u.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// With Notify, the updater only says a newer release is out, and checks again only after the interval, with an
// unchanged answer cheap.
func TestNotifyOnly(t *testing.T) {
	g := newFakeGitHub(t, "0.13.0", nil)
	u := New(Config{Name: "Notes", Current: "0.12.2", Method: Notify, Source: g.source(), Dir: filepath.Join(t.TempDir(), "dl")})
	changes := make(chan struct{}, 10)
	u.Subscribe(func() { changes <- struct{}{} })
	u.Check()
	s := waitState(t, u, func(s State) bool { return s.Version != "" })
	if s.Version != "0.13.0" || s.Ready || !strings.HasSuffix(s.URL, "/v0.13.0") {
		t.Fatalf("state %+v", s)
	}
	if ua, _ := g.agent.Load().(string); ua != "Notes/0.12.2" {
		t.Fatalf("User-Agent %q", ua)
	}
	<-changes
	waitIdle(u)
	u.Check() // within the interval: nothing
	waitIdle(u)
	if g.full.Load() != 1 {
		t.Fatalf("%d full answers, want 1", g.full.Load())
	}
	u.mu.Lock()
	u.last = time.Time{}
	u.mu.Unlock()
	u.Check()
	waitIdle(u)
	if g.full.Load() != 1 || u.State().Version != "0.13.0" {
		t.Fatalf("an unchanged release: %d full answers, state %+v", g.full.Load(), u.State())
	}
	if len(changes) != 0 {
		t.Fatal("an unchanged release reported a change")
	}

	up := New(Config{Name: "Notes", Current: "0.13.0", Method: Notify, Source: g.source()})
	up.Check()
	waitIdle(up)
	if up.State() != (State{}) {
		t.Fatalf("up to date: %+v", up.State())
	}
}

func zipOf(t *testing.T, files map[string]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// From the zip, the new notes.exe replaces the running one, which is kept aside until the new app
// starts and clears it.
func TestZipUpdate(t *testing.T) {
	zipName := fmt.Sprintf("Notes-0.13.0-windows-%s.zip", runtime.GOARCH)
	g := newFakeGitHub(t, "0.13.0", map[string][]byte{zipName: zipOf(t, map[string]string{"notes.exe": "new"})})
	dir := t.TempDir()
	exe := filepath.Join(dir, "notes.exe")
	os.WriteFile(exe, []byte("old"), 0o755)
	dl := filepath.Join(t.TempDir(), "dl")
	u := New(Config{Name: "Notes", Current: "0.12.2", Method: Zip, Exe: exe, Source: g.source(), Dir: dl})
	var started string
	u.relaunch = func(e string) error { started = e; return nil }
	if err := u.Install(); err == nil {
		t.Fatal("installed with nothing downloaded")
	}
	u.Check()
	waitState(t, u, func(s State) bool { return s.Ready })
	if err := u.Install(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" || started != exe {
		t.Fatalf("notes.exe %q, started %q", b, started)
	}
	if b, _ := os.ReadFile(exe + ".old"); string(b) != "old" {
		t.Fatalf("notes.exe.old %q", b)
	}
	New(Config{Name: "Notes", Current: "0.13.0", Exe: exe, Dir: dl, Source: g.source()}) // the new app starting
	if _, err := os.Stat(exe + ".old"); err == nil {
		t.Fatal("the old notes.exe is left")
	}
	if _, err := os.Stat(dl); err == nil {
		t.Fatal("the download is left")
	}
}

// The installer runs silently into the app's folder. When it fails, the running app is put back.
func TestInstallerUpdate(t *testing.T) {
	setupName := fmt.Sprintf("Notes-0.13.0-windows-%s-setup.exe", runtime.GOARCH)
	g := newFakeGitHub(t, "0.13.0", map[string][]byte{setupName: []byte("setup")})
	dir := t.TempDir()
	exe := filepath.Join(dir, "notes.exe")
	os.WriteFile(exe, []byte("old"), 0o755)
	u := New(Config{Name: "Notes", Current: "0.12.2", Method: Installer, Exe: exe, Source: g.source(), Dir: filepath.Join(t.TempDir(), "dl")})
	u.relaunch = func(string) error { return nil }
	u.runSetup = func(setup, into string) error { return fmt.Errorf("refused") }
	u.Check()
	waitState(t, u, func(s State) bool { return s.Ready })
	if err := u.Install(); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("a failed install: %v", err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "old" {
		t.Fatalf("after a failed install, notes.exe is %q", b)
	}
	var ran string
	u.runSetup = func(setup, into string) error {
		if b, _ := os.ReadFile(setup); string(b) != "setup" || into != dir {
			return fmt.Errorf("ran %s into %s", setup, into)
		}
		ran = setup
		return os.WriteFile(filepath.Join(into, "notes.exe"), []byte("new"), 0o755)
	}
	if err := u.Install(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" || ran == "" {
		t.Fatalf("notes.exe %q", b)
	}
}

// A download that doesn't match the release's checksum is never ready to install.
func TestChecksumMismatch(t *testing.T) {
	setupName := fmt.Sprintf("Notes-0.13.0-windows-%s-setup.exe", runtime.GOARCH)
	g := newFakeGitHub(t, "0.13.0", map[string][]byte{setupName: []byte("setup")})
	g.sums = strings.Repeat("0", 64) + "  " + setupName + "\n"
	dl := filepath.Join(t.TempDir(), "dl")
	var failed atomic.Value
	u := New(Config{Name: "Notes", Current: "0.12.2", Method: Installer, Exe: filepath.Join(t.TempDir(), "notes.exe"), Source: g.source(), Dir: dl,
		OnError: func(err error) { failed.Store(err.Error()) }})
	u.Check()
	waitIdle(u)
	if s := u.State(); s.Version != "0.13.0" || s.Ready {
		t.Fatalf("a download with the wrong checksum: %+v", s)
	}
	if msg, _ := failed.Load().(string); !strings.Contains(msg, "checksum") {
		t.Fatalf("OnError was told %q", msg)
	}
	entries, _ := os.ReadDir(dl)
	if len(entries) != 0 {
		t.Fatalf("left in the download folder: %v", entries)
	}
}

func TestSumFor(t *testing.T) {
	a, b := strings.Repeat("a", 64), strings.Repeat("B", 64)
	sums := a + "  Notes.AppImage\n" + b + " *Notes-setup.exe\n"
	if got, err := sumFor(strings.NewReader(sums), "Notes-setup.exe"); err != nil || got != strings.ToLower(b) {
		t.Fatalf("got %q %v", got, err)
	}
	if _, err := sumFor(strings.NewReader(sums), "Notes.zip"); err == nil {
		t.Fatal("found a sum for a file it doesn't list")
	}
}

// A feed published with the builds, wherever they are hosted, names the latest release; its files'
// URLs may be relative to it, and it gives their checksums itself. An unchanged feed is a 304.
func TestFeed(t *testing.T) {
	zipName := fmt.Sprintf("Notes-0.13.0-windows-%s.zip", runtime.GOARCH)
	zipBody := zipOf(t, map[string]string{"notes.exe": "new"})
	sum := sha256.Sum256(zipBody)
	var feed atomic.Value
	feed.Store(fmt.Sprintf(`{"version": "0.13.0", "files": {%q: {"url": "builds/%s", "sha256": %q}}}`, zipName, zipName, hex.EncodeToString(sum[:])))
	var full atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/notes/latest.json", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"f1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		full.Add(1)
		w.Header().Set("ETag", `"f1"`)
		w.Write([]byte(feed.Load().(string)))
	})
	mux.HandleFunc("/notes/builds/"+zipName, func(w http.ResponseWriter, r *http.Request) { w.Write(zipBody) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	exe := filepath.Join(t.TempDir(), "notes.exe")
	os.WriteFile(exe, []byte("old"), 0o755)
	u := New(Config{Name: "Notes", Current: "0.12.2", Method: Zip, Exe: exe, Dir: filepath.Join(t.TempDir(), "dl"),
		Source: &Feed{URL: srv.URL + "/notes/latest.json"}})
	u.relaunch = func(string) error { return nil }
	u.Check()
	waitIdle(u)
	if s := u.State(); s.Version != "0.13.0" || !s.Ready || s.URL != "" {
		t.Fatalf("state %+v", s)
	}
	if err := u.Install(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" {
		t.Fatalf("notes.exe %q", b)
	}
	u.mu.Lock()
	u.last = time.Time{}
	u.mu.Unlock()
	u.Check()
	waitIdle(u)
	if full.Load() != 1 {
		t.Fatalf("%d full answers, want 1", full.Load())
	}

	// A feed without a checksum for the file is never installed.
	feed.Store(fmt.Sprintf(`{"version": "0.14.0", "files": {"Notes-0.14.0-windows-%s.zip": {"url": "x.zip"}}}`, runtime.GOARCH))
	var failed atomic.Value
	u = New(Config{Name: "Notes", Current: "0.13.0", Method: Zip, Exe: exe, Dir: filepath.Join(t.TempDir(), "dl"),
		Source: &Feed{URL: srv.URL + "/notes/latest.json"}, OnError: func(err error) { failed.Store(err.Error()) }})
	u.Check()
	waitIdle(u)
	if s := u.State(); s.Ready || s.Version != "0.14.0" {
		t.Fatalf("state %+v", s)
	}
	if msg, _ := failed.Load().(string); !strings.Contains(msg, "no checksum") {
		t.Fatalf("OnError was told %q", msg)
	}
}

// A source with no newer release, or a version that isn't one, offers nothing.
func TestSourceVersions(t *testing.T) {
	for _, v := range []string{"v0.12.2", "0.12.1", "nightly-2026-11-29", ""} {
		u := New(Config{Name: "Notes", Current: "0.12.2", Method: Notify, Source: staticSource{&Release{Version: v}}})
		u.Check()
		waitIdle(u)
		if s := u.State(); s != (State{}) {
			t.Errorf("release %q: state %+v", v, s)
		}
	}
	u := New(Config{Name: "Notes", Current: "0.12.2", Method: Notify, Source: staticSource{&Release{Version: "v0.12.3", URL: "https://example.com/r"}}})
	u.Check()
	waitIdle(u)
	if s := u.State(); s.Version != "0.12.3" || s.URL != "https://example.com/r" {
		t.Errorf("state %+v", s)
	}
}

// staticSource always offers the same release.
type staticSource struct{ rel *Release }

func (s staticSource) Latest(context.Context, *http.Client) (*Release, error) { return s.rel, nil }
