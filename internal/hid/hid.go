// Package hid finds and opens the Timeless82 configuration interface.
package hid

import (
	"errors"
	"os"
	"syscall"
	"time"
)

const (
	reportLen = 64
	configID  = 0x04
	lockWait  = 5 * time.Second
)

var ErrNotFound = errors.New("no Timeless82 found on USB; connect the cable and set the keyboard to wired mode")

type Info struct {
	Path    string
	Name    string
	Version uint16 // USB bcdDevice, which is the firmware version
}

// lock keeps a second ncm process out, because each would receive the other's replies.
func lock(f *os.File) error {
	raw, err := f.SyscallConn()
	if err != nil {
		return err
	}
	deadline := time.Now().Add(lockWait)
	for {
		var held error
		if err := raw.Control(func(fd uintptr) { held = syscall.Flock(int(fd), syscall.LOCK_EX|syscall.LOCK_NB) }); err != nil {
			return err
		}
		if !errors.Is(held, syscall.EWOULDBLOCK) {
			return held
		}
		if time.Now().After(deadline) {
			return errors.New("another ncm process is using the keyboard")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Read returns the next configuration reply. A zero timeout only checks for a waiting one.
func (c *Conn) Read(timeout time.Duration) ([]byte, error) {
	var r []byte
	ok := true
	if timeout <= 0 {
		select {
		case r, ok = <-c.replies:
		default:
			return nil, os.ErrDeadlineExceeded
		}
	} else {
		select {
		case r, ok = <-c.replies:
		case <-time.After(timeout):
			return nil, os.ErrDeadlineExceeded
		}
	}
	if !ok {
		return nil, errors.New("keyboard disconnected")
	}
	return r, nil
}
