// Package app guards access to the keyboard and remembers what cannot be read back from it.
package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ncm/internal/hid"
	"ncm/internal/noir"
)

// testedVersion is the firmware the protocol notes describe.
const testedVersion = 0x0106

// State holds what NCM wrote. The keyboard has no known command to read its current keymap,
// macros or per-key colors, so this file is the only record of them.
type State struct {
	Factory []byte                   `json:"factory,omitempty"`
	Keymap  map[int]string           `json:"keymap,omitempty"`
	Macros  []noir.Macro             `json:"macros,omitempty"`
	Colors  map[int]map[int]noir.RGB `json:"colors,omitempty"`
}

type Backup struct {
	Created time.Time `json:"created"`
	Version uint16    `json:"version"`
	Raw     noir.Raw  `json:"raw"`
	State   State     `json:"state"`
}

// Connector finds and opens a keyboard.
type Connector func() (hid.Info, noir.Transport, error)

func Hardware() (hid.Info, noir.Transport, error) {
	info, err := hid.Find()
	if err != nil {
		return info, nil, err
	}
	c, err := hid.Open(info.Path)
	if err != nil {
		return info, nil, err
	}
	return info, c, nil
}

// Simulated returns a connector to one simulated keyboard, which keeps its memory between
// connections.
func Simulated() Connector {
	sim := noir.NewSim()
	return func() (hid.Info, noir.Transport, error) {
		return hid.Info{Name: "Simulated Timeless82", Version: noir.SimVersion}, sim, nil
	}
}

type App struct {
	mu       sync.Mutex
	dir      string
	connect  Connector
	info     hid.Info
	state    State
	backedUp bool
}

// Default returns the app for the real keyboard, or for a simulated one with a throwaway record.
func Default(sim bool) (*App, error) {
	if sim {
		dir, err := os.MkdirTemp("", "ncm-sim-")
		return New(dir, Simulated()), err
	}
	dir, err := os.UserConfigDir()
	return New(filepath.Join(dir, "ncm"), Hardware), err
}

func New(dir string, connect Connector) *App { return &App{dir: dir, connect: connect} }

func (a *App) statePath() string { return filepath.Join(a.dir, "state.json") }

func (a *App) load() error {
	a.state = State{}
	b, err := os.ReadFile(a.statePath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &a.state); err != nil {
		return fmt.Errorf("read %s: %w", a.statePath(), err)
	}
	return nil
}

func (a *App) State() (State, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	err := a.load()
	return a.state, err
}

func (a *App) read(fn func(*noir.Device) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.locked(fn)
}

// locked opens the keyboard for one operation only. The interface also carries typed keys, so
// NCM does not keep it open, and hid.Open lets one process in at a time. The state is read
// after that, because another ncm process may have just changed it.
func (a *App) locked(fn func(*noir.Device) error) error {
	info, t, err := a.connect()
	if err != nil {
		return err
	}
	defer t.Close()
	if err := a.load(); err != nil {
		return err
	}
	d, err := noir.Open(t)
	if err != nil {
		return err
	}
	a.info = info
	return fn(d)
}

// write is read with the checks every change needs. next is the state to save once fn succeeds.
func (a *App) write(fn func(d *noir.Device, next *State) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.locked(func(d *noir.Device) error {
		raw, err := d.Raw()
		if err != nil {
			return err
		}
		if err := a.writeBlock(d, raw); err != nil {
			return err
		}
		next := a.state
		next.Factory = raw.Factory
		if !a.backedUp {
			if _, err := a.saveBackup(raw); err != nil {
				return fmt.Errorf("back up before the first change: %w", err)
			}
			a.backedUp = true
		}
		if err := fn(d, &next); err != nil {
			return err
		}
		if err := writeJSON(a.statePath(), next); err != nil {
			return fmt.Errorf("the keyboard was changed, but NCM could not record it: %w", err)
		}
		a.state = next
		return nil
	})
}

// writeBlock explains why this keyboard must not be written to, or returns nil.
func (a *App) writeBlock(d *noir.Device, raw noir.Raw) error {
	if a.info.Version != testedVersion {
		return fmt.Errorf("firmware %x.%02x is not the version NCM knows (1.06), so NCM only reads from this keyboard", a.info.Version>>8, a.info.Version&0xff)
	}
	if m := d.MissingKeys(); len(m) > 0 {
		return fmt.Errorf("the keyboard's key table does not contain %s, so NCM only reads from it", strings.Join(m, ", "))
	}
	if a.state.Factory != nil && !bytes.Equal(a.state.Factory, raw.Factory) {
		return errors.New("the keyboard's factory key table changed since NCM last saw it, so key positions are uncertain and NCM only reads from it")
	}
	return nil
}

type Status struct {
	Name         string        `json:"name"`
	Path         string        `json:"path"`
	Version      string        `json:"version"`
	Profile      int           `json:"profile"`
	MacroBytes   int           `json:"macroBytes"`
	WriteBlocked string        `json:"writeBlocked,omitempty"`
	Settings     noir.Settings `json:"settings"`
	Raw          noir.Raw      `json:"-"`
}

