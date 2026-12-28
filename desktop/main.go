// Command ncm-desktop shows NCM in its own window on Linux and macOS.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"

	"ncm/internal/app"

	"github.com/egoist/mygo"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "ncm-desktop:", err)
		os.Exit(1)
	}
}

func run() error {
	sim := flag.Bool("sim", false, "use a simulated keyboard")
	flag.Parse()

	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}

	a, err := app.Default(*sim)
	if err != nil {
		return err
	}
	state, err := a.State()
	if err != nil {
		return err
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen on this computer: %w", err)
	}

	w := &window{url: "http://" + l.Addr().String()}
	a.Window = w
	a.Version = mygo.App.Version()

	ctx, stop := context.WithCancel(context.Background())
	defer stop()

	served := make(chan error, 1)
	go func() { served <- a.Serve(ctx, l) }()

	mygo.App.WhenReady(func() {
		w.KeepRunning(state.Options.Background)
		if !mygo.App.WasOpenedAtLogin() {
			w.open()
		}
	})
	mygo.App.OnSecondInstance(func([]string, string) { w.open() })
	mygo.App.OnActivate(func(bool) { w.open() })
	mygo.App.OnWindowAllClosed(func() {
		if !w.keepRunning.Load() {
			mygo.App.Quit()
		}
	})
	mygo.App.OnQuit(func() {
		// macOS may end the process right after this returns, so the wait belongs here.
		stop()
		if err := <-served; err != nil {
			slog.Error("stop the page's server", "error", err)
		}
	})

	return mygo.App.Run()
}
