// Package app guards access to the keyboard and remembers what cannot be read back from it.
package app

import (
	"bytes"
	"context"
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
	"ncm/internal/remap"
)

// testedVersion is the firmware the protocol notes describe.
const testedVersion = 0x0106

var (
	ErrBackup = errors.New("back up before the first change")
	ErrRecord = errors.New("the keyboard was changed, but NCM could not record it")
)

// State is NCM's own record. The keyboard has room for one color set and no macro names, so the
// other sets and the names exist only here.
type State struct {
	Factory []byte                   `json:"factory,omitempty"`
	Info    []byte                   `json:"info,omitempty"` // of a keyboard with the tested firmware, seen on the cable
	Keymap  map[int]string           `json:"keymap,omitempty"`
	Macros  []noir.Macro             `json:"macros,omitempty"`
	Colors  map[int]map[int]noir.RGB `json:"colors,omitempty"`

	Rules   remap.Rules `json:"rules,omitzero"`
	RulesOn bool        `json:"rulesOn,omitempty"`

	Live    string  `json:"live,omitempty"` // the live lights that start when NCM opens
	Options Options `json:"options,omitzero"`

	DisplayDay     string `json:"displayDay,omitempty"`
	DisplayUpdates int    `json:"displayUpdates,omitempty"`
}

// Contents is what the keyboard holds now. Colors also has the sets that exist only in State.
type Contents struct {
	Keymap map[int]string           `json:"keymap"`
	Macros []noir.Macro             `json:"macros"`
	Colors map[int]map[int]noir.RGB `json:"colors"`
}

// Backup has no Memory when an NCM that could not read it back saved the file.
type Backup struct {
	Created time.Time    `json:"created"`
	Version uint16       `json:"version"`
	Raw     noir.Raw     `json:"raw"`
	Memory  *noir.Memory `json:"memory,omitempty"`
	State   State        `json:"state"`
}

type Status struct {
	Name         string        `json:"name"`
	Dongle       bool          `json:"dongle"`
	Path         string        `json:"path"`
	Version      string        `json:"version"`
	Profile      int           `json:"profile"`
	MacroBytes   int           `json:"macroBytes"`
	WriteBlocked string        `json:"writeBlocked,omitempty"`
	Settings     noir.Settings `json:"settings"`
	Raw          noir.Raw      `json:"-"`
}

// Connector finds and opens a keyboard, through its dongle only when dongle is true.
type Connector func(ctx context.Context, dongle bool) (hid.Info, noir.Transport, error)

func Hardware(ctx context.Context, dongle bool) (hid.Info, noir.Transport, error) {
	info, err := hid.Find(dongle)
	if err != nil {
		return hid.Info{}, nil, err
	}

	c, err := hid.Open(ctx, info)
	if err != nil {
		return hid.Info{}, nil, err
	}

	return info, c, nil
}

// Simulated returns a connector to one simulated keyboard, which keeps its memory between
// connections.
func Simulated() Connector {
	sim := noir.NewSim()
	info := hid.Info{
		Name:    "Simulated Timeless82",
		Version: noir.SimVersion,
	}

	return func(context.Context, bool) (hid.Info, noir.Transport, error) {
		return info, sim, nil
	}
}

type App struct {
	Version string // of NCM itself
	Window  Window // nil when the page is in a browser

	mu          sync.Mutex
	dir         string
	connect     Connector
	info        hid.Info
	state       State
	backedUp    bool
	releasesURL string
	live        *liveRun
	liveProblem string

	display        *displayRun
	displayProblem string

	typed        TypedKeys
	rules        *rulesRun
	rulesProblem string
}

// Default returns the app for the real keyboard, or for a simulated one with a throwaway record.
func Default(sim bool) (*App, error) {
	if sim {
		dir, err := os.MkdirTemp("", "ncm-sim-")
		if err != nil {
			return nil, fmt.Errorf("create folder for the simulator: %w", err)
		}

		return New(dir, Simulated()), nil
	}

	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("find settings folder: %w", err)
	}

	a := New(filepath.Join(dir, "ncm"), Hardware)
	a.typed = TypedKeys{
		Change:  remap.Run,
		Allowed: remap.Allowed,
		Allow:   remap.Allow,
	}

	return a, nil
}

// New returns an app that saves rules but does not change typed keys.
func New(dir string, connect Connector) *App {
	return &App{
		dir:         dir,
		connect:     connect,
		releasesURL: releasesURL,
		typed: TypedKeys{
			Change:  changeNothing,
			Allowed: func() bool { return true },
			Allow:   func(context.Context) error { return nil },
		},
	}
}

