package app

import "fmt"

// Options are the choices about NCM itself.
type Options struct {
	Background   bool `json:"background"` // keep running after the window closes
	CheckUpdates bool `json:"checkUpdates"`
	Dongle       bool `json:"dongle"`
}

// Window is what NCM can do only when it runs in a window of its own.
type Window interface {
	OpensAtLogin() bool
	OpenAtLogin(on bool) error
	KeepRunning(on bool) // after its window closes
	Quit()
}

type About struct {
	Version      string  `json:"version"`
	Window       bool    `json:"window"`
	OpensAtLogin bool    `json:"opensAtLogin"`
	Options      Options `json:"options"`
}

func (a *App) About() (About, error) {
	state, err := a.State()
	if err != nil {
		return About{}, err
	}

	return About{
		Version:      a.Version,
		Window:       a.Window != nil,
		OpensAtLogin: a.Window != nil && a.Window.OpensAtLogin(),
		Options:      state.Options,
	}, nil
}

// SetOptions lets change edit the current options, so a caller can set only some of them.
func (a *App) SetOptions(change func(*Options) error) error {
	options, err := a.saveOptions(change)
	if err != nil {
		return err
	}

	// The window may wait for a.mu, so this comes after its release.
	if a.Window != nil {
		a.Window.KeepRunning(options.Background)
	}

	return nil
}

func (a *App) saveOptions(change func(*Options) error) (Options, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := a.load(); err != nil {
		return Options{}, err
	}

	options := a.state.Options
	if err := change(&options); err != nil {
		return Options{}, err
	}

	return options, a.record(func(s *State) { s.Options = options })
}

func (a *App) SetOpenAtLogin(on bool) error {
	if a.Window == nil {
		return errInvalidRequest
	}
	if err := a.Window.OpenAtLogin(on); err != nil {
		return fmt.Errorf("open at login: %w", err)
	}

	return nil
}
