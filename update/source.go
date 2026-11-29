package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// Source says which release of the app is the latest. GitHub reads a repository's releases, and Feed
// a JSON file the app's builds are published with, wherever they are hosted (S3, R2, a CDN, any web
// server). An app with its own release service implements Source itself.
type Source interface {
	// Latest returns the latest release. client makes the requests: it has the updater's timeout and
	// User-Agent. It is called off the UI thread, one call at a time.
	Latest(ctx context.Context, client *http.Client) (*Release, error)
}

// Release is a release of the app, as a Source describes it.
type Release struct {
	// Version is the release's version, "1.3.0", with or without a leading "v". The updater ignores a
	// release whose version isn't one, such as a nightly build's.
	Version string
	// URL is a page about the release, for a user who installs it themselves; it may be "".
	URL string
	// Files are the release's files, by name: <name>-<version>-windows-<arch>-setup.exe and
	// <name>-<version>-windows-<arch>.zip, as jamb package names them, for the updater to install from.
	Files map[string]File
	// Checksums is the URL of a SHA256SUMS file, as sha256sum writes it, that gives the SHA-256 of each
	// file whose own SHA256 is "".
	Checksums string
}

// File is a file of a release.
type File struct {
	URL    string
	SHA256 string // hex; "" when Release.Checksums gives it
}

// cache remembers a source's last answer and its ETag, so an unchanged answer is a 304: cheap for the
// server, and free against GitHub's rate limit.
type cache struct {
	mu   sync.Mutex
	etag string
	last *Release
}

// get fetches url, or returns the last release when it is unchanged; parse reads a new answer.
func (c *cache) get(ctx context.Context, client *http.Client, url, accept string, parse func(io.Reader) (*Release, error)) (*Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	c.mu.Lock()
	etag, last := c.etag, c.last
	c.mu.Unlock()
	if etag != "" && last != nil {
		req.Header.Set("If-None-Match", etag)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotModified && last != nil:
		return last, nil
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	rel, err := parse(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.etag, c.last = resp.Header.Get("ETag"), rel
	c.mu.Unlock()
	return rel, nil
}

// GitHub is a Source that reads a GitHub repository's latest release: the newest that isn't a draft
// or a prerelease. The release's tag is its version, and its assets are its files, with their
// checksums in an asset named SHA256SUMS. Use it as a pointer: it remembers the last answer.
type GitHub struct {
	// Repo is the repository, "owner/name".
	Repo string
	// API is the API's address; "" for https://api.github.com. Set it for GitHub Enterprise Server,
	// such as "https://github.example.com/api/v3".
	API string

	cache cache
}

// Latest asks GitHub for the repository's latest release.
func (g *GitHub) Latest(ctx context.Context, client *http.Client) (*Release, error) {
	if strings.Count(g.Repo, "/") != 1 {
		return nil, fmt.Errorf("update: GitHub.Repo is %q, not owner/name", g.Repo)
	}
	api := strings.TrimSuffix(g.API, "/")
	if api == "" {
		api = "https://api.github.com"
	}
	return g.cache.get(ctx, client, api+"/repos/"+g.Repo+"/releases/latest", "application/vnd.github+json", func(r io.Reader) (*Release, error) {
		var gh struct {
			Tag    string `json:"tag_name"`
			URL    string `json:"html_url"`
			Assets []struct {
				Name string `json:"name"`
				URL  string `json:"browser_download_url"`
			} `json:"assets"`
		}
		if err := json.NewDecoder(r).Decode(&gh); err != nil {
			return nil, err
		}
		rel := &Release{Version: gh.Tag, URL: gh.URL, Files: map[string]File{}}
		for _, a := range gh.Assets {
			if a.Name == "SHA256SUMS" {
				rel.Checksums = a.URL
			} else {
				rel.Files[a.Name] = File{URL: a.URL}
			}
		}
		return rel, nil
	})
}

// Feed is a Source that reads a JSON file describing the latest release, published with the builds
// wherever they are hosted:
//
//	{
//	  "version": "1.3.0",
//	  "url": "https://example.com/notes/releases/1.3.0",
//	  "files": {
//	    "Notes-1.3.0-windows-amd64-setup.exe": {"url": "Notes-1.3.0-windows-amd64-setup.exe", "sha256": "9f86d0…"},
//	    "Notes-1.3.0-windows-amd64.zip": {"url": "Notes-1.3.0-windows-amd64.zip", "sha256": "2c26b4…"}
//	  }
//	}
//
// A file's url may be relative to the feed's. Each file needs its sha256, unless "checksums" names a
// SHA256SUMS file that gives it. "url" is optional. Use it as a pointer: it remembers the last answer.
type Feed struct {
	URL string

	cache cache
}

// Latest reads the feed.
func (f *Feed) Latest(ctx context.Context, client *http.Client) (*Release, error) {
	base, err := url.Parse(f.URL)
	if err != nil {
		return nil, fmt.Errorf("update: Feed.URL: %w", err)
	}
	resolve := func(ref string) (string, error) {
		u, err := base.Parse(ref)
		if err != nil {
			return "", err
		}
		return u.String(), nil
	}
	return f.cache.get(ctx, client, f.URL, "application/json", func(r io.Reader) (*Release, error) {
		var feed struct {
			Version   string `json:"version"`
			URL       string `json:"url"`
			Checksums string `json:"checksums"`
			Files     map[string]struct {
				URL    string `json:"url"`
				SHA256 string `json:"sha256"`
			} `json:"files"`
		}
		if err := json.NewDecoder(r).Decode(&feed); err != nil {
			return nil, fmt.Errorf("reading the feed: %w", err)
		}
		if feed.Version == "" {
			return nil, errors.New("the feed has no version")
		}
		rel := &Release{Version: feed.Version, URL: feed.URL, Files: map[string]File{}}
		if feed.Checksums != "" {
			if rel.Checksums, err = resolve(feed.Checksums); err != nil {
				return nil, err
			}
		}
		for name, file := range feed.Files {
			u, err := resolve(file.URL)
			if err != nil {
				return nil, fmt.Errorf("the feed's %s: %w", name, err)
			}
			rel.Files[name] = File{URL: u, SHA256: strings.ToLower(file.SHA256)}
		}
		return rel, nil
	})
}