func (a *App) statePath() string {
	return filepath.Join(a.dir, "state.json")
}

func (a *App) load() error {
	a.state = State{}

	b, err := os.ReadFile(a.statePath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read record: %w", err)
	}
	if err := json.Unmarshal(b, &a.state); err != nil {
		return fmt.Errorf("parse %s: %w", a.statePath(), err)
	}

	return nil
}

func (a *App) State() (State, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := a.load(); err != nil {
		return State{}, err
	}

	return a.state, nil
}

// read opens the keyboard for one operation only, unless live lights already hold it open. The
// interface also carries typed keys, so NCM does not keep it open without a need, and hid.Open
// lets one process in at a time. The state is read again after that, because another ncm process
// may have just changed it.
func (a *App) read(ctx context.Context, fn func(d *noir.Device) error) (err error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.live != nil {
		return a.use(ctx, a.live.transport, fn)
	}

	t, err := a.open(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, t.Close()) }()

	return a.use(ctx, t, fn)
}

func (a *App) open(ctx context.Context) (noir.Transport, error) {
	if err := a.load(); err != nil {
		return nil, err
	}

	info, t, err := a.connect(ctx, a.state.Options.Dongle)
	if err != nil {
		return nil, err
	}
	a.info = info

	return t, nil
}

func (a *App) use(
	ctx context.Context,
	t noir.Transport,
	fn func(d *noir.Device) error,
) error {
	if err := a.load(); err != nil {
		return err
	}

	d, err := noir.Open(ctx, t)
	if err != nil {
		return err
	}

	return fn(d)
}

// write is read with the checks every change needs. next is the state to save once fn succeeds.
// fn gets a context that is never canceled, because half a change is worse than a late one.
func (a *App) write(
	ctx context.Context,
	fn func(ctx context.Context, d *noir.Device, next *State) error,
) error {
	return a.read(ctx, func(d *noir.Device) error {
		raw, err := d.Raw(ctx)
		if err != nil {
			return err
		}
		if reason := a.writeBlock(d, raw); reason != "" {
			return noir.Refuse("%s", reason)
		}

		next := a.state
		next.Factory = raw.Factory
		next.Info = raw.Info

		if !a.backedUp {
			if _, err := a.saveBackup(ctx, d, raw); err != nil {
				return fmt.Errorf("%w: %w", ErrBackup, err)
			}
			a.backedUp = true
		}

		if err := fn(context.WithoutCancel(ctx), d, &next); err != nil {
			return err
		}
		if err := writeJSON(a.statePath(), next); err != nil {
			return fmt.Errorf("%w: %w", ErrRecord, err)
		}
		a.state = next

		return nil
	})
}

// writeBlock explains why this keyboard must not be written to, or returns nothing.
func (a *App) writeBlock(d *noir.Device, raw noir.Raw) string {
	version := a.firmware(raw)
	if version == 0 {
		return "NCM cannot check this keyboard's firmware through the dongle, so it only reads from it; " +
			"open NCM once with the cable connected, then use the dongle again"
	}
	if version != testedVersion {
		return fmt.Sprintf(
			"firmware %s is not the version NCM knows (%s), so NCM only reads from this keyboard",
			versionText(version),
			versionText(testedVersion),
		)
	}
	if m := d.MissingKeys(); len(m) > 0 {
		return fmt.Sprintf(
			"the keyboard's key table does not contain %s, so NCM only reads from this keyboard",
			strings.Join(m, ", "),
		)
	}
	if a.state.Factory != nil && !bytes.Equal(a.state.Factory, raw.Factory) {
		return "the keyboard's factory key table changed since NCM last saw it, so NCM only reads from this keyboard"
	}

	return ""
}

// firmware returns 0 when it is unknown. Through a dongle, USB gives the dongle's version, so NCM
// compares the keyboard's information block with the one it saw on the cable.
func (a *App) firmware(raw noir.Raw) uint16 {
	switch {
	case !a.info.Dongle:
		return a.info.Version
	case bytes.Equal(a.state.Info, raw.Info):
		return testedVersion
	}

	return 0
}

// recognize records a keyboard on the cable, or forgets it when its firmware is not the tested one.
func (a *App) recognize(d *noir.Device, raw noir.Raw) error {
	var known []byte
	if a.writeBlock(d, raw) == "" {
		known = raw.Info
	}
	if a.info.Dongle || bytes.Equal(a.state.Info, known) {
		return nil
	}

	return a.record(func(s *State) {
		s.Info = known
		if known != nil {
			s.Factory = raw.Factory
		}
	})
}

