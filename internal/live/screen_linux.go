package live

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"ncm/internal/noir"

	"github.com/godbus/dbus/v5"
)

const (
	portalName   = "org.freedesktop.portal.Desktop"
	portalPath   = "/org/freedesktop/portal/desktop"
	portalCast   = "org.freedesktop.portal.ScreenCast."
	shareMonitor = uint32(1)

	screenCols = 17
	screenRows = 6
)

// screen asks the desktop to share a screen and scales it to about one pixel per key.
func screen(ctx context.Context, show Show) error {
	conn, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return fmt.Errorf("share screen: %w", err)
	}
	defer func() { _ = conn.Close() }()

	node, remote, err := shareScreen(ctx, conn)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}

		return err
	}
	defer func() { _ = remote.Close() }()

	// The command receives the shared screen as file descriptor 3.
	cmd := exec.CommandContext(
		ctx,
		"gst-launch-1.0",
		"-q",
		"pipewiresrc", "fd=3", fmt.Sprintf("path=%d", node), "keepalive-time=100",
		"!", "videorate", "drop-only=true",
		"!", "videoconvertscale", "method=bilinear2",
		"!", fmt.Sprintf("video/x-raw,format=RGBx,width=%d,height=%d,pixel-aspect-ratio=1/1,max-framerate=30/1", screenCols, screenRows),
		"!", "fdsink", "fd=1",
	)
	cmd.ExtraFiles = []*os.File{remote}

	var problem strings.Builder
	cmd.Stderr = &problem
	out, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("read screen: %w", err)
	}

	if err := cmd.Start(); errors.Is(err, exec.ErrNotFound) {
		return noir.Refuse("install GStreamer with its PipeWire plugin to follow the screen")
	} else if err != nil {
		return fmt.Errorf("read screen: %w", err)
	}

	err = followScreen(out, show)
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return nil
	}

	return fmt.Errorf("read screen: %w: %s", errors.Join(err, waitErr), problem.String())
}

func followScreen(r io.Reader, show Show) error {
	picture := make([]byte, screenCols*screenRows*4)
	for {
		if _, err := io.ReadFull(r, picture); err != nil {
			return err
		}

		show(paint(func(x float64, y float64) noir.RGB {
			col := min(int(x*screenCols), screenCols-1)
			row := min(int(y*screenRows), screenRows-1)

			return noir.RGB(picture[(row*screenCols+col)*4:][:3])
		}))
	}
}

func shareScreen(ctx context.Context, conn *dbus.Conn) (uint32, *os.File, error) {
	portal := conn.Object(portalName, portalPath)

	res, err := ask(ctx, conn, "CreateSession", map[string]dbus.Variant{
		"session_handle_token": dbus.MakeVariant("ncm"),
	})
	if err != nil {
		return 0, nil, err
	}

	var handle string
	if err := res["session_handle"].Store(&handle); err != nil {
		return 0, nil, fmt.Errorf("share screen: %w", err)
	}
	session := dbus.ObjectPath(handle)

	if _, err := ask(ctx, conn, "SelectSources", map[string]dbus.Variant{
		"types": dbus.MakeVariant(shareMonitor),
	}, session); err != nil {
		return 0, nil, err
	}

	res, err = ask(ctx, conn, "Start", nil, session, "")
	if err != nil {
		return 0, nil, err
	}

	var streams []struct {
		Node       uint32
		Properties map[string]dbus.Variant
	}
	if err := res["streams"].Store(&streams); err != nil || len(streams) == 0 {
		return 0, nil, fmt.Errorf("share screen: the desktop gave no stream: %w", err)
	}

	var fd dbus.UnixFD
	if err := portal.
		CallWithContext(ctx, portalCast+"OpenPipeWireRemote", 0, session, map[string]dbus.Variant{}).
		Store(&fd); err != nil {
		return 0, nil, fmt.Errorf("share screen: %w", err)
	}

	return streams[0].Node, os.NewFile(uintptr(fd), "pipewire"), nil
}

// ask calls a portal method and waits for its answer, which arrives as a signal once the person
// has decided.
func ask(
	ctx context.Context,
	conn *dbus.Conn,
	method string,
	options map[string]dbus.Variant,
	args ...any,
) (map[string]dbus.Variant, error) {
	token := "ncm" + method
	sender := strings.ReplaceAll(strings.TrimPrefix(conn.Names()[0], ":"), ".", "_")
	request := dbus.ObjectPath(portalPath + "/request/" + sender + "/" + token)

	match := []dbus.MatchOption{
		dbus.WithMatchObjectPath(request),
		dbus.WithMatchInterface("org.freedesktop.portal.Request"),
	}
	if err := conn.AddMatchSignalContext(ctx, match...); err != nil {
		return nil, fmt.Errorf("share screen: %w", err)
	}

	answers := make(chan *dbus.Signal, 4)
	conn.Signal(answers)
	defer conn.RemoveSignal(answers)

	all := map[string]dbus.Variant{"handle_token": dbus.MakeVariant(token)}
	for k, v := range options {
		all[k] = v
	}
	if err := conn.Object(portalName, portalPath).
		CallWithContext(ctx, portalCast+method, 0, append(args, all)...).
		Err; err != nil {
		return nil, fmt.Errorf("share screen: %s: %w", method, err)
	}

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case s, ok := <-answers:
			if !ok {
				return nil, errors.New("share screen: the session bus closed the connection")
			}
			if s.Path != request {
				continue
			}

			var code uint32
			var results map[string]dbus.Variant
			if err := dbus.Store(s.Body, &code, &results); err != nil {
				return nil, fmt.Errorf("share screen: %s: %w", method, err)
			}
			if code != 0 {
				return nil, noir.Refuse("no screen was shared, so the lights cannot follow it")
			}

			return results, nil
		}
	}
}
