package remap

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"ncm/internal/noir"
)

const Supported = true

const (
	keyboardVendor  = "320f"
	keyboardProduct = "5055"

	evSyn    = 0
	evKey    = 1
	evRep    = 20
	keyMax   = 0x2ff
	eventLen = 24

	grab         = 0x40044590
	keysDown     = 0x80604518 // reads 96 bytes, one bit per key
	createDevice = 0x5501
	setupDevice  = 0x405c5503
	setEventKind = 0x40045564
	setKey       = 0x40045565
	busVirtual   = 6

	releaseWait = 3 * time.Second
	openWait    = 300 * time.Millisecond // for the desktop to notice the virtual keyboard
)

var errNoAccess = noir.Refuse(
	"NCM has no permission to change typed keys; install packaging/linux/71-noir-timeless82-keys.rules as the README explains, then replug the keyboard",
)

// Run applies rules until ctx ends. It takes the keyboard's typed keys for itself and types the
// result on a virtual keyboard. The system gives the keys back when NCM ends in any way.
func Run(ctx context.Context, rules Rules, apps <-chan string) (err error) {
	p, err := rules.compile()
	if err != nil {
		return err
	}

	nodes, err := keyboardNodes("/sys/class/input")
	if err != nil {
		return err
	}

	out, err := newVirtualKeyboard()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	time.Sleep(openWait)

	typed := make(chan Event)
	failed := make(chan error, len(nodes))
	ctx, stop := context.WithCancel(ctx)

	var readers sync.WaitGroup
	defer readers.Wait()
	defer stop()

	for _, node := range nodes {
		f, err := take(ctx, node)
		if err != nil {
			return err
		}
		context.AfterFunc(ctx, func() { _ = f.Close() })

		readers.Go(func() { failed <- readKeys(ctx, f, typed) })
	}

	return translate(ctx, newEngine(p), out, typed, apps, failed)
}

func translate(
	ctx context.Context,
	e *Engine,
	out *os.File,
	typed <-chan Event,
	apps <-chan string,
	failed <-chan error,
) (err error) {
	defer func() { err = errors.Join(err, send(out, e.ReleaseAll())) }()

	timer := time.NewTimer(time.Hour)
	defer timer.Stop()

	for {
		var events []Event
		select {
		case <-ctx.Done():
			return nil
		case err := <-failed:
			if ctx.Err() != nil {
				return nil
			}

			return err
		case app := <-apps:
			e.SetApp(app)
		case ev := <-typed:
			events = e.Handle(ev, time.Now())
		case <-timer.C:
			events = e.Expire(time.Now())
		}

		if err := send(out, events); err != nil {
			return err
		}
		if due, ok := e.Deadline(); ok {
			timer.Reset(time.Until(due))
		}
	}
}

// keyboardNodes finds the inputs of the Timeless82 that type letters. Its media keys and mouse
// use other inputs, which stay as they are.
func keyboardNodes(root string) ([]string, error) {
	inputs, err := filepath.Glob(filepath.Join(root, "event*"))
	if err != nil {
		return nil, fmt.Errorf("list keyboards: %w", err)
	}

	var out []string
	for _, input := range inputs {
		read := func(name string) string {
			b, _ := os.ReadFile(filepath.Join(input, "device", name))

			return strings.TrimSpace(string(b))
		}
		if read("id/vendor") != keyboardVendor || read("id/product") != keyboardProduct {
			continue
		}
		if typesLetters(read("capabilities/key")) {
			out = append(out, "/dev/input/"+filepath.Base(input))
		}
	}
	if len(out) == 0 {
		return nil, noir.Refuse("the keyboard is not connected by cable, so NCM cannot change its typed keys")
	}

	return out, nil
}

// typesLetters looks for the A key in the kernel's list of hexadecimal words, lowest word last.
func typesLetters(keys string) bool {
	words := strings.Fields(keys)
	if len(words) == 0 {
		return false
	}

	var low uint64
	if _, err := fmt.Sscanf(words[len(words)-1], "%x", &low); err != nil {
		return false
	}

	return low&(1<<codes["A"]) != 0
}