// record saves a change of NCM's own record only. It needs a.mu.
func (a *App) record(change func(*State)) error {
	if err := a.load(); err != nil {
		return err
	}

	next := a.state
	change(&next)
	if err := writeJSON(a.statePath(), next); err != nil {
		return fmt.Errorf("save record: %w", err)
	}
	a.state = next

	return nil
}

func versionText(v uint16) string {
	if v == 0 {
		return "unknown"
	}

	return fmt.Sprintf("%x.%02x", v>>8, v&0xff)
}

func (a *App) Status(ctx context.Context) (Status, error) {
	var s Status

	err := a.read(ctx, func(d *noir.Device) error {
		raw, err := d.Raw(ctx)
		if err != nil {
			return err
		}

		if err := a.recognize(d, raw); err != nil {
			return err
		}

		s = Status{
			Name:         a.info.Name,
			Dongle:       a.info.Dongle,
			Path:         a.info.Path,
			Version:      versionText(a.firmware(raw)),
			Profile:      raw.Profile,
			MacroBytes:   d.MacroCapacity(),
			WriteBlocked: a.writeBlock(d, raw),
			Raw:          raw,
		}
		s.Settings, err = d.Settings(ctx)

		return err
	})

	return s, err
}

func (a *App) Contents(ctx context.Context) (Contents, error) {
	var c Contents

	err := a.read(ctx, func(d *noir.Device) error {
		s, err := d.Settings(ctx)
		if err != nil {
			return err
		}

		memory, err := d.ReadMemory(ctx)
		if err != nil {
			return err
		}

		now := d.Contents(memory, a.state.Macros)
		c = Contents{
			Keymap: now.Keymap,
			Macros: now.Macros,
			Colors: withColors(a.state.Colors, s.ColorSlot, now.Colors),
		}

		return nil
	})

	return c, err
}

func withColors(
	sets map[int]map[int]noir.RGB,
	slot uint8,
	colors map[int]noir.RGB,
) map[int]map[int]noir.RGB {
	out := maps.Clone(sets)
	if out == nil {
		out = map[int]map[int]noir.RGB{}
	}
	out[int(slot)] = colors

	return out
}

func (a *App) Battery(ctx context.Context) (noir.Battery, error) {
	var b noir.Battery

	err := a.read(ctx, func(d *noir.Device) error {
		var err error
		b, err = d.Battery(ctx)

		return err
	})

	return b, err
}

// UpdateSettings lets change edit the current settings, so a caller can set only some fields.
// Another color set replaces the one on the keyboard, so NCM records that one first.
func (a *App) UpdateSettings(ctx context.Context, change func(*noir.Settings) error) error {
	return a.write(ctx, func(ctx context.Context, d *noir.Device, next *State) error {
		s, err := d.Settings(ctx)
		if err != nil {
			return err
		}

		shown := s.ColorSlot
		if err := change(&s); err != nil {
			return err
		}
		if err := d.SetSettings(ctx, s); err != nil {
			return err
		}
		if s.ColorSlot == shown {
			return nil
		}

		memory, err := d.ReadMemory(ctx)
		if err != nil {
			return err
		}
		if now := d.Contents(memory, nil).Colors; len(now) > 0 {
			next.Colors = withColors(next.Colors, shown, now)
		}

		return d.SetColors(ctx, next.Colors[int(s.ColorSlot)])
	})
}

func (a *App) SyncClock(ctx context.Context) error {
	return a.write(ctx, func(ctx context.Context, d *noir.Device, _ *State) error {
		return d.SyncClock(ctx)
	})
}

// SetKeymap replaces the whole keymap. Keys that are not listed return to their factory action.
func (a *App) SetKeymap(ctx context.Context, keymap map[int]string) error {
	return a.write(ctx, func(ctx context.Context, d *noir.Device, next *State) error {
		next.Keymap = keymap

		return d.SetKeymap(ctx, keymap, next.Macros)
	})
}

