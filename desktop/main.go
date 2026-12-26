// Command ncm-desktop shows NCM in its own window on Linux and macOS.
package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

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

	srv := &http.Server{Handler: a.Handler()}
	go srv.Serve(l)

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
		// Closing the window lets a change that is being sent to the keyboard finish.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		srv.Shutdown(ctx)
	})

	return mygo.App.Run()
}
