package main

import (
	_ "embed"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
)

//go:embed tray.png
var trayIcon []byte

// window implements app.Window.
type window struct {
	url         string
	page        *mygo.Window // nil while closed; the main thread owns it
	keepRunning atomic.Bool

	mu   sync.Mutex
	tray *mygo.Tray
}

// open runs on the main thread. A closed window is made again, so its page shows what the keyboard
// holds now.
func (w *window) open() {
	if w.page != nil {
		w.page.Restore()
		w.page.Focus()
		return
	}

	w.page = mygo.NewWindow(mygo.WindowOptions{
		Title:  "NCM",
		URL:    w.url,
		Width:  1180,
		Height: 940,
		Page: mygo.PageOptions{
			// Without a disk cache, an updated NCM never shows an old page.
			Session: mygo.NewEphemeralSession(),
		},
	})
	w.page.OnClosed(func() { w.page = nil })
}

func (w *window) OpensAtLogin() bool {
	return mygo.App.OpenAtLogin()
}

func (w *window) OpenAtLogin(on bool) error {
	return mygo.App.SetOpenAtLogin(on)
}

// KeepRunning also shows an icon, on desktops that have a place for one.
func (w *window) KeepRunning(on bool) {
	w.keepRunning.Store(on)

	w.mu.Lock()
	defer w.mu.Unlock()

	if on == (w.tray != nil) {
		return
	}
	if !on {
		w.tray.Destroy()
		w.tray = nil
		return
	}

	tray, err := mygo.NewTray(mygo.TrayOptions{
		Icon:    trayIcon,
		ToolTip: "NCM",
		Menu: mygo.NewMenu([]*mygo.MenuItem{
			{Label: "Open NCM", Click: func(*mygo.MenuItem, *mygo.Window) { w.open() }},
			mygo.Separator(),
			{Label: "Quit NCM", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
		}),
	})
	if err != nil {
		slog.Warn("show icon", "error", err)
		return
	}
	w.tray = tray
}

func (w *window) Quit() {
	mygo.App.Quit()
}
