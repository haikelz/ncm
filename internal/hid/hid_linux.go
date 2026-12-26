package hid

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const hidID = "0003:0000320F:00005055"

// configCollection is the start of the vendor collection (usage page FF1C, usage 92,
// report ID 04) that carries configuration packets.
var configCollection = []byte{0x06, 0x1c, 0xff, 0x09, 0x92, 0xa1, 0x01, 0x85, configID}

// Find locates the hidraw node of the configuration interface. It only reads sysfs.
func Find() (Info, error) { return find("/sys/class/hidraw") }

func find(root string) (Info, error) {
	nodes, err := filepath.Glob(filepath.Join(root, "hidraw*"))
	if err != nil {
		return Info{}, err
	}
	for _, n := range nodes {
		dev := filepath.Join(n, "device")
		uevent, err := os.ReadFile(filepath.Join(dev, "uevent"))
		if err != nil || !strings.Contains(string(uevent), "HID_ID="+hidID) {
			continue
		}
		desc, err := os.ReadFile(filepath.Join(dev, "report_descriptor"))
		if err != nil || !bytes.Contains(desc, configCollection) {
			continue
		}
		info := Info{Path: "/dev/" + filepath.Base(n)}
		for line := range strings.Lines(string(uevent)) {
			if v, ok := strings.CutPrefix(line, "HID_NAME="); ok {
				info.Name = strings.TrimSpace(v)
			}
		}
		// hidrawN/device is the HID device; its parents are the USB interface and the USB device.
		real, err := filepath.EvalSymlinks(dev)
		if err != nil {
			return Info{}, err
		}
		raw, err := os.ReadFile(filepath.Join(real, "../../bcdDevice"))
		if err != nil {
			return Info{}, fmt.Errorf("read firmware version: %w", err)
		}
		v, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 16, 16)
		if err != nil {
			return Info{}, fmt.Errorf("parse firmware version: %w", err)
		}
		info.Version = uint16(v)
		return info, nil
	}
	return Info{}, ErrNotFound
}

// Conn is an open configuration interface.
type Conn struct {
	f       *os.File
	replies chan []byte
	done    chan struct{}
}

func Open(path string) (*Conn, error) {
	f, err := os.OpenFile(path, os.O_RDWR|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrPermission) {
		return nil, fmt.Errorf("no permission to open %s; install packaging/linux/70-noir-timeless82.rules, then replug the keyboard", path)
	}
	if err != nil {
		return nil, err
	}
	if err := lock(f); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	c := &Conn{f: f, replies: make(chan []byte, 16), done: make(chan struct{})}
	go c.readLoop()
	return c, nil
}

// readLoop keeps only configuration replies. This interface also carries typed keys, so
// every other report is dropped here and never leaves this function.
func (c *Conn) readLoop() {
	defer close(c.replies)
	buf := make([]byte, reportLen)
	for {
		n, err := c.f.Read(buf)
		if err != nil {
			return
		}
		if n != reportLen || buf[0] != configID {
			continue
		}
		select {
		case c.replies <- bytes.Clone(buf):
		case <-c.done:
			return
		}
	}
}

func (c *Conn) Write(p []byte) error {
	n, err := c.f.Write(p)
	if err == nil && n != len(p) {
		err = fmt.Errorf("short write: %d of %d bytes", n, len(p))
	}
	return err
}

func (c *Conn) Close() error {
	close(c.done)
	return c.f.Close()
}
