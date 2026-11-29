// Package update keeps an app up to date from its releases, wherever they are published.
//
// A Source says which release is the latest: GitHub reads a repository's releases, Feed reads a JSON
// file published with the builds (on S3, R2, a CDN or any web server), and an app with its own release
// service implements Source itself. An Updater asks its Source when the app calls Check, which never
// waits: the check runs in the background, at most once per interval, and an unchanged answer (a 304,
// which GitHub doesn't count against its rate limit) costs nothing. Call Check when the app starts and
// when its window comes to the front.
//
// On Windows, a newer release is downloaded in the background and checked against its SHA-256. State
// then says it is Ready, and Install puts it in place: the installer that jamb
// package --installer builds runs silently into the app's folder, or the zip's executable replaces the
// running one. Install then starts the new app, which calls WaitForPrevious first so that it starts
// once this one has quit. Elsewhere State only says a newer release is out, for the user or a package
// manager to install.
//
// The release's files are named as jamb package names them, with Config.Name in place of the
// app's name: <name>-<version>-windows-<arch>-setup.exe and <name>-<version>-windows-<arch>.zip,
// each with its SHA-256. Versions may have a leading "v": v1.2.0. See docs/updates.md.
package update

import (
	"bufio"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Method is how this copy of the app is updated.
type Method int

const (
	// Notify: State only says a newer release is out; the user, or a package manager, installs it.
	Notify Method = iota
	// Installer: the app was installed by its Windows installer, which installs the new one silently.
	Installer
	// Zip: the app runs from its Windows zip, whose executable replaces the running one.
	Zip
)

// Detect says how the app at exe is updated: on Windows, by the installer when it was installed (the
// installer's uninstall.exe is beside it), or else from the zip; elsewhere, Notify. A Windows build for
// an architecture other than amd64 or arm64 is Notify too.
func Detect(exe string) Method {
	if runtime.GOOS != "windows" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		return Notify
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(exe), "uninstall.exe")); err == nil {
		return Installer
	}
	return Zip
}

// State is what is known of a newer release.
type State struct {
	// Version is the newer release ("1.3.0"), "" while the app is up to date or hasn't checked.
	Version string
	// URL is a page about the release (Release.URL), for a user who installs it themselves.
	URL string
	// Ready: the release is downloaded and checked, and Install puts it in place. Without it, the user
	// installs it themselves. On Windows, Version is set only once the release is Ready, or when its
	// download failed.
	Ready bool
}

// Config sets up an Updater.
type Config struct {
	// Source says which release is the latest: &GitHub{Repo: "owner/name"}, &Feed{URL: ...}, or the
	// app's own.
	Source Source
	// Name begins the release's file names, as jamb package names them: "Notes" for
	// Notes-1.3.0-windows-amd64-setup.exe. It also names the app in the User-Agent of its requests.
	Name string
	// Current is the running app's version, "1.2.0". New returns nil for one that isn't a release,
	// such as git's description of a commit between releases ("1.2.0-3-gcb015ff").
	Current string
	Method  Method
	// Exe is the running executable, which Install replaces; needed for Installer and Zip.
	Exe string
	// Dir holds downloads until they are installed. New clears it, so give the updater a folder of its
	// own, such as one in the app's data folder.
	Dir string
	// Interval is the least time between checks; 0 for ten minutes.
	Interval time.Duration
	// OnError, if set, is told why a check or a download failed, such as being offline. It runs off the
	// UI thread.
	OnError func(error)

	// Client makes the requests; nil for one with a ten-minute timeout. The updater adds its
	// User-Agent.
	Client *http.Client
}

// Updater checks for a newer release of the app and installs it. It is safe for concurrent use.
type Updater struct {
	cfg Config
	// runSetup runs the installer silently into dir and waits for it; relaunch starts the new app.
	// Tests replace them.
	runSetup func(setup, dir string) error
	relaunch func(exe string) error

	client *http.Client // cfg.Client, with the User-Agent

	mu       sync.Mutex
	checking bool
	last     time.Time // when the last check started
	state    State
	staged   string // the downloaded, checked installer or zip, when state.Ready
	subs     map[int]func()
	nextSub  int
}

// New makes an Updater, or returns nil for a build that isn't a release (Config.Current), which has
// nothing to update to, or without a Source. It clears what an earlier update left: the executable it replaced, and Dir.
func New(cfg Config) *Updater {
	if !isRelease(cfg.Current) || cfg.Source == nil {
		return nil
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 10 * time.Minute}
	}
	client := *cfg.Client
	client.Transport = userAgent{name: agentName(cfg), next: cmp.Or[http.RoundTripper](cfg.Client.Transport, http.DefaultTransport)}
	if cfg.Interval == 0 {
		cfg.Interval = 10 * time.Minute
	}
	if cfg.Exe != "" {
		os.Remove(cfg.Exe + ".old") // the app an update replaced, once it has quit
	}
	if cfg.Dir != "" {
		os.RemoveAll(cfg.Dir) // downloads an update installed, or a newer one will replace
	}
	return &Updater{cfg: cfg, client: &client, runSetup: runSetup, relaunch: relaunch, subs: map[int]func(){}}
}

