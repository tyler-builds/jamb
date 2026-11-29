# Updates

The `update` package keeps an app up to date from its releases, wherever they are published: GitHub
releases, a bucket on S3 or R2, a CDN, or any web server. The app asks for a check when it starts and
when its window comes to the front; the check runs in the background and never holds the UI up. On
Windows, a newer release downloads itself, and the app installs it when the user restarts for it.
Elsewhere the app only learns that a newer release is out, and the user or a package manager installs
it.

```go
func main() {
	update.WaitForPrevious() // first: a new version started by Install waits for this one to quit

	exe, _ := os.Executable()
	u := update.New(update.Config{
		Source:  &update.GitHub{Repo: "example/notes"}, // where releases are published (Sources, below)
		Name:    "Notes",                               // the release files' name: Notes-1.3.0-windows-amd64-setup.exe
		Current: version,                               // this build's version, "1.2.0"
		Method:  update.Detect(exe),
		Exe:     exe,
		Dir:     filepath.Join(dataDir, "update"), // the updater's own folder: New clears it
	})
	// u is nil for a build that isn't a release, such as "1.2.0-3-gcb015ff": it has nothing to update to.
	...
}
```

[`update/example_test.go`](../update/example_test.go) has a whole app.

## Checking

`Check` starts a check in the background and returns at once. It does nothing while a check runs or
when one started within `Config.Interval` (ten minutes by default), so calling it whenever the window
comes to the front is cheap. A check asks the source for the latest release. The built-in sources send
the last answer's ETag, so an unchanged release is answered with a 304: cheap for any server, and not
counted against GitHub's limit of 60 requests an hour for each address.

`State` says what is known: `Version` is a newer release, "" while the app is up to date; `URL` is a
page about it; `Ready` says it is downloaded and `Install` can put it in place. `Subscribe` calls a
function, off the UI thread, whenever the state changes: post it to the UI thread and keep it in a
signal. `Config.OnError` is told why a check or a download failed, such as being offline; a failed
check is tried again at the next `Check` after the interval.

## Sources

A `Source` has one method, `Latest`, which returns the latest `Release`: its version, a page about it,
and its files, each with a URL and a SHA-256. It is given the updater's HTTP client, which has its
timeout and a User-Agent of `Config.Name` and `Config.Current`.

### GitHub

`&update.GitHub{Repo: "owner/name"}` reads the repository's latest release, which leaves out drafts and
prereleases. Its tag is its version, its assets are its files, and an asset named `SHA256SUMS`, as
`sha256sum` writes it, gives their checksums:

```
cd dist && sha256sum *-setup.exe *.zip > SHA256SUMS
```

`API` points it at GitHub Enterprise Server, such as `https://github.example.com/api/v3`.

### Feed

`&update.Feed{URL: "https://downloads.example.com/notes/latest.json"}` reads a JSON file published with
the builds:

```json
{
  "version": "1.3.0",
  "url": "https://example.com/notes/releases/1.3.0",
  "files": {
    "Notes-1.3.0-windows-amd64-setup.exe": {"url": "1.3.0/Notes-1.3.0-windows-amd64-setup.exe", "sha256": "9f86d081…"},
    "Notes-1.3.0-windows-amd64.zip": {"url": "1.3.0/Notes-1.3.0-windows-amd64.zip", "sha256": "2c26b46b…"}
  }
}
```

A file's `url` may be relative to the feed's, so the builds and the feed can be uploaded together to a
bucket or a folder of a web server, and moved with it. Each file needs its `sha256`, unless
`"checksums"` names a `SHA256SUMS` file that gives it; `"url"` is optional. Upload the builds before
the feed, so the feed never names files that aren't there yet. A server that sends an `ETag`, as S3, R2
and most web servers do, answers an unchanged feed with a 304.

### Your own

An app with its own release service, or one that needs credentials to download, implements `Source`.
The `Release` it returns names each file by the name `jamb package` gives it, with its URL and SHA-256,
or a `Checksums` URL that gives them.

## Installing on Windows

`Detect` says how the running app is updated:

- `Installer`: the app was installed by the installer that `jamb package --installer` builds, whose
  `uninstall.exe` is beside it. The release's `<Name>-<version>-windows-<arch>-setup.exe` is run
  silently (`/S`) into the app's folder. It needs no administrator prompt: the installer is per-user.
- `Zip`: the app runs from its zip. The zip's executable replaces the running one. Other files of the
  zip are not updated.
- `Notify`: any other system. `State` only says a newer release is out.

With `Installer` or `Zip`, a newer release is downloaded into `Config.Dir` and checked against its
SHA-256. `State.Version` is set only once it is `Ready`, so
the app never offers a release it can't install yet; when the download fails, `Version` is set without
`Ready`, for the user to install the release themselves.

`Install` renames the running executable aside (`<exe>.old`, which Windows allows of a running
program), installs the release, and starts the new version, then the app quits with `app.Quit`. If the
install fails, the running executable is put back. The new version calls `WaitForPrevious` first,
which waits up to a minute for the old one to quit: with `SingleInstance`, a second copy started while
the first runs would only bring the first to the front. `New` then removes `<exe>.old` and the
download.

`Install` takes a few seconds; call it off the UI thread, and quit on the UI thread once it returns
without an error. Ask the user first: the restart ends whatever the app is doing.

## Release files

The files a source names are the ones `jamb package` writes, whose names begin with `jamb.json`'s
`name`, or with another name the release gives them; `Config.Name` is that name. A version may have a
leading `v`: `v1.3.0`. A release whose version isn't one, such as a nightly build's, is ignored.

The checksums come from the same place as the files, so they catch a broken download, not a release
that was tampered with. Sign the installer and the executable (see [Signing](packaging.md#signing)) to
cover that.
