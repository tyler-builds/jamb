package update_test

import (
	"os"
	"path/filepath"

	"github.com/tyler-builds/jamb/app"
	"github.com/tyler-builds/jamb/ui"
	"github.com/tyler-builds/jamb/update"
)

var version = "1.2.0" // set by the build, such as with -ldflags "-X main.version=1.2.0"

// An app that updates itself from its GitHub releases. It checks when it starts and whenever its
// window comes to the front; on Windows, a button installs the downloaded release and restarts. It is
// compiled, not run, by the tests.
func Example() {
	update.WaitForPrevious() // first: a new version started by Install waits for this one to quit

	exe, _ := os.Executable()
	dir, _ := os.UserCacheDir()
	u := update.New(update.Config{
		// Or &update.Feed{URL: "https://downloads.example.com/notes/latest.json"}.
		Source:  &update.GitHub{Repo: "example/notes"},
		Name:    "Notes",
		Current: version,
		Method:  update.Detect(exe),
		Exe:     exe,
		Dir:     filepath.Join(dir, "Notes", "update"),
	})

	app.New().Run(app.Window{
		Title: "Notes", Width: 800, Height: 600,
		Root: func(ctx *ui.Context) ui.Element {
			if u == nil { // a build that isn't a release
				return ui.Text("Notes")
			}
			if ctx.Window().Focused() {
				u.Check() // in the background, at most once per interval
			}
			s := u.State() // a real app keeps it in a signal, set from Subscribe
			switch {
			case s.Ready:
				return ui.Button("Restart to update").OnClick(func() {
					go func() {
						if err := u.Install(); err == nil {
							app.Quit()
						}
					}()
				})
			case s.Version != "":
				return ui.Button("Notes " + s.Version + " is out").OnClick(func() { _ = ctx.OpenURL(s.URL) })
			}
			return ui.Text("Notes")
		},
	})
}
