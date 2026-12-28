package live

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"ncm/internal/noir"

	"github.com/godbus/dbus/v5"
)

var Sources = []Source{
	{
		Info: Info{
			ID:   "music",
			Name: "Music",
			Help: "Bars follow the sound your computer plays.",
		},
		Run: music,
	},
	{
		Info: Info{
			ID:   "screen",
			Name: "Screen",
			Help: "Keys take the colors of your screen. Your desktop asks which screen to share.",
		},
		Asks: true,
		Run:  screen,
	},
	{
		Info: Info{
			ID:   "notifications",
			Name: "Notifications",
			Help: "Keys flash when a notification arrives. Your normal lighting stays on in between.",
		},
		Run: notifications,
	},
	cpuSource,
}

// watchLoad reports the share of CPU time in use, from 0 to 1.
func watchLoad(ctx context.Context, report func(load float64)) error {
	tick := time.NewTicker(loadEvery)
	defer tick.Stop()

	var busy, total uint64
	for {
		b, t, err := cpuTimes()
		if err != nil {
			return err
		}
		if t > total {
			report(float64(b-busy) / float64(t-total))
		}
		busy, total = b, t

		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

func cpuTimes() (busy uint64, total uint64, err error) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, fmt.Errorf("read CPU load: %w", err)
	}

	line, _, _ := strings.Cut(string(b), "\n")
	fields := strings.Fields(line)
	if len(fields) < 9 {
		return 0, 0, fmt.Errorf("read CPU load: unexpected line %q", line)
	}

	// The first eight times are user, nice, system, idle, iowait, irq, softirq and steal.
	for i, f := range fields[1:9] {
		n, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			return 0, 0, fmt.Errorf("read CPU load: %w", err)
		}

		total += n
		if i != 3 && i != 4 {
			busy += n
		}
	}

	return busy, total, nil
}

func music(ctx context.Context, show Show) error {
	cmd := exec.CommandContext(
		ctx,
		"parec",
		"--device=@DEFAULT_MONITOR@",
		"--format=s16le",
		"--channels=1",
		"--latency-msec=20",
		"--rate="+strconv.Itoa(soundRate),
	)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("listen to sound: %w", err)
	}

	if err := cmd.Start(); errors.Is(err, exec.ErrNotFound) {
		return noir.Refuse("install parec to follow music; it is in the package pulseaudio-utils or libpulse")
	} else if err != nil {
		return fmt.Errorf("listen to sound: %w", err)
	}

	err = followSound(out, show)
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return nil
	}

	return fmt.Errorf("listen to sound: %w", errors.Join(err, waitErr))
}

const (
	pulses     = 3
	pulseTime  = 400 * time.Millisecond
	pulseFrame = 33 * time.Millisecond
)

// notifications watches the session bus instead of being the notification service, so it sees
// what every app shows.
func notifications(ctx context.Context, show Show) error {
	conn, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return fmt.Errorf("watch notifications: %w", err)
	}
	defer func() { _ = conn.Close() }()

	rules := []string{
		"type='method_call',interface='org.freedesktop.Notifications',member='Notify'",
		"type='method_call',interface='org.gtk.Notifications',member='AddNotification'",
	}
	if err := conn.BusObject().
		CallWithContext(ctx, "org.freedesktop.DBus.Monitoring.BecomeMonitor", 0, rules, uint32(0)).
		Err; err != nil {
		return fmt.Errorf("watch notifications: %w", err)
	}

	seen := make(chan *dbus.Message, 16)
	conn.Eavesdrop(seen)

	for {
		select {
		case <-ctx.Done():
			return nil
		case m, ok := <-seen:
			if !ok {
				return errors.New("watch notifications: the session bus closed the connection")
			}
			if m.Type != dbus.TypeMethodCall {
				continue
			}
		}

		flash(ctx, show)
		for len(seen) > 0 {
			<-seen
		}
	}
}

func flash(ctx context.Context, show Show) {
	defer show(nil)

	tick := time.NewTicker(pulseFrame)
	defer tick.Stop()

	start := time.Now()
	for time.Since(start) < pulses*pulseTime {
		at := float64(time.Since(start)%pulseTime) / float64(pulseTime)
		show(paint(func(float64, float64) noir.RGB { return hue(0.08, 1-at) }))

		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
