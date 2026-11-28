### Changed

- An app that registers its own UI font with `app.Font("", ...)` no longer waits for the system's fonts when it
  starts: they are looked up when text first needs them. On Linux this takes fontconfig off the first frame.
- Registering a face for a built-in family (`""` or `"mono"`) with `app.Font` replaces the whole family. A weight the
  app gave no face for now uses the nearest one it gave instead of the system's face, so one window no longer mixes
  two typefaces.

### Fixed

- A variable font, such as Fedora's Noto Sans, is parsed once for all its weights instead of once per weight, which
  cut the time to the first frame of a hello-world app on Linux from about 36 ms to 28 ms and its memory by about 6 MB.
