// Command ncm controls a Noir Timeless82 v1 keyboard on Linux and macOS.
package main

import (
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"

	"ncm/internal/app"
	"ncm/internal/noir"
)

const usage = `ncm controls a Noir Timeless82 v1 over its USB cable.

Usage:
  ncm serve [--addr 127.0.0.1:8282] [--sim]   open the web interface
  ncm probe                                   print what the keyboard reports; changes nothing
  ncm light [--mode Normal] [--color #ff0000] [--brightness 0-4] [--speed 0-4] [--rainbow=false]
  ncm set [--polling 1000] [--nkro=true] [--winlock=false] [--swap-wasd=false]
          [--screen Status|Rocket|Timeless82|Turntable|Pictures]
  ncm keys [CapsLock=Esc F1=LCtrl+C ...]      replace the keymap; no arguments resets every key
  ncm screen [--fit fill|stretch|whole] [--invert] [--dither=false] [--threshold 128] [--frame-ms 100] FILE
  ncm clock                                   set the display clock to this computer's time
  ncm backup                                  save the keyboard's settings
  ncm restore FILE
`

func main() {
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "ncm:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Print(usage)
		return nil
	}
	cmd, args := args[0], args[1:]
	fl := flag.NewFlagSet("ncm "+cmd, flag.ContinueOnError)
	a, err := app.Default(false)
	if err != nil {
		return err
	}
	switch cmd {
	case "serve":
		return serve(a, fl, args)
	case "probe":
		return probe(a)
	case "light", "set":
		return settings(a, cmd, fl, args)
	case "keys":
		return keys(a, args)
	case "screen":
		return screen(a, fl, args)
	case "clock":
		return a.SyncClock()
	case "backup":
		path, err := a.Backup()
		if err == nil {
			fmt.Println(path)
		}
		return err
	case "restore":
		if len(args) != 1 {
			return errors.New("usage: ncm restore FILE")
		}
		b, err := os.ReadFile(args[0])
		if err != nil {
			return err
		}
		return a.Restore(b)
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	}
	return fmt.Errorf("unknown command %q; run ncm help", cmd)
}

func serve(a *app.App, fl *flag.FlagSet, args []string) error {
	addr := fl.String("addr", "127.0.0.1:8282", "loopback address to listen on")
	sim := fl.Bool("sim", false, "use a simulated keyboard")
	if err := fl.Parse(args); err != nil {
		return err
	}
	if *sim {
		var err error
		if a, err = app.Default(true); err != nil {
			return err
		}
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("%s is not a loopback address; NCM has no login, so it only listens on this computer", host)
	}
	l, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	fmt.Printf("NCM is running at http://%s\n", l.Addr())
	return http.Serve(l, a.Handler())
}

func probe(a *app.App) error {
	s, err := a.Status()
	if s.Raw.Info != nil {
		fmt.Printf("device   %s, firmware %s, %s\nprofile  %d\n", s.Name, s.Version, s.Path, s.Profile)
		fmt.Printf("info     % x\nconfig   % x\nfactory  % x\nleds     % x\n", s.Raw.Info, s.Raw.Config, s.Raw.Factory, s.Raw.LEDs)
	}
	if err != nil {
		return err
	}
	fmt.Printf("settings %+v\n", s.Settings)
	if s.WriteBlocked != "" {
		fmt.Println("writes are blocked:", s.WriteBlocked)
	}
	if b, err := a.Battery(); err != nil {
		fmt.Println("battery ", err)
	} else {
		fmt.Printf("battery  %d%%, charging %t\n", b.Percent, b.Charging)
	}
	return nil
}

