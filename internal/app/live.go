package app

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"time"

	"ncm/internal/live"
	"ncm/internal/noir"
)

const (
	liveTick   = 33 * time.Millisecond
	liveResend = 100 * time.Millisecond // the keyboard leaves live mode when frames stop coming
)

// liveRun holds the keyboard open, so other operations use its connection while it runs.
type liveRun struct {
	source    live.Source
	device    *noir.Device
	transport noir.Transport
	stop      context.CancelFunc
	done      chan struct{}
	err       error // set before done closes
}

type LiveStatus struct {
	Sources []live.Info `json:"sources"`
	Running string      `json:"running"`
	Problem string      `json:"problem"`
}

func (a *App) Live() LiveStatus {
	a.mu.Lock()
	defer a.mu.Unlock()

	s := LiveStatus{Problem: a.liveProblem}
	for _, source := range a.liveSources() {
		s.Sources = append(s.Sources, source.Info)
	}
	if a.live != nil {
		s.Running = a.live.source.ID
	}

	return s
}

// StartLive replaces the live lights that already run. The keyboard's saved settings stay as
// they are. NCM starts the same lights each time it opens, until EndLive.
func (a *App) StartLive(ctx context.Context, id string) error {
	if _, err := a.startLive(ctx, id); err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	return a.record(func(s *State) { s.Live = id })
}

func (a *App) EndLive() error {
	a.StopLive()

	a.mu.Lock()
	defer a.mu.Unlock()

	return a.record(func(s *State) { s.Live = "" })
}

// resumeLive starts the live lights that were on when NCM last ended.
func (a *App) resumeLive(ctx context.Context) {
	state, err := a.State()
	if err != nil {
		return
	}

	i := slices.IndexFunc(a.liveSources(), func(s live.Source) bool { return s.ID == state.Live })
	if i < 0 || a.liveSources()[i].Asks {
		return
	}
	if _, err := a.startLive(ctx, state.Live); err != nil {
		a.mu.Lock()
		a.liveProblem = message("resume live lights: "+state.Live, err)
		a.mu.Unlock()
	}
}

// RunLive runs live lights until ctx ends or they fail.
func (a *App) RunLive(ctx context.Context, id string) error {
	run, err := a.startLive(ctx, id)
	if err != nil {
		return err
	}

	select {
	case <-ctx.Done():
	case <-run.done:
	}
	run.stop()
	<-run.done

	return run.err
}

func (a *App) StopLive() {
	a.mu.Lock()
	run := a.live
	a.liveProblem = ""
	a.mu.Unlock()

	if run != nil {
		run.stop()
		<-run.done
	}
}

func (a *App) startLive(ctx context.Context, id string) (*liveRun, error) {
	sources := a.liveSources()
	i := slices.IndexFunc(sources, func(s live.Source) bool { return s.ID == id })
	if i < 0 {
		return nil, noir.Refuse("there are no live lights named %q on this system", id)
	}

	a.StopLive()
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.live != nil {
		return nil, noir.Refuse("other live lights just started; try again")
	}

	t, err := a.open(ctx)
	if err != nil {
		return nil, err
	}
	if a.info.Dongle {
		return nil, errors.Join(
			noir.Refuse("live lights send too much for the dongle; connect the cable to use them"),
			t.Close(),
		)
	}

	d, err := a.openForLive(ctx, t)
	if err != nil {
		return nil, errors.Join(err, t.Close())
	}

	runCtx, stop := context.WithCancel(context.WithoutCancel(ctx))
	run := &liveRun{
		source:    sources[i],
		device:    d,
		transport: t,
		stop:      stop,
		done:      make(chan struct{}),
	}
	a.live = run
	go a.follow(runCtx, run)

	return run, nil
}

func (a *App) openForLive(ctx context.Context, t noir.Transport) (*noir.Device, error) {
	if err := a.load(); err != nil {
		return nil, err
	}

	d, err := noir.Open(ctx, t)
	if err != nil {
		return nil, err
	}

	raw, err := d.Raw(ctx)
	if err != nil {
		return nil, err
	}
	if reason := a.writeBlock(d, raw); reason != "" {
		return nil, noir.Refuse("%s", reason)
	}

	return d, nil
}

func (a *App) follow(ctx context.Context, run *liveRun) {
	defer close(run.done)

	var latest atomic.Pointer[[]noir.RGB]
	ended := make(chan error, 1)
	go func() {
		ended <- run.source.Run(ctx, func(colors []noir.RGB) {
			if colors == nil {
				latest.Store(nil)
				return
			}

			latest.Store(&colors)
		})
	}()

	err := a.paintLatest(ctx, run, &latest, ended)
	run.stop()

	a.mu.Lock()
	defer a.mu.Unlock()

	// The keyboard may be gone, and it also leaves live mode by itself.
	_ = run.device.EndPaint(context.WithoutCancel(ctx))
	_ = run.transport.Close()

	a.live = nil
	run.err = err
	if err != nil {
		a.liveProblem = message("live lights: "+run.source.ID, err)
	}
}

func (a *App) paintLatest(
	ctx context.Context,
	run *liveRun,
	latest *atomic.Pointer[[]noir.RGB],
	ended <-chan error,
) error {
	tick := time.NewTicker(liveTick)
	defer tick.Stop()

	var shown *[]noir.RGB
	var sent time.Time
	for {
		select {
		case err := <-ended:
			return err
		case <-ctx.Done():
			return <-ended
		case <-tick.C:
		}

		colors := latest.Load()
		if colors == shown && (colors == nil || time.Since(sent) < liveResend) {
			continue
		}

		a.mu.Lock()
		var err error
		if colors == nil {
			err = run.device.EndPaint(ctx)
		} else {
			err = run.device.Paint(ctx, *colors)
		}
		a.mu.Unlock()

		if err != nil {
			run.stop()
			sourceErr := <-ended
			if errors.Is(err, context.Canceled) {
				return sourceErr
			}

			return errors.Join(err, sourceErr)
		}
		shown, sent = colors, time.Now()
	}
}
