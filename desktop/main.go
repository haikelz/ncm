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

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen on this computer: %w", err)
	}

	a.Version = mygo.App.Version()

	ctx, stop := context.WithCancel(context.Background())
	defer stop()

	served := make(chan error, 1)
	go func() { served <- a.Serve(ctx, l) }()

	var window *mygo.Window
	mygo.App.WhenReady(func() {
		window = mygo.NewWindow(mygo.WindowOptions{
			Title:  "NCM",
			URL:    "http://" + l.Addr().String(),
			Width:  1180,
			Height: 940,
			Page: mygo.PageOptions{
				// Without a disk cache, an updated NCM never shows an old page.
				Session: mygo.NewEphemeralSession(),
			},
		})
	})
	mygo.App.OnSecondInstance(func([]string, string) {
		if window != nil {
			window.Restore()
			window.Focus()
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
