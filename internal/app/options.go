package app

// Options are the choices about NCM itself.
type Options struct {
	CheckUpdates bool `json:"checkUpdates"`
}

type About struct {
	Version string  `json:"version"`
	Options Options `json:"options"`
}

func (a *App) About() (About, error) {
	state, err := a.State()
	if err != nil {
		return About{}, err
	}

	return About{
		Version: a.Version,
		Options: state.Options,
	}, nil
}

// SetOptions lets change edit the current options, so a caller can set only some of them.
func (a *App) SetOptions(change func(*Options) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := a.load(); err != nil {
		return err
	}

	options := a.state.Options
	if err := change(&options); err != nil {
		return err
	}

	return a.record(func(s *State) { s.Options = options })
}
