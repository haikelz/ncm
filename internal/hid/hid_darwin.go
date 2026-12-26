package hid

import (
	"bytes"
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
	vendorID    = 0x320f
	productID   = 0x5055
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

// load binds the system libraries once. A missing one means a macOS that NCM cannot run on.
var load = sync.OnceValue(func() error {
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	io, err := purego.Dlopen("/System/Library/Frameworks/IOKit.framework/IOKit", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	for _, f := range []struct {
		lib  uintptr
		fn   any
		name string
	}{
		{cf, &cfRelease, "CFRelease"},
		{cf, &cfRetain, "CFRetain"},
		{cf, &cfStringCreate, "CFStringCreateWithCString"},
		{cf, &cfStringGet, "CFStringGetCString"},
		{cf, &cfNumberGet, "CFNumberGetValue"},
		{cf, &cfSetCount, "CFSetGetCount"},
		{cf, &cfSetValues, "CFSetGetValues"},
		{cf, &cfRunLoopCurrent, "CFRunLoopGetCurrent"},
		{cf, &cfRunLoopRun, "CFRunLoopRunInMode"},
		{io, &hidManagerCreate, "IOHIDManagerCreate"},
		{io, &hidManagerSetMatching, "IOHIDManagerSetDeviceMatching"},
		{io, &hidManagerDevices, "IOHIDManagerCopyDevices"},
		{io, &hidDeviceProperty, "IOHIDDeviceGetProperty"},
		{io, &hidDeviceConforms, "IOHIDDeviceConformsTo"},
		{io, &hidDeviceOpen, "IOHIDDeviceOpen"},
		{io, &hidDeviceClose, "IOHIDDeviceClose"},
		{io, &hidDeviceSetReport, "IOHIDDeviceSetReport"},
		{io, &hidDeviceOnReport, "IOHIDDeviceRegisterInputReportCallback"},
		{io, &hidDeviceSchedule, "IOHIDDeviceScheduleWithRunLoop"},
		{io, &hidDeviceUnschedule, "IOHIDDeviceUnscheduleFromRunLoop"},
		{io, &hidRequestAccess, "IOHIDRequestAccess"},
	} {
		sym, err := purego.Dlsym(f.lib, f.name)
		if err != nil {
			return err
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
func findDevice() (uintptr, error) {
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
		if number(d, "VendorID") == vendorID && number(d, "ProductID") == productID && hidDeviceConforms(d, configPage, configUsage) {
			return cfRetain(d), nil
		}
	}
	return 0, ErrNotFound
}

// Find locates the configuration interface without opening it.
func Find() (Info, error) {
	d, err := findDevice()
	if err != nil {
		return Info{}, err
	}
	defer cfRelease(d)
	info := Info{Path: "IOHIDDevice", Version: uint16(number(d, "VersionNumber"))}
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
func Open(string) (*Conn, error) {
	device, err := findDevice()
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(os.TempDir(), "ncm.lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		cfRelease(device)
		return nil, err
	}
	if err := lock(f); err != nil {
		cfRelease(device)
		return nil, errors.Join(err, f.Close())
	}
	// The keyboard keeps typing, because NCM does not ask for exclusive access.
	if code := hidDeviceOpen(device, 0); code != 0 {
		cfRelease(device)
		f.Close()
		if code == errNoPermitted {
			hidRequestAccess(listenEvents)
			return nil, errors.New("macOS blocks NCM from the keyboard; allow NCM under System Settings, Privacy & Security, Input Monitoring, then quit and reopen NCM")
		}
		return nil, fmt.Errorf("macOS could not open the keyboard: error %#x", code)
	}
	c := &Conn{device: device, lock: f, buf: make([]byte, 256), replies: make(chan []byte, 16), done: make(chan struct{}), stopped: make(chan struct{})}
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
func onReport(_ uintptr, result uint32, _ uintptr, _, id uint32, report unsafe.Pointer, n int) {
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
		return fmt.Errorf("macOS could not send to the keyboard: error %#x", code)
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
