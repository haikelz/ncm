package hid

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	configPage  = 0xff1c
	configUsage = 0x92

	utf8Encoding   = 0x08000100
	cfNumberInt32  = 3
	outputReport   = 1
	listenEvents   = 1          // kIOHIDRequestTypeListenEvent
	errNoPermitted = 0xe00002e2 // kIOReturnNotPermitted
)

var (
	cfRelease             func(ref uintptr)
	cfRetain              func(ref uintptr) uintptr
	cfStringCreate        func(alloc uintptr, s string, encoding uint32) uintptr
	cfStringGet           func(ref uintptr, buf *byte, size int, encoding uint32) bool
	cfNumberGet           func(ref uintptr, kind int, out *int32) bool
	cfSetCount            func(set uintptr) int
	cfSetValues           func(set uintptr, out *uintptr)
	cfRunLoopCurrent      func() uintptr
	cfRunLoopRun          func(mode uintptr, seconds float64, returnAfterSource bool) int32
	hidManagerCreate      func(alloc uintptr, options uint32) uintptr
	hidManagerSetMatching func(manager, matching uintptr)
	hidManagerDevices     func(manager uintptr) uintptr
	hidDeviceProperty     func(device, key uintptr) uintptr
	hidDeviceConforms     func(device uintptr, page, usage uint32) bool
	hidDeviceOpen         func(device uintptr, options uint32) uint32
	hidDeviceClose        func(device uintptr, options uint32) uint32
	hidDeviceSetReport    func(device uintptr, kind uint32, id int, report *byte, n int) uint32
	hidDeviceOnReport     func(device uintptr, buf *byte, n int, callback, context uintptr)
	hidDeviceSchedule     func(device, loop, mode uintptr)
	hidDeviceUnschedule   func(device, loop, mode uintptr)
	hidRequestAccess      func(kind uint32) bool

	runLoopMode    uintptr
	reportCallback uintptr
)

var load = sync.OnceValue(func() error {
	coreFoundation, err := purego.Dlopen(
		"/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation",
		purego.RTLD_NOW|purego.RTLD_GLOBAL,
	)
	if err != nil {
		return fmt.Errorf("load CoreFoundation: %w", err)
	}

	iokit, err := purego.Dlopen(
		"/System/Library/Frameworks/IOKit.framework/IOKit",
		purego.RTLD_NOW|purego.RTLD_GLOBAL,
	)
	if err != nil {
		return fmt.Errorf("load IOKit: %w", err)
	}

	for _, f := range []struct {
		lib  uintptr
		fn   any
		name string
	}{
		{lib: coreFoundation, fn: &cfRelease, name: "CFRelease"},
		{lib: coreFoundation, fn: &cfRetain, name: "CFRetain"},
		{lib: coreFoundation, fn: &cfStringCreate, name: "CFStringCreateWithCString"},
		{lib: coreFoundation, fn: &cfStringGet, name: "CFStringGetCString"},
		{lib: coreFoundation, fn: &cfNumberGet, name: "CFNumberGetValue"},
		{lib: coreFoundation, fn: &cfSetCount, name: "CFSetGetCount"},
		{lib: coreFoundation, fn: &cfSetValues, name: "CFSetGetValues"},
		{lib: coreFoundation, fn: &cfRunLoopCurrent, name: "CFRunLoopGetCurrent"},
		{lib: coreFoundation, fn: &cfRunLoopRun, name: "CFRunLoopRunInMode"},
		{lib: iokit, fn: &hidManagerCreate, name: "IOHIDManagerCreate"},
		{lib: iokit, fn: &hidManagerSetMatching, name: "IOHIDManagerSetDeviceMatching"},
		{lib: iokit, fn: &hidManagerDevices, name: "IOHIDManagerCopyDevices"},
		{lib: iokit, fn: &hidDeviceProperty, name: "IOHIDDeviceGetProperty"},
		{lib: iokit, fn: &hidDeviceConforms, name: "IOHIDDeviceConformsTo"},
		{lib: iokit, fn: &hidDeviceOpen, name: "IOHIDDeviceOpen"},
		{lib: iokit, fn: &hidDeviceClose, name: "IOHIDDeviceClose"},
		{lib: iokit, fn: &hidDeviceSetReport, name: "IOHIDDeviceSetReport"},
		{lib: iokit, fn: &hidDeviceOnReport, name: "IOHIDDeviceRegisterInputReportCallback"},
		{lib: iokit, fn: &hidDeviceSchedule, name: "IOHIDDeviceScheduleWithRunLoop"},
		{lib: iokit, fn: &hidDeviceUnschedule, name: "IOHIDDeviceUnscheduleFromRunLoop"},
		{lib: iokit, fn: &hidRequestAccess, name: "IOHIDRequestAccess"},
	} {
		sym, err := purego.Dlsym(f.lib, f.name)
		if err != nil {
			return fmt.Errorf("load %s: %w", f.name, err)
		}

		purego.RegisterFunc(f.fn, sym)
	}

	runLoopMode = cfStringCreate(0, "kCFRunLoopDefaultMode", utf8Encoding)
	reportCallback = purego.NewCallback(onReport)

	return nil
})

func property(device uintptr, name string) uintptr {
	key := cfStringCreate(0, name, utf8Encoding)
	defer cfRelease(key)

	return hidDeviceProperty(device, key)
}

