package app

import (
	"context"
	"log/slog"

	"ncm/internal/focus"
	"ncm/internal/live"
	"ncm/internal/noir"
	"ncm/internal/remap"
)

// KeyChanger applies rules to typed keys until ctx ends.
type KeyChanger func(ctx context.Context, rules remap.Rules, apps <-chan string) error

// TypedKeys is what NCM needs to change typed keys.
type TypedKeys struct {
	Change  KeyChanger
	Allowed func() bool
	Allow   func(ctx context.Context) error // asks for the password
}

// changeNothing keeps the simulator and tests away from the real keyboard's typed keys.
func changeNothing(ctx context.Context, _ remap.Rules, apps <-chan string) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-apps:
		}
	}
}

type rulesRun struct {
	stop context.CancelFunc
	done chan struct{}
	err  error // set before done closes
}

type RulesStatus struct {
	Rules     remap.Rules `json:"rules"`
	Supported bool        `json:"supported"`
	Allowed   bool        `json:"allowed"`
	Running   bool        `json:"running"`
	Problem   string      `json:"problem"`
	Focus     focus.State `json:"focus"`
	Apps      []focus.App `json:"apps"`
}

func (a *App) Rules(ctx context.Context) (RulesStatus, error) {
	state, err := a.State()
	if err != nil {
		return RulesStatus{}, err
	}

	s := RulesStatus{
		Rules:     state.Rules,
		Supported: remap.Supported,
		Allowed:   a.typed.Allowed(),
	}
	s.Focus, s.Apps = focus.Check(ctx)

	a.mu.Lock()
	defer a.mu.Unlock()
	s.Running = a.rules != nil
	s.Problem = a.rulesProblem

	return s, nil
}

// SetRules saves rules, and restarts them when they run.
func (a *App) SetRules(rules remap.Rules) error {
	if err := rules.Check(); err != nil {
		return err
	}

	a.mu.Lock()
	running := a.rules != nil
	err := a.saveRules(func(s *State) { s.Rules = rules })
	a.mu.Unlock()

	if err != nil || !running {
		return err
	}

	return a.StartRules()
}

// StartRules also makes NCM start them each time it opens, until StopRules.
func (a *App) StartRules() error {
	a.endRules()

	a.mu.Lock()
	defer a.mu.Unlock()

	if err := a.load(); err != nil {
		return err
	}
	if !a.state.Rules.ChangesKeys() {
		return noir.Refuse("no rule changes a key yet; add one and save it first")
	}
	if err := a.saveRules(func(s *State) { s.RulesOn = true }); err != nil {
		return err
	}

	ctx, stop := context.WithCancel(context.Background())
	run := &rulesRun{
		stop: stop,
		done: make(chan struct{}),
	}
	a.rules = run
	go a.followRules(ctx, run, a.state.Rules)

	return nil
}

func (a *App) StopRules() error {
	a.endRules()

	a.mu.Lock()
	defer a.mu.Unlock()

	return a.saveRules(func(s *State) { s.RulesOn = false })
}

// RunRules runs the saved rules until ctx ends or they fail.
func (a *App) RunRules(ctx context.Context) error {
	if err := a.StartRules(); err != nil {
		return err
	}

	a.mu.Lock()
	run := a.rules
	a.mu.Unlock()
	if run == nil {
		return noir.Refuse("the rules stopped at once; open NCM to see why")
	}

	select {
	case <-ctx.Done():
	case <-run.done:
	}
	run.stop()
	<-run.done

	return run.err
}

// resumeRules starts the rules that were on when NCM last ended.
func (a *App) resumeRules() {
	state, err := a.State()
	if err != nil || !state.RulesOn {
		return
	}
	if err := a.StartRules(); err != nil {
		slog.Warn("start rules", "error", err)
	}
}

func (a *App) endRules() {
	a.mu.Lock()
	run := a.rules
	a.rulesProblem = ""
	a.mu.Unlock()

	if run != nil {
		run.stop()
		<-run.done
	}
}

// saveRules needs a.mu.
func (a *App) saveRules(change func(*State)) error {
	if err := a.load(); err != nil {
		return err
	}

	next := a.state
	change(&next)
	if err := writeJSON(a.statePath(), next); err != nil {
		return err
	}
	a.state = next

	return nil
}

func (a *App) followRules(ctx context.Context, run *rulesRun, rules remap.Rules) {
	defer close(run.done)

	apps := make(chan string)
	if len(rules.Apps) > 0 {
		go func() {
			err := focus.Watch(ctx, func(app string) {
				select {
				case apps <- app:
				case <-ctx.Done():
				}
			})
			if err != nil && ctx.Err() == nil {
				a.mu.Lock()
				a.rulesProblem = message("rules for apps", err)
				a.mu.Unlock()
			}
		}()
	}

	err := a.typed.Change(ctx, rules, apps)
	run.stop()

	a.mu.Lock()
	defer a.mu.Unlock()

	a.rules = nil
	run.err = err
	if err != nil {
		a.rulesProblem = message("rules", err)
	}
}

// liveSources adds the color set of the app in front to the sources that need no rules.
func (a *App) liveSources() []live.Source {
	sources := append([]live.Source{}, live.Sources...)
	if !remap.Supported {
		return sources
	}

	return append(sources, live.Source{
		Info: live.Info{
			ID:   "apps",
			Name: "App colors",
			Help: "Each app shows the color set you chose for it on the Rules page. Other apps keep your normal lighting.",
		},
		Run: a.followApps,
	})
}

func (a *App) followApps(ctx context.Context, show live.Show) error {
	return focus.Watch(ctx, func(app string) {
		state, err := a.State()
		if err != nil {
			slog.Warn("read app colors", "error", err)
			return
		}

		show(state.appColors(app))
	})
}

// appColors returns nothing for an app without a color set.
func (s State) appColors(app string) []noir.RGB {
	for _, rule := range s.Rules.Apps {
		if rule.App != app || rule.Colors == nil {
			continue
		}

		out := make([]noir.RGB, len(noir.Keys))
		for i, k := range noir.Keys {
			out[i] = s.Colors[*rule.Colors][k.ID]
		}

		return out
	}

	return nil
}