// State says what is known of a newer release.
func (u *Updater) State() State {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.state
}

// Subscribe calls f, off the UI thread, whenever State changes.
func (u *Updater) Subscribe(f func()) func() {
	u.mu.Lock()
	defer u.mu.Unlock()
	id := u.nextSub
	u.nextSub++
	u.subs[id] = f
	return func() {
		u.mu.Lock()
		defer u.mu.Unlock()
		delete(u.subs, id)
	}
}

func (u *Updater) setState(s State) {
	u.mu.Lock()
	if s == u.state {
		u.mu.Unlock()
		return
	}
	u.state = s
	subs := make([]func(), 0, len(u.subs))
	for _, f := range u.subs {
		subs = append(subs, f)
	}
	u.mu.Unlock()
	for _, f := range subs {
		f()
	}
}

// Check looks for a newer release in the background, unless a check is running or one started within
// the interval. It never waits.
func (u *Updater) Check() {
	u.mu.Lock()
	if u.checking || (!u.last.IsZero() && time.Since(u.last) < u.cfg.Interval) {
		u.mu.Unlock()
		return
	}
	u.checking, u.last = true, time.Now()
	u.mu.Unlock()
	go func() {
		defer func() {
			u.mu.Lock()
			u.checking = false
			u.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		if err := u.check(ctx); err != nil && u.cfg.OnError != nil {
			u.cfg.OnError(err)
		}
	}()
}

// check asks for the latest release, and when it is newer says so and, if this app installs its own
// updates, downloads it.
func (u *Updater) check(ctx context.Context) error {
	rel, err := u.cfg.Source.Latest(ctx, u.client)
	if err != nil {
		return err
	}
	v := strings.TrimPrefix(rel.Version, "v")
	if !isRelease(v) || !newer(v, u.cfg.Current) {
		u.setState(State{})
		return nil
	}
	u.mu.Lock()
	s := u.state
	u.mu.Unlock()
	if s.Version == v && (s.Ready || u.cfg.Method == Notify) {
		return nil // known, and downloaded if it is to be (a failed download is tried again)
	}
	if u.cfg.Method == Notify {
		u.setState(State{Version: v, URL: rel.URL})
		return nil
	}
	// Nothing is said until the download is ready to install, or failed, when the release is out for
	// the user to install themselves.
	path, err := u.download(ctx, rel)
	if err != nil {
		u.setState(State{Version: v, URL: rel.URL})
		return fmt.Errorf("downloading %s: %w", v, err)
	}
	u.mu.Lock()
	u.staged = path
	u.mu.Unlock()
	u.setState(State{Version: v, URL: rel.URL, Ready: true})
	return nil
}

// userAgent is a RoundTripper that names the app in each request's User-Agent, which GitHub requires.
type userAgent struct {
	name string
	next http.RoundTripper
}

func (a userAgent) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("User-Agent") == "" {
		req = req.Clone(req.Context())
		req.Header.Set("User-Agent", a.name)
	}
	return a.next.RoundTrip(req)
}

// agentName is the User-Agent: the app's name, as a token, and version.
func agentName(cfg Config) string {
	name := strings.Map(func(r rune) rune {
		if r <= ' ' || r == '/' || r > '~' {
			return -1
		}
		return r
	}, cfg.Name)
	return cmp.Or(name, "jamb-app") + "/" + cfg.Current
}

// assetName is the release file this app installs from.
func (u *Updater) assetName(v string) string {
	if u.cfg.Method == Installer {
		return fmt.Sprintf("%s-%s-windows-%s-setup.exe", u.cfg.Name, v, runtime.GOARCH)
	}
	return fmt.Sprintf("%s-%s-windows-%s.zip", u.cfg.Name, v, runtime.GOARCH)
}

// maxDownload bounds a download.
const maxDownload = 1 << 30

// download fetches the release's file for this app into Dir and checks it against its SHA-256,
// returning its path.
func (u *Updater) download(ctx context.Context, rel *Release) (string, error) {
	name := u.assetName(strings.TrimPrefix(rel.Version, "v"))
	file, ok := rel.Files[name]
	if !ok || file.URL == "" {
		return "", fmt.Errorf("the release has no %s", name)
	}
	want := strings.ToLower(file.SHA256)
	if want == "" {
		if rel.Checksums == "" {
			return "", fmt.Errorf("the release has no checksum for %s", name)
		}
		sums, err := u.get(ctx, rel.Checksums, 1<<16)
		if err != nil {
			return "", err
		}
		want, err = sumFor(sums, name)
		sums.Close()
		if err != nil {
			return "", err
		}
	}
	if b, err := hex.DecodeString(want); err != nil || len(b) != sha256.Size {
		return "", fmt.Errorf("the checksum of %s isn't a SHA-256", name)
	}

	if err := os.RemoveAll(u.cfg.Dir); err != nil { // an older download
		return "", err
	}
	if err := os.MkdirAll(u.cfg.Dir, 0o700); err != nil {
		return "", err
	}
	body, err := u.get(ctx, file.URL, maxDownload)
	if err != nil {
		return "", err
	}
	defer body.Close()
	path := filepath.Join(u.cfg.Dir, name)
	part := path + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o700)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != want {
		err = fmt.Errorf("%s doesn't match its checksum", name)
	}
	if err == nil {
		err = os.Rename(part, path)
	}
	if err != nil {
		os.Remove(part)
		return "", err
	}
	return path, nil
}