// SetMacros replaces all macros together with the keymap that uses them, because a rename
// changes both. The keyboard refers to macros by number, so its key table is written again
// when any key runs one.
func (a *App) SetMacros(
	ctx context.Context,
	macros []noir.Macro,
	keymap map[int]string,
) error {
	return a.write(ctx, func(ctx context.Context, d *noir.Device, next *State) error {
		if err := noir.CheckKeymap(keymap, macros); err != nil {
			return err
		}
		if err := d.SetMacros(ctx, macros); err != nil {
			return err
		}

		next.Macros = macros
		next.Keymap = keymap
		if !noir.UsesMacro(keymap) {
			return nil
		}

		return d.SetKeymap(ctx, keymap, macros)
	})
}

// SetColors saves a color set and puts it on the keyboard.
func (a *App) SetColors(
	ctx context.Context,
	slot uint8,
	colors map[int]noir.RGB,
) error {
	return a.write(ctx, func(ctx context.Context, d *noir.Device, next *State) error {
		s, err := d.Settings(ctx)
		if err != nil {
			return err
		}

		s.ColorSlot = slot
		if err := d.SetSettings(ctx, s); err != nil {
			return err
		}
		if err := d.SetColors(ctx, colors); err != nil {
			return err
		}

		next.Colors = withColors(next.Colors, slot, colors)

		return nil
	})
}

// SetScreen sends pictures. It ends a live display, which would soon replace them.
func (a *App) SetScreen(
	ctx context.Context,
	frames []noir.Frame,
	frameMS int,
) error {
	a.StopDisplay()

	return a.write(ctx, func(ctx context.Context, d *noir.Device, _ *State) error {
		return d.SetScreen(ctx, frames, frameMS)
	})
}

// Backup saves the keyboard's settings, keys, macros and colors, plus NCM's own record, and
// returns the path.
func (a *App) Backup(ctx context.Context) (string, error) {
	var path string

	err := a.read(ctx, func(d *noir.Device) error {
		raw, err := d.Raw(ctx)
		if err != nil {
			return err
		}

		path, err = a.saveBackup(ctx, d, raw)

		return err
	})

	return path, err
}

func (a *App) saveBackup(
	ctx context.Context,
	d *noir.Device,
	raw noir.Raw,
) (string, error) {
	memory, err := d.ReadMemory(ctx)
	if err != nil {
		return "", err
	}

	now := time.Now()
	path := filepath.Join(a.dir, "backups", now.Format("2006-01-02T15-04-05.000")+".json")
	backup := Backup{
		Created: now,
		Version: a.firmware(raw),
		Raw:     raw,
		Memory:  &memory,
		State:   a.state,
	}

	if err := writeJSON(path, backup); err != nil {
		return "", fmt.Errorf("save backup: %w", err)
	}

	return path, nil
}

func (a *App) Restore(ctx context.Context, data []byte) error {
	var b Backup
	if err := json.Unmarshal(data, &b); err != nil {
		return noir.Refuse("this file is not an NCM backup")
	}

	return a.write(ctx, func(ctx context.Context, d *noir.Device, next *State) error {
		if !bytes.Equal(b.Raw.Factory, next.Factory) {
			return noir.Refuse("this backup is from a different keyboard")
		}
		if err := noir.CheckKeymap(b.State.Keymap, b.State.Macros); err != nil {
			return err
		}
		if b.Memory != nil {
			if err := d.CheckMemory(*b.Memory); err != nil {
				return err
			}
		}

		if err := d.RestoreConfig(ctx, b.Raw.Profile, b.Raw.Config); err != nil {
			return err
		}

		if b.Memory != nil {
			if err := d.RestoreMemory(ctx, *b.Memory); err != nil {
				return err
			}
		} else if err := restoreRecord(ctx, d, *next, b.State); err != nil {
			return err
		}
		next.Macros = b.State.Macros
		next.Keymap = b.State.Keymap
		next.Colors = b.State.Colors

		return nil
	})
}

// restoreRecord writes what NCM recorded, for a backup without the keyboard's own memory. It
// leaves alone what neither record mentions, because another program may have written it.
func restoreRecord(
	ctx context.Context,
	d *noir.Device,
	now State,
	saved State,
) error {
	if now.Macros != nil || saved.Macros != nil {
		if err := d.SetMacros(ctx, saved.Macros); err != nil {
			return err
		}
	}
	if now.Keymap != nil || saved.Keymap != nil {
		if err := d.SetKeymap(ctx, saved.Keymap, saved.Macros); err != nil {
			return err
		}
	}
	if now.Colors == nil && saved.Colors == nil {
		return nil
	}

	s, err := d.Settings(ctx)
	if err != nil {
		return err
	}

	return d.SetColors(ctx, saved.Colors[int(s.ColorSlot)])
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
