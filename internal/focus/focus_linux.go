package focus

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/godbus/dbus/v5"
)

const (
	uuid     = "ncm-focus@haikelz.github.io"
	shell    = "org.gnome.Shell"
	path     = "/io/github/haikelz/ncm/Focus"
	api      = "io.github.haikelz.ncm.Focus"
	changed  = "org.freedesktop.DBus.Properties.PropertiesChanged"
	settings = "org.gnome.shell"
	enabled  = "enabled-extensions"
)

//go:embed extension
var files embed.FS

func Check(ctx context.Context) (State, []App) {
	conn, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return Unsupported, nil
	}
	defer func() { _ = conn.Close() }()

	var shellRuns bool
	if err := conn.BusObject().
		CallWithContext(ctx, "org.freedesktop.DBus.NameHasOwner", 0, shell).
		Store(&shellRuns); err != nil || !shellRuns {
		return Unsupported, nil
	}

	running, err := conn.Object(shell, path).GetProperty(api + ".Running")
	if err != nil {
		if _, err := os.Stat(filepath.Join(folder(), "metadata.json")); err == nil {
			return NeedsLogin, nil
		}

		return Missing, nil
	}

	var apps []App
	if err := running.Store(&apps); err != nil {
		return Missing, nil
	}

	return Ready, apps
}

// Watch reports the app in front now and after each change, until ctx ends.
func Watch(ctx context.Context, report func(app string)) error {
	conn, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return fmt.Errorf("watch apps: %w", err)
	}
	defer func() { _ = conn.Close() }()

	if err := conn.AddMatchSignalContext(ctx, dbus.WithMatchObjectPath(path)); err != nil {
		return fmt.Errorf("watch apps: %w", err)
	}
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)

	now, err := conn.Object(shell, path).GetProperty(api + ".App")
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		return ErrNotReady
	}
	app, _ := now.Value().(string)
	report(app)

	for {
		select {
		case <-ctx.Done():
			return nil
		case s, ok := <-signals:
			if !ok {
				return errors.New("watch apps: the session bus closed the connection")
			}
			if s.Name != changed || len(s.Body) < 2 {
				continue
			}

			values, _ := s.Body[1].(map[string]dbus.Variant)
			if app, ok := values["App"].Value().(string); ok {
				report(app)
			}
		}
	}
}

func folder() string {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(os.Getenv("HOME"), ".local", "share")
	}

	return filepath.Join(data, "gnome-shell", "extensions", uuid)
}

// Install adds the GNOME extension for this user. GNOME loads it at the next login.
func Install(ctx context.Context) error {
	if err := os.MkdirAll(folder(), 0o755); err != nil {
		return fmt.Errorf("install extension: %w", err)
	}

	for _, name := range []string{"metadata.json", "extension.js"} {
		b, err := files.ReadFile("extension/" + name)
		if err != nil {
			return fmt.Errorf("install extension: %w", err)
		}
		if err := os.WriteFile(filepath.Join(folder(), name), b, 0o644); err != nil {
			return fmt.Errorf("install extension: %w", err)
		}
	}

	// GNOME's own command refuses extensions that it has not loaded yet.
	list, err := exec.CommandContext(ctx, "gsettings", "get", settings, enabled).Output()
	if err != nil {
		return fmt.Errorf("turn on extension: %w", err)
	}

	next, change := withExtension(string(list))
	if !change {
		return nil
	}
	if err := exec.CommandContext(ctx, "gsettings", "set", settings, enabled, next).Run(); err != nil {
		return fmt.Errorf("turn on extension: %w", err)
	}

	return nil
}

// withExtension adds NCM's extension to a list such as "['a', 'b']" or "@as []".
func withExtension(list string) (string, bool) {
	list = strings.TrimSpace(strings.TrimPrefix(list, "@as "))
	quoted := "'" + uuid + "'"
	if strings.Contains(list, quoted) {
		return list, false
	}
	if list == "[]" {
		return "[" + quoted + "]", true
	}

	return strings.TrimSuffix(list, "]") + ", " + quoted + "]", true
}