func (a *App) Status() (s Status, err error) {
	err = a.read(func(d *noir.Device) error {
		if s.Raw, err = d.Raw(); err != nil {
			return err
		}
		if block := a.writeBlock(d, s.Raw); block != nil {
			s.WriteBlocked = block.Error()
		}
		s.Name, s.Path, s.MacroBytes, s.Profile = a.info.Name, a.info.Path, d.MacroCapacity(), s.Raw.Profile
		s.Version = fmt.Sprintf("%x.%02x", a.info.Version>>8, a.info.Version&0xff)
		s.Settings, err = d.Settings()
		return err
	})
	return s, err
}

func (a *App) Battery() (b noir.Battery, err error) {
	err = a.read(func(d *noir.Device) error {
		b, err = d.Battery()
		return err
	})
	return b, err
}

// UpdateSettings lets change edit the current settings, so a caller can set only some fields.
func (a *App) UpdateSettings(change func(*noir.Settings) error) error {
	return a.write(func(d *noir.Device, _ *State) error {
		s, err := d.Settings()
		if err != nil {
			return err
		}
		if err := change(&s); err != nil {
			return err
		}
		return d.SetSettings(s)
	})
}

func (a *App) SyncClock() error {
	return a.write(func(d *noir.Device, _ *State) error { return d.SyncClock() })
}

// SetKeymap replaces the whole keymap. Keys that are not listed return to their factory action.
func (a *App) SetKeymap(m map[int]string) error {
	return a.write(func(d *noir.Device, next *State) error {
		next.Keymap = m
		return d.SetKeymap(m, next.Macros)
	})
}

// SetMacros replaces all macros together with the keymap that uses them, because a rename
// changes both. The keyboard refers to macros by number, so its key table is written again
// when any key runs one.
func (a *App) SetMacros(macros []noir.Macro, keymap map[int]string) error {
	return a.write(func(d *noir.Device, next *State) error {
		if err := noir.CheckKeymap(keymap, macros); err != nil {
			return err
		}
		if err := d.SetMacros(macros); err != nil {
			return err
		}
		next.Macros, next.Keymap = macros, keymap
		for _, action := range keymap {
			if strings.HasPrefix(action, "Macro:") {
				return d.SetKeymap(keymap, macros)
			}
		}
		return nil
	})
}

func (a *App) SetColors(slot int, colors map[int]noir.RGB) error {
	return a.write(func(d *noir.Device, next *State) error {
		if err := d.SetColors(slot, colors); err != nil {
			return err
		}
		next.Colors = maps.Clone(next.Colors)
		if next.Colors == nil {
			next.Colors = map[int]map[int]noir.RGB{}
		}
		next.Colors[slot] = colors
		return nil
	})
}

func (a *App) SetScreen(frames []noir.Frame, frameMS int) error {
	return a.write(func(d *noir.Device, _ *State) error { return d.SetScreen(frames, frameMS) })
}

// Backup saves what can be read from the keyboard, plus NCM's own record, and returns the path.
func (a *App) Backup() (path string, err error) {
	err = a.read(func(d *noir.Device) error {
		raw, err := d.Raw()
		if err != nil {
			return err
		}
		path, err = a.saveBackup(raw)
		return err
	})
	return path, err
}

func (a *App) saveBackup(raw noir.Raw) (string, error) {
	now := time.Now()
	path := filepath.Join(a.dir, "backups", now.Format("2006-01-02T15-04-05.000")+".json")
	return path, writeJSON(path, Backup{now, a.info.Version, raw, a.state})
}

func (a *App) Restore(data []byte) error {
	var b Backup
	if err := json.Unmarshal(data, &b); err != nil {
		return fmt.Errorf("read backup: %w", err)
	}
	return a.write(func(d *noir.Device, next *State) error {
		if !bytes.Equal(b.Raw.Factory, next.Factory) {
			return errors.New("this backup is from a different keyboard")
		}
		old := *next
		next.Keymap, next.Macros = b.State.Keymap, b.State.Macros
		if err := noir.CheckKeymap(next.Keymap, next.Macros); err != nil {
			return err
		}
		if err := d.RestoreConfig(b.Raw.Profile, b.Raw.Config); err != nil {
			return err
		}
		if old.Macros != nil || next.Macros != nil {
			if err := d.SetMacros(next.Macros); err != nil {
				return err
			}
		}
		if old.Keymap != nil || next.Keymap != nil {
			if err := d.SetKeymap(next.Keymap, next.Macros); err != nil {
				return err
			}
		}
		next.Colors = maps.Clone(old.Colors)
		for slot, colors := range b.State.Colors {
			if err := d.SetColors(slot, colors); err != nil {
				return err
			}
			if next.Colors == nil {
				next.Colors = map[int]map[int]noir.RGB{}
			}
			next.Colors[slot] = colors
		}
		return nil
	})
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
