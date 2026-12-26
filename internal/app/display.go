package app

import (
	"context"
	"errors"
	"time"

	"ncm/internal/live"
	"ncm/internal/noir"
)

// maxDisplayUpdates spares the keyboard's storage. Each update erases all of the picture
// memory, and flash chips typically last about 100,000 erases.
const maxDisplayUpdates = 100

type displayRun struct {
	source live.Display
	stop   context.CancelFunc
	done   chan struct{}
	err    error // set before done closes
}

func (a *App) Display() LiveStatus {
	a.mu.Lock()
	defer a.mu.Unlock()

	s := LiveStatus{Problem: a.displayProblem}
	for _, d := range live.Displays {
		s.Sources = append(s.Sources, d.Info)
	}
	if a.display != nil {
		s.Running = a.display.source.ID
	}

	return s
}

// StartDisplay replaces the pictures on the keyboard with one that follows the computer.
func (a *App) StartDisplay(ctx context.Context, id string) error {
	_, err := a.startDisplay(ctx, id)

	return err
}

// RunDisplay runs a live display until ctx ends or it fails.
func (a *App) RunDisplay(ctx context.Context, id string) error {
	run, err := a.startDisplay(ctx, id)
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

func (a *App) StopDisplay() {
	a.mu.Lock()
	run := a.display
	a.displayProblem = ""
	a.mu.Unlock()

	if run != nil {
		run.stop()
		<-run.done
	}
}

func (a *App) startDisplay(ctx context.Context, id string) (*displayRun, error) {
	source, ok := live.FindDisplay(id)
	if !ok {
		return nil, noir.Refuse("there is no live display named %q on this system", id)
	}

	a.StopDisplay()
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.display != nil {
		return nil, noir.Refuse("another live display just started; try again")
	}

	runCtx, stop := context.WithCancel(context.WithoutCancel(ctx))
	run := &displayRun{
		source: source,
		stop:   stop,
		done:   make(chan struct{}),
	}
	a.display = run
	go a.followDisplay(runCtx, run)

	return run, nil
}

func (a *App) followDisplay(ctx context.Context, run *displayRun) {
	defer close(run.done)

	err := run.source.Run(ctx, func(f noir.Frame) error { return a.updateDisplay(ctx, f) })
	if errors.Is(err, context.Canceled) {
		err = nil
	}
	run.stop()

	a.mu.Lock()
	defer a.mu.Unlock()

	a.display = nil
	run.err = err
	if err != nil {
		a.displayProblem = message("live display: "+run.source.ID, err)
	}
}

func (a *App) updateDisplay(ctx context.Context, f noir.Frame) error {
	return a.write(ctx, func(ctx context.Context, d *noir.Device, next *State) error {
		today := time.Now().Format(time.DateOnly)
		if next.DisplayDay != today {
			next.DisplayDay, next.DisplayUpdates = today, 0
		}
		if next.DisplayUpdates >= maxDisplayUpdates {
			return noir.Refuse(
				"the display changed %d times today, so NCM stopped to spare the keyboard's storage; start it again tomorrow",
				maxDisplayUpdates,
			)
		}
		next.DisplayUpdates++

		s, err := d.Settings(ctx)
		if err != nil {
			return err
		}

		return d.SetScreen(ctx, []noir.Frame{f}, s.FrameMS)
	})
}