func number(device uintptr, name string) int32 {
	var n int32
	if ref := property(device, name); ref != 0 {
		cfNumberGet(ref, cfNumberInt32, &n)
	}

	return n
}

// findDevice returns the configuration interface. The caller releases it.
func findDevice(product int) (uintptr, error) {
	if err := load(); err != nil {
		return 0, err
	}

	manager := hidManagerCreate(0, 0)
	if manager == 0 {
		return 0, errors.New("macOS did not give access to its list of keyboards")
	}
	defer cfRelease(manager)

	hidManagerSetMatching(manager, 0)
	set := hidManagerDevices(manager)
	if set == 0 {
		return 0, ErrNotFound
	}
	defer cfRelease(set)

	devices := make([]uintptr, cfSetCount(set))
	if len(devices) == 0 {
		return 0, ErrNotFound
	}
	cfSetValues(set, &devices[0])

	for _, d := range devices {
		if number(d, "VendorID") == vendorID &&
			number(d, "ProductID") == int32(product) &&
			hidDeviceConforms(d, configPage, configUsage) {
			return cfRetain(d), nil
		}
	}

	return 0, ErrNotFound
}

func findProduct(product int) (Info, error) {
	d, err := findDevice(product)
	if err != nil {
		return Info{}, err
	}
	defer cfRelease(d)

	info := Info{
		Path:    "IOHIDDevice",
		Version: uint16(number(d, "VersionNumber")),
	}

	name := make([]byte, 256)
	if ref := property(d, "Product"); ref != 0 && cfStringGet(ref, &name[0], len(name), utf8Encoding) {
		info.Name = string(bytes.TrimSpace(name[:bytes.IndexByte(name, 0)]))
	}

	return info, nil
}

// Conn is an open configuration interface.
type Conn struct {
	device  uintptr
	lock    *os.File
	buf     []byte // macOS writes each incoming report here
	replies chan []byte
	done    chan struct{}
	stopped chan struct{}
}

// current is the open connection. The lock allows only one, and purego can never free a
// callback, so all connections share onReport.
var (
	currentMu sync.Mutex
	current   *Conn
)

// Open opens the interface that Find found. macOS has no device path to open, so it looks again.
func Open(ctx context.Context, info Info) (*Conn, error) {
	product := cableID
	if info.Dongle {
		product = dongleID
	}

	device, err := findDevice(product)
	if err != nil {
		return nil, err
	}

	f, err := os.OpenFile(filepath.Join(os.TempDir(), "ncm.lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		cfRelease(device)
		return nil, fmt.Errorf("open lock file: %w", err)
	}
	if err := lock(ctx, f); err != nil {
		cfRelease(device)
		return nil, errors.Join(fmt.Errorf("lock keyboard: %w", err), f.Close())
	}

	// Option 0 asks for no exclusive access, so the keyboard keeps typing.
	if code := hidDeviceOpen(device, 0); code != 0 {
		cfRelease(device)
		if code == errNoPermitted {
			hidRequestAccess(listenEvents)
			return nil, errors.Join(fmt.Errorf(
				"%w; allow NCM under System Settings, Privacy & Security, Input Monitoring, then quit and reopen NCM",
				ErrMacBlocked,
			), f.Close())
		}

		return nil, errors.Join(fmt.Errorf("open keyboard: macOS error %#x", code), f.Close())
	}

	c := &Conn{
		device:  device,
		lock:    f,
		buf:     make([]byte, 256),
		replies: make(chan []byte, 16),
		done:    make(chan struct{}),
		stopped: make(chan struct{}),
	}

	currentMu.Lock()
	current = c
	currentMu.Unlock()

	ready := make(chan struct{})
	go c.run(ready)
	<-ready

	return c, nil
}

// run receives reports. macOS delivers them on the thread whose run loop the device is on.
func (c *Conn) run(ready chan struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(c.stopped)

	loop := cfRunLoopCurrent()
	hidDeviceOnReport(c.device, &c.buf[0], len(c.buf), reportCallback, 0)
	hidDeviceSchedule(c.device, loop, runLoopMode)
	defer hidDeviceUnschedule(c.device, loop, runLoopMode)
	close(ready)

	for {
		select {
		case <-c.done:
			return
		default:
			cfRunLoopRun(runLoopMode, 0.02, false)
		}
	}
}

// onReport keeps only configuration replies. This interface also carries typed keys, so
// every other report is dropped here and never leaves this function.
func onReport(
	_ uintptr,
	result uint32,
	_ uintptr,
	_ uint32,
	id uint32,
	report unsafe.Pointer,
	n int,
) {
	if result != 0 || id != configID || n != reportLen {
		return
	}

	currentMu.Lock()
	c := current
	currentMu.Unlock()
	if c == nil {
		return
	}

	select {
	case c.replies <- bytes.Clone(unsafe.Slice((*byte)(report), n)):
	default: // a full queue means nobody is waiting for these replies
	}
}

func (c *Conn) Write(p []byte) error {
	if code := hidDeviceSetReport(c.device, outputReport, configID, &p[0], len(p)); code != 0 {
		return fmt.Errorf("send to keyboard: macOS error %#x", code)
	}

	return nil
}

func (c *Conn) Close() error {
	close(c.done)
	<-c.stopped

	currentMu.Lock()
	current = nil
	currentMu.Unlock()

	hidDeviceClose(c.device, 0)
	cfRelease(c.device)

	return c.lock.Close()
}
