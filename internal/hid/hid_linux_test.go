package hid

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const cableUevent = "0003:0000320F:00005055"

// These are the start of the real descriptors of interfaces 0, 1 and 2.
const (
	typingDesc = "05010906a101050719e029e7"
	configDesc = "05010906a1018501050719042970150025017501957881 02c0061cff0992a101850419002aff00"
	otherDesc  = "06efff0900a1018505150026ff00953f"
)

func addNode(
	t *testing.T,
	root string,
	node string,
	iface string,
	id string,
	desc string,
) {
	t.Helper()

	usb := filepath.Join(root, "devices/3-2")
	hid := filepath.Join(usb, iface, node+"-hid")
	class := filepath.Join(root, "class", node)
	for _, d := range []string{hid, class} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	raw, err := hex.DecodeString(strings.ReplaceAll(desc, " ", ""))
	if err != nil {
		t.Fatal(err)
	}

	for path, data := range map[string][]byte{
		filepath.Join(hid, "uevent"):            []byte("DRIVER=hid-generic\nHID_ID=" + id + "\nHID_NAME=Telink USB Gaming Keyboard \n"),
		filepath.Join(hid, "report_descriptor"): raw,
		filepath.Join(usb, "bcdDevice"):         []byte("0106\n"),
	} {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.Symlink(hid, filepath.Join(class, "device")); err != nil {
		t.Fatal(err)
	}
}

func TestFindPicksTheConfigurationInterface(t *testing.T) {
	root := t.TempDir()
	class := filepath.Join(root, "class")
	addNode(t, root, "hidraw0", "0-0:0.0", "0018:000004F3:00003140", configDesc)
	addNode(t, root, "hidraw1", "3-2:1.0", cableUevent, typingDesc)
	addNode(t, root, "hidraw3", "3-2:1.2", cableUevent, otherDesc)

	if _, err := find(class, cableID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("without the configuration interface: %v", err)
	}

	addNode(t, root, "hidraw2", "3-2:1.1", cableUevent, configDesc)
	want := Info{
		Path:    "/dev/hidraw2",
		Name:    "Telink USB Gaming Keyboard",
		Version: 0x0106,
	}

	got, err := find(class, cableID)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}

	if _, err := find(class, dongleID); !errors.Is(err, ErrNotFound) {
		t.Errorf("the cable was taken for a dongle: %v", err)
	}
}

func TestSecondProcessWaitsUntilItsCallerGivesUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keyboard")
	open := func() *os.File {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := f.Close(); err != nil {
				t.Error(err)
			}
		})

		return f
	}

	if err := lock(t.Context(), open()); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := lock(ctx, open()); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want a canceled wait", err)
	}
}