func settings(a *app.App, cmd string, fl *flag.FlagSet, args []string) error {
	var changes []func(*noir.Settings) error
	on := func(name, help string, set func(*noir.Settings, string) error) {
		fl.Func(name, help, func(v string) error {
			changes = append(changes, func(s *noir.Settings) error { return set(s, v) })
			return nil
		})
	}
	level := func(name, help string, field func(*noir.Settings) *uint8) {
		on(name, help, func(s *noir.Settings, v string) error {
			n, err := strconv.ParseUint(v, 10, 8)
			*field(s) = uint8(n)
			return err
		})
	}
	named := func(name, help string, list []noir.Mode, field func(*noir.Settings) *uint8) {
		on(name, help, func(s *noir.Settings, v string) error {
			for _, m := range list {
				if strings.EqualFold(m.Name, v) {
					*field(s) = m.ID
					return nil
				}
			}
			return fmt.Errorf("unknown %s %q", name, v)
		})
	}
	flagBool := func(name, help string, field func(*noir.Settings) *bool) {
		fl.BoolFunc(name, help, func(v string) error {
			b, err := strconv.ParseBool(v)
			changes = append(changes, func(s *noir.Settings) error { *field(s) = b; return nil })
			return err
		})
	}
	if cmd == "light" {
		named("mode", "effect name", noir.Modes, func(s *noir.Settings) *uint8 { return &s.Mode })
		on("color", "#rrggbb", func(s *noir.Settings, v string) (err error) {
			s.Color, err = noir.ParseRGB(v)
			return err
		})
		level("brightness", "0 to 4", func(s *noir.Settings) *uint8 { return &s.Brightness })
		level("speed", "0 (slow) to 4 (fast)", func(s *noir.Settings) *uint8 { return &s.Speed })
		level("direction", "0 to 3", func(s *noir.Settings) *uint8 { return &s.Direction })
		level("slot", "per-key color set, 0 to 4", func(s *noir.Settings) *uint8 { return &s.ColorSlot })
		flagBool("rainbow", "use many colors", func(s *noir.Settings) *bool { return &s.Rainbow })
	} else {
		on("polling", "125, 250, 500 or 1000 Hz", func(s *noir.Settings, v string) (err error) {
			s.PollingHz, err = strconv.Atoi(v)
			return err
		})
		named("screen", "what the display shows: Status, Rocket, Timeless82, Turntable or Pictures", noir.Screens, func(s *noir.Settings) *uint8 { return &s.Screen })
		flagBool("nkro", "report every pressed key", func(s *noir.Settings) *bool { return &s.NKRO })
		flagBool("winlock", "disable the Windows key", func(s *noir.Settings) *bool { return &s.WinLock })
		flagBool("swap-wasd", "swap WASD with the arrow keys", func(s *noir.Settings) *bool { return &s.SwapWASD })
	}
	if err := fl.Parse(args); err != nil {
		return err
	}
	if len(changes) == 0 || fl.NArg() > 0 {
		return fmt.Errorf("nothing to change; run ncm %s -h", cmd)
	}
	return a.UpdateSettings(func(s *noir.Settings) error {
		for _, change := range changes {
			if err := change(s); err != nil {
				return err
			}
		}
		return nil
	})
}

func keys(a *app.App, args []string) error {
	m := map[int]string{}
	for _, arg := range args {
		from, to, ok := strings.Cut(arg, "=")
		if !ok {
			return fmt.Errorf("%q is not in the form Key=Action", arg)
		}
		found := false
		for _, k := range noir.Keys {
			if strings.EqualFold(k.Default, from) {
				m[k.ID], found = to, true
			}
		}
		if !found {
			return fmt.Errorf("no key named %q", from)
		}
	}
	return a.SetKeymap(m)
}

func screen(a *app.App, fl *flag.FlagSet, args []string) error {
	var o noir.ScreenOptions
	fl.StringVar((*string)(&o.Fit), "fit", string(noir.FitFill), "fill crops the picture to the display, stretch distorts it, whole adds black bars")
	fl.BoolVar(&o.Invert, "invert", false, "swap lit and dark pixels")
	fl.BoolVar(&o.Dither, "dither", true, "imitate shades with dots, best for color pictures")
	fl.IntVar(&o.Threshold, "threshold", 128, "brightness from which a pixel is lit")
	ms := fl.Int("frame-ms", 0, "time per frame; 0 uses the GIF's own")
	if err := fl.Parse(args); err != nil {
		return err
	}
	if fl.NArg() != 1 {
		return errors.New("usage: ncm screen [flags] FILE")
	}
	b, err := os.ReadFile(fl.Arg(0))
	if err != nil {
		return err
	}
	frames, own, err := noir.DecodeScreen(b, o)
	if err != nil {
		return err
	}
	if *ms == 0 {
		*ms = max(own, 100)
	}
	return a.SetScreen(frames, *ms)
}
