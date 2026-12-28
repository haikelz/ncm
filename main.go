// Command ncm controls a Noir Timeless82 v1 keyboard on Linux and macOS.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"

	"ncm/internal/app"
	"ncm/internal/live"
	"ncm/internal/noir"
)

var version string // set by the Makefile

const usage = `ncm controls a Noir Timeless82 v1 over its USB cable.

Usage:
  ncm serve [--addr 127.0.0.1:8282] [--sim]   open the web interface
  ncm probe                                   print what the keyboard reports; changes nothing
  ncm light [--mode Normal] [--color #ff0000] [--brightness 0-4] [--speed 0-4] [--rainbow=false]
  ncm live [--sim] [--display] SOURCE         let the lights or the display follow something until Ctrl+C
  ncm rules                                   change typed keys by your saved rules until Ctrl+C
  ncm set [--polling 1000] [--nkro=true] [--winlock=false] [--swap-wasd=false]
          [--screen Status|Rocket|Timeless82|Turntable|Pictures]
  ncm keys [CapsLock=Esc F1=LCtrl+C ...]      replace the keymap; no arguments resets every key
  ncm screen [--fit fill|stretch|whole] [--invert] [--dither=false] [--threshold 128] [--frame-ms 100] FILE
  ncm clock                                   set the display clock to this computer's time
  ncm backup                                  save the settings, keys, macros and key colors
  ncm restore FILE                            bring a backup back
  ncm export FILE                             save the lights, keys and macros to share them
  ncm import FILE                             use such a file; saves a backup first
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// The first Ctrl+C lets a change to the keyboard finish. The second one ends NCM at once.
	context.AfterFunc(ctx, stop)

	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "ncm:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		fmt.Print(usage)
		return nil
	}

	a, err := app.Default(false)
	if err != nil {
		return err
	}

	cmd, args := args[0], args[1:]
	fl := flag.NewFlagSet("ncm "+cmd, flag.ContinueOnError)

	switch cmd {
	case "serve":
		return serve(ctx, a, fl, args)
	case "probe":
		return probe(ctx, a)
	case "light":
		return light(ctx, a, fl, args)
	case "live":
		return liveLights(ctx, a, fl, args)
	case "rules":
		return a.RunRules(ctx)
	case "set":
		return set(ctx, a, fl, args)
	case "keys":
		return keys(ctx, a, args)
	case "screen":
		return screen(ctx, a, fl, args)
	case "clock":
		return a.SyncClock(ctx)
	case "backup":
		return backup(ctx, a)
	case "restore":
		return restore(ctx, a, args)
	case "export":
		return export(ctx, a, args)
	case "import":
		return useSetup(ctx, a, args)
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	}

	return fmt.Errorf("unknown command %q; run ncm help", cmd)
}

func serve(
	ctx context.Context,
	a *app.App,
	fl *flag.FlagSet,
	args []string,
) error {
	addr := fl.String("addr", "127.0.0.1:8282", "loopback address to listen on")
	sim := fl.Bool("sim", false, "use a simulated keyboard")
	if err := fl.Parse(args); err != nil {
		return err
	}

	host, _, err := net.SplitHostPort(*addr)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("%s is not a loopback address; NCM has no login, so it only listens on this computer", host)
	}

	if *sim {
		a, err = app.Default(true)
		if err != nil {
			return err
		}
	}

	a.Version = version

	l, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	fmt.Printf("NCM is running at http://%s\n", l.Addr())

	return a.Serve(ctx, l)
}

func probe(ctx context.Context, a *app.App) error {
	s, err := a.Status(ctx)
	if s.Raw.Info != nil {
		fmt.Printf("device   %s, firmware %s, %s\nprofile  %d\n", s.Name, s.Version, s.Path, s.Profile)
		fmt.Printf(
			"info     % x\nconfig   % x\nfactory  % x\nleds     % x\n",
			s.Raw.Info,
			s.Raw.Config,
			s.Raw.Factory,
			s.Raw.LEDs,
		)
	}
	if err != nil {
		return err
	}

	fmt.Printf("settings %+v\n", s.Settings)
	if s.WriteBlocked != "" {
		fmt.Println("writes are blocked:", s.WriteBlocked)
	}

	b, err := a.Battery(ctx)
	if err != nil {
		fmt.Println("battery ", err)
		return nil
	}
	fmt.Printf("battery  %d%%, charging %t\n", b.Percent, b.Charging)

	return nil
}

func light(
	ctx context.Context,
	a *app.App,
	fl *flag.FlagSet,
	args []string,
) error {
	f := settingFlags{fl: fl}
	f.choice("mode", "effect name", noir.Modes, func(s *noir.Settings) *uint8 { return &s.Mode })
	f.value("color", "#rrggbb", func(s *noir.Settings, v string) error {
		return s.Color.UnmarshalText([]byte(v))
	})
	f.level("brightness", "0 to 4", func(s *noir.Settings) *uint8 { return &s.Brightness })
	f.level("speed", "0 (slow) to 4 (fast)", func(s *noir.Settings) *uint8 { return &s.Speed })
	f.level("direction", "0 to 3", func(s *noir.Settings) *uint8 { return &s.Direction })
	f.level("slot", "per-key color set, 0 to 4", func(s *noir.Settings) *uint8 { return &s.ColorSlot })
	f.toggle("rainbow", "use many colors", func(s *noir.Settings) *bool { return &s.Rainbow })

	return f.apply(ctx, a, args)
}

func liveLights(
	ctx context.Context,
	a *app.App,
	fl *flag.FlagSet,
	args []string,
) error {
	sim := fl.Bool("sim", false, "use a simulated keyboard")
	display := fl.Bool("display", false, "follow on the display instead of the lights")
	if err := fl.Parse(args); err != nil {
		return err
	}
	if fl.NArg() != 1 {
		var lights, displays []string
		for _, s := range live.Sources {
			lights = append(lights, s.ID)
		}
		for _, d := range live.Displays {
			displays = append(displays, d.ID)
		}

		return fmt.Errorf(
			"usage: ncm live SOURCE for lights (%s), or ncm live --display SOURCE (%s)",
			strings.Join(lights, ", "),
			strings.Join(displays, ", "),
		)
	}

	if *sim {
		var err error
		a, err = app.Default(true)
		if err != nil {
			return err
		}
	}

	if *display {
		return a.RunDisplay(ctx, fl.Arg(0))
	}

	return a.RunLive(ctx, fl.Arg(0))
}

func set(
	ctx context.Context,
	a *app.App,
	fl *flag.FlagSet,
	args []string,
) error {
	f := settingFlags{fl: fl}
	f.value("polling", "125, 250, 500 or 1000 Hz", func(s *noir.Settings, v string) error {
		hz, err := strconv.Atoi(v)
		s.PollingHz = hz

		return err
	})
	f.choice(
		"screen",
		"what the display shows: Status, Rocket, Timeless82, Turntable or Pictures",
		noir.Screens,
		func(s *noir.Settings) *uint8 { return &s.Screen },
	)
	f.toggle("nkro", "report every pressed key", func(s *noir.Settings) *bool { return &s.NKRO })
	f.toggle("winlock", "disable the Windows key", func(s *noir.Settings) *bool { return &s.WinLock })
	f.toggle("swap-wasd", "swap WASD with the arrow keys", func(s *noir.Settings) *bool { return &s.SwapWASD })

	return f.apply(ctx, a, args)
}

// settingFlags collects changes from flags, so that settings without a flag keep their value.
type settingFlags struct {
	fl      *flag.FlagSet
	changes []func(*noir.Settings) error
}

func (f *settingFlags) value(
	name string,
	help string,
	set func(*noir.Settings, string) error,
) {
	f.fl.Func(name, help, func(v string) error {
		f.changes = append(f.changes, func(s *noir.Settings) error { return set(s, v) })
		return nil
	})
}

func (f *settingFlags) level(
	name string,
	help string,
	field func(*noir.Settings) *uint8,
) {
	f.value(name, help, func(s *noir.Settings, v string) error {
		n, err := strconv.ParseUint(v, 10, 8)
		if err != nil {
			return fmt.Errorf("parse %s: %w", name, err)
		}

		*field(s) = uint8(n)

		return nil
	})
}

func (f *settingFlags) choice(
	name string,
	help string,
	list []noir.Mode,
	field func(*noir.Settings) *uint8,
) {
	f.value(name, help, func(s *noir.Settings, v string) error {
		for _, m := range list {
			if strings.EqualFold(m.Name, v) {
				*field(s) = m.ID
				return nil
			}
		}

		return fmt.Errorf("unknown %s %q", name, v)
	})
}

func (f *settingFlags) toggle(
	name string,
	help string,
	field func(*noir.Settings) *bool,
) {
	f.fl.BoolFunc(name, help, func(v string) error {
		on, err := strconv.ParseBool(v)
		if err != nil {
			return err
		}

		f.changes = append(f.changes, func(s *noir.Settings) error {
			*field(s) = on
			return nil
		})

		return nil
	})
}

func (f *settingFlags) apply(ctx context.Context, a *app.App, args []string) error {
	if err := f.fl.Parse(args); err != nil {
		return err
	}
	if len(f.changes) == 0 || f.fl.NArg() > 0 {
		return fmt.Errorf("nothing to change; run %s -h", f.fl.Name())
	}

	return a.UpdateSettings(ctx, func(s *noir.Settings) error {
		for _, change := range f.changes {
			if err := change(s); err != nil {
				return err
			}
		}

		return nil
	})
}

func keys(ctx context.Context, a *app.App, args []string) error {
	keymap := map[int]string{}
	for _, arg := range args {
		from, to, ok := strings.Cut(arg, "=")
		if !ok {
			return fmt.Errorf("%q is not in the form Key=Action", arg)
		}

		i := slices.IndexFunc(noir.Keys, func(k noir.Key) bool {
			return strings.EqualFold(k.Default, from)
		})
		if i < 0 {
			return fmt.Errorf("no key named %q", from)
		}

		keymap[noir.Keys[i].ID] = to
	}

	return a.SetKeymap(ctx, keymap)
}

func screen(
	ctx context.Context,
	a *app.App,
	fl *flag.FlagSet,
	args []string,
) error {
	fit := fl.String("fit", string(noir.FitFill), "fill crops the picture to the display, stretch distorts it, whole adds black bars")
	invert := fl.Bool("invert", false, "swap lit and dark pixels")
	dither := fl.Bool("dither", true, "imitate shades with dots, best for color pictures")
	threshold := fl.Int("threshold", 128, "brightness from which a pixel is lit")
	frameMS := fl.Int("frame-ms", 0, "time per frame; 0 uses the GIF's own")
	if err := fl.Parse(args); err != nil {
		return err
	}
	if fl.NArg() != 1 {
		return errors.New("usage: ncm screen [flags] FILE")
	}

	picture, err := os.ReadFile(fl.Arg(0))
	if err != nil {
		return err
	}

	frames, ownMS, err := noir.DecodeScreen(picture, noir.ScreenOptions{
		Fit:       noir.Fit(*fit),
		Threshold: *threshold,
		Invert:    *invert,
		Dither:    *dither,
	})
	if err != nil {
		return err
	}

	if *frameMS == 0 {
		*frameMS = max(ownMS, 100)
	}

	return a.SetScreen(ctx, frames, *frameMS)
}

func backup(ctx context.Context, a *app.App) error {
	path, err := a.Backup(ctx)
	if err != nil {
		return err
	}
	fmt.Println(path)

	return nil
}

func restore(ctx context.Context, a *app.App, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: ncm restore FILE")
	}

	saved, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}

	return a.Restore(ctx, saved)
}

func export(ctx context.Context, a *app.App, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: ncm export FILE")
	}

	setup, err := a.Setup(ctx)
	if err != nil {
		return err
	}

	return os.WriteFile(args[0], setup, 0o644)
}

func useSetup(ctx context.Context, a *app.App, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: ncm import FILE")
	}

	setup, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}

	return a.UseSetup(ctx, setup)
}
