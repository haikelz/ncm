package hid

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// configCollection is the start of the vendor collection (usage page FF1C, usage 92,
// report ID 04) that carries configuration packets.
var configCollection = []byte{0x06, 0x1c, 0xff, 0x09, 0x92, 0xa1, 0x01, 0x85, configID}

// findProduct only reads sysfs.
func findProduct(product int) (Info, error) {
	return find("/sys/class/hidraw", product)
}

func find(root string, product int) (Info, error) {
	hidID := fmt.Sprintf("HID_ID=0003:%08X:%08X", vendorID, product)

	nodes, err := filepath.Glob(filepath.Join(root, "hidraw*"))
	if err != nil {
		return Info{}, fmt.Errorf("list hidraw devices: %w", err)
	}

	for _, node := range nodes {
		dev := filepath.Join(node, "device")

		uevent, err := os.ReadFile(filepath.Join(dev, "uevent"))
		if err != nil || !strings.Contains(string(uevent), hidID) {
			continue
		}

		desc, err := os.ReadFile(filepath.Join(dev, "report_descriptor"))
		if err != nil || !bytes.Contains(desc, configCollection) {
			continue
		}

		version, err := readVersion(dev)
		if err != nil {
			return Info{}, err
		}

		return Info{
			Path:    "/dev/" + filepath.Base(node),
			Name:    readName(string(uevent)),
			Version: version,
		}, nil
	}

	return Info{}, ErrNotFound
}

func readName(uevent string) string {
	for line := range strings.Lines(uevent) {
		if name, ok := strings.CutPrefix(line, "HID_NAME="); ok {
			return strings.TrimSpace(name)
		}
	}

	return ""
}

func readVersion(dev string) (uint16, error) {
	hidDevice, err := filepath.EvalSymlinks(dev)
	if err != nil {
		return 0, fmt.Errorf("locate USB device: %w", err)
	}

	// The HID device's parents are the USB interface and then the USB device.
	raw, err := os.ReadFile(filepath.Join(hidDevice, "../../bcdDevice"))
	if err != nil {
		return 0, fmt.Errorf("read firmware version: %w", err)
	}

	version, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 16, 16)
	if err != nil {
		return 0, fmt.Errorf("parse firmware version: %w", err)
	}

	return uint16(version), nil
}

// Conn is an open configuration interface.
type Conn struct {
	f       *os.File
	replies chan []byte
	done    chan struct{}
}

func Open(ctx context.Context, info Info) (*Conn, error) {
	f, err := os.OpenFile(info.Path, os.O_RDWR|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrPermission) {
		return nil, fmt.Errorf(
			"open %s: %w; replug the keyboard; if you built NCM yourself, first install packaging/linux/70-noir-timeless82.rules",
			info.Path,
			ErrNoPermission,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("open keyboard: %w", err)
	}

	if err := lock(ctx, f); err != nil {
		return nil, errors.Join(fmt.Errorf("lock keyboard: %w", err), f.Close())
	}

	c := &Conn{
		f:       f,
		replies: make(chan []byte, 16),
		done:    make(chan struct{}),
	}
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
	if err != nil {
		return err
	}
	if n != len(p) {
		return fmt.Errorf("short write: %d of %d bytes", n, len(p))
	}

	return nil
}

func (c *Conn) Close() error {
	close(c.done)

	return c.f.Close()
}