// limitedBody is a response body that reads no more than its limit, and fails past it.
type limitedBody struct {
	io.Reader
	io.Closer
}

// get fetches url, whose body may hold at most limit bytes.
func (u *Updater) get(ctx context.Context, url string, limit int64) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	if resp.ContentLength > limit {
		resp.Body.Close()
		return nil, fmt.Errorf("%s is too large", url)
	}
	return limitedBody{&maxReader{r: resp.Body, left: limit}, resp.Body}, nil
}

// maxReader fails once more than left bytes are read.
type maxReader struct {
	r    io.Reader
	left int64
}

func (m *maxReader) Read(p []byte) (int, error) {
	if m.left <= 0 {
		return 0, errors.New("the download is larger than expected")
	}
	if int64(len(p)) > m.left {
		p = p[:m.left]
	}
	n, err := m.r.Read(p)
	m.left -= int64(n)
	return n, err
}

// sumFor finds name's SHA-256 in a SHA256SUMS file, as sha256sum writes it.
func sumFor(sums io.Reader, name string) (string, error) {
	sc := bufio.NewScanner(sums)
	for sc.Scan() {
		sum, file, ok := strings.Cut(sc.Text(), " ")
		file = strings.TrimPrefix(strings.TrimLeft(file, " "), "*")
		if ok && file == name && len(sum) == 64 {
			if _, err := hex.DecodeString(sum); err == nil {
				return strings.ToLower(sum), nil
			}
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("SHA256SUMS has no checksum for %s", name)
}

// Install puts the downloaded release in place of the running app and starts the new one; the caller
// then quits (app.Quit), and the new app waits for that (WaitForPrevious). The running executable is
// renamed aside first, which Windows allows of a running program, so the installer or the zip can
// write its own; on failure it is put back. It takes a few seconds: call it off the UI thread.
func (u *Updater) Install() error {
	u.mu.Lock()
	staged, ready := u.staged, u.state.Ready
	u.mu.Unlock()
	if !ready || staged == "" {
		return errors.New("no update is ready")
	}
	exe := u.cfg.Exe
	old := exe + ".old"
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return fmt.Errorf("can't replace %s: %w", filepath.Base(exe), err)
	}
	var err error
	if u.cfg.Method == Installer {
		err = u.runSetup(staged, filepath.Dir(exe))
		if err == nil {
			if _, serr := os.Stat(exe); serr != nil {
				err = fmt.Errorf("the installer didn't write %s", filepath.Base(exe))
			}
		}
	} else {
		err = extractExe(staged, exe)
	}
	if err != nil {
		os.Remove(exe)
		if rerr := os.Rename(old, exe); rerr != nil {
			return fmt.Errorf("%w; and %s couldn't be put back: %v", err, filepath.Base(exe), rerr)
		}
		return err
	}
	if err := u.relaunch(exe); err != nil {
		return fmt.Errorf("the update is installed, but the new version didn't start (%w): open the app again", err)
	}
	return nil
}

// updatedFrom is the environment variable that tells a new app which process it replaced.
const updatedFrom = "JAMB_UPDATED_FROM"

// WaitForPrevious waits, for at most a minute, for the app that installed this one to quit, when this
// one was started by Install. Call it first in main, before app.New: with SingleInstance, a second
// copy started while the first runs would only bring the first to the front, and the two would share
// the app's files.
func WaitForPrevious() {
	v := os.Getenv(updatedFrom)
	if v == "" {
		return
	}
	os.Unsetenv(updatedFrom)
	pid, err := strconv.Atoi(v)
	if err != nil || pid <= 0 || pid == os.Getpid() {
		return
	}
	waitExit(pid, time.Minute)
}

// isRelease reports whether v is a released version, "1.3.0" or "1.3.0-rc.1", and not a build
// between releases ("1.2.0-3-gcb015ff") or a changed one ("-dirty").
var releaseRE = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$`)

func isRelease(v string) bool { return releaseRE.MatchString(v) && !strings.HasSuffix(v, "-dirty") }

// newer reports whether release a is newer than b: a higher version, or the same one released after
// b's prerelease of it.
func newer(a, b string) bool {
	av, apre := parse(a)
	bv, bpre := parse(b)
	for i := range av {
		if av[i] != bv[i] {
			return av[i] > bv[i]
		}
	}
	return apre == "" && bpre != ""
}

func parse(v string) ([3]int, string) {
	core, pre, _ := strings.Cut(v, "-")
	var out [3]int
	for i, s := range strings.SplitN(core, ".", 3) {
		out[i], _ = strconv.Atoi(s)
	}
	return out, pre
}
