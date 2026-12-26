// Package focus finds out which app is in front.
package focus

import "ncm/internal/noir"

type State string

const (
	Ready       State = "ready"
	Missing     State = "missing"     // the GNOME extension is not installed
	NeedsLogin  State = "login"       // GNOME loads a new extension at the next login
	Unsupported State = "unsupported" // not GNOME
)

type App struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var ErrNotReady = noir.Refuse("NCM cannot see which app is in front; set that up on the Rules page first")
