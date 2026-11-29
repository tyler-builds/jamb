### Added

- The `update` package keeps an app up to date from its releases. A `Source` names the latest one:
  `update.GitHub` reads a repository's releases, `update.Feed` reads a JSON file published with the
  builds wherever they are hosted (S3, R2, a CDN, any web server), and an app can implement its own.
  `Check` looks for a newer release in the background, at most once per interval, with an unchanged
  answer a cheap 304. On Windows, the release's installer or zip is downloaded and checked against its
  SHA-256, and `Install` puts it in place and starts the new version, which waits
  for the old one to quit with `WaitForPrevious`. Elsewhere `State` only says a newer release is out.
  See [Updates](docs/updates.md).
