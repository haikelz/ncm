// Package hid finds and opens the Timeless82 configuration interface.
package hid

import (
	"context"
	"errors"
	"os"
	"syscall"
	"time"
)

const (
	reportLen = 64
	configID  = 0x04
	lockWait  = 5 * time.Second
	lockRetry = 50 * time.Millisecond
)

var (
	ErrNotFound     = errors.New("no Timeless82 found on USB; connect the cable and set the keyboard to wired mode")
	ErrBusy         = errors.New("another ncm process is using the keyboard")
	ErrDisconnected = errors.New("keyboard disconnected")
	ErrNoPermission = errors.New("no permission to open the keyboard")
	ErrMacBlocked   = errors.New("macOS blocks NCM from the keyboard")
)

type Info struct {
	Path    string
	Name    string
	Version uint16 // USB bcdDevice, which is the firmware version
}

// lock keeps a second ncm process out, because each would receive the other's replies.
func lock(ctx context.Context, f *os.File) error {
	raw, err := f.SyscallConn()
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeoutCause(ctx, lockWait, ErrBusy)
	defer cancel()

	retry := time.NewTicker(lockRetry)
	defer retry.Stop()

	for {
		var held error
		if err := raw.Control(func(fd uintptr) {
			held = syscall.Flock(int(fd), syscall.LOCK_EX|syscall.LOCK_NB)
		}); err != nil {
			return err
		}
		if !errors.Is(held, syscall.EWOULDBLOCK) {
			return held
		}

		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-retry.C:
		}
	}
}

// Read returns the next configuration reply.
func (c *Conn) Read(ctx context.Context) ([]byte, error) {
	select {
	case r, ok := <-c.replies:
		if !ok {
			return nil, ErrDisconnected
		}

		return r, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Discard drops the replies that already arrived.
func (c *Conn) Discard() error {
	for {
		select {
		case _, ok := <-c.replies:
			if !ok {
				return ErrDisconnected
			}
		default:
			return nil
		}
	}
}