// take waits until no key is down, because programs would never see a held key's release.
func take(ctx context.Context, node string) (*os.File, error) {
	f, err := os.OpenFile(node, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrPermission) {
		return nil, errNoAccess
	}
	if err != nil {
		return nil, fmt.Errorf("open typed keys: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, releaseWait)
	defer cancel()

	retry := time.NewTicker(20 * time.Millisecond)
	defer retry.Stop()

	for {
		var down [keyMax/8 + 1]byte
		if err := control(f, keysDown, uintptr(unsafe.Pointer(&down))); err != nil {
			return nil, errors.Join(fmt.Errorf("read held keys: %w", err), f.Close())
		}
		if down == ([keyMax/8 + 1]byte{}) {
			break
		}

		select {
		case <-ctx.Done():
			return nil, errors.Join(noir.Refuse("let go of every key, then start the rules again"), f.Close())
		case <-retry.C:
		}
	}

	if err := control(f, grab, 1); err != nil {
		if errors.Is(err, syscall.EBUSY) {
			err = noir.Refuse("another program already changes this keyboard's keys")
		}

		return nil, errors.Join(err, f.Close())
	}

	return f, nil
}

func readKeys(ctx context.Context, f *os.File, typed chan<- Event) error {
	buf := make([]byte, eventLen*64)
	for {
		n, err := f.Read(buf)
		if err != nil {
			return fmt.Errorf("read typed keys: %w", err)
		}

		for b := buf[:n]; len(b) >= eventLen; b = b[eventLen:] {
			kind := binary.NativeEndian.Uint16(b[16:])
			code := binary.NativeEndian.Uint16(b[18:])
			value := binary.NativeEndian.Uint32(b[20:])

			// Value 2 is a repeat, which the virtual keyboard makes itself.
			if kind != evKey || value > 1 {
				continue
			}

			select {
			case typed <- Event{Code: code, Down: value == 1}:
			case <-ctx.Done():
				return nil
			}
		}
	}
}

func newVirtualKeyboard() (*os.File, error) {
	f, err := os.OpenFile("/dev/uinput", os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrPermission) {
		return nil, errNoAccess
	}
	if err != nil {
		return nil, fmt.Errorf("open virtual keyboard: %w", err)
	}

	if err := setUp(f); err != nil {
		return nil, errors.Join(fmt.Errorf("create virtual keyboard: %w", err), f.Close())
	}

	return f, nil
}

func setUp(f *os.File) error {
	for _, kind := range []uintptr{evKey, evRep} {
		if err := control(f, setEventKind, kind); err != nil {
			return err
		}
	}
	for code := uintptr(1); code < 0xff; code++ {
		if err := control(f, setKey, code); err != nil {
			return err
		}
	}

	setup := struct {
		bus, vendor, product, version uint16
		name                          [80]byte
		effects                       uint32
	}{bus: busVirtual, vendor: 0x4e43, product: 0x4d01, version: 1}
	copy(setup.name[:], "NCM virtual keyboard")
	if err := control(f, setupDevice, uintptr(unsafe.Pointer(&setup))); err != nil {
		return err
	}

	return control(f, createDevice, 0)
}

func send(f *os.File, events []Event) error {
	if len(events) == 0 {
		return nil
	}

	// Each event has its own report, so programs see the order of modifiers and keys.
	var b []byte
	add := func(kind uint16, code uint16, value uint32) {
		b = append(b, make([]byte, 16)...)
		b = binary.NativeEndian.AppendUint16(b, kind)
		b = binary.NativeEndian.AppendUint16(b, code)
		b = binary.NativeEndian.AppendUint32(b, value)
	}
	for _, ev := range events {
		value := uint32(0)
		if ev.Down {
			value = 1
		}
		add(evKey, ev.Code, value)
		add(evSyn, 0, 0)
	}

	if _, err := f.Write(b); err != nil {
		return fmt.Errorf("type on the virtual keyboard: %w", err)
	}

	return nil
}

func control(f *os.File, request uintptr, arg uintptr) error {
	raw, err := f.SyscallConn()
	if err != nil {
		return err
	}

	var failed syscall.Errno
	if err := raw.Control(func(fd uintptr) {
		_, _, failed = syscall.Syscall(syscall.SYS_IOCTL, fd, request, arg)
	}); err != nil {
		return err
	}
	if failed != 0 {
		return failed
	}

	return nil
}
