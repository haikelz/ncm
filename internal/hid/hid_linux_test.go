package hid

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// These are the start of the real descriptors of interfaces 0, 1 and 2.
const (
	typingDesc = "05010906a101050719e029e7"
	configDesc = "05010906a1018501050719042970150025017501957881 02c0061cff0992a101850419002aff00"
	otherDesc  = "06efff0900a1018505150026ff00953f"
)

func addNode(t *testing.T, root, node, iface, id, desc string) {
	t.Helper()
	usb := filepath.Join(root, "devices/3-2")
	hid := filepath.Join(usb, iface, node+"-hid")
	class := filepath.Join(root, "class", node)
	for _, d := range []string{hid, class} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	raw := make([]byte, 0, len(desc)/2)
	for i := 0; i < len(desc); i++ {
		if desc[i] == ' ' {
			desc = desc[:i] + desc[i+1:]
		}
	}
	raw, err := hex.AppendDecode(raw, []byte(desc))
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
	addNode(t, root, "hidraw0", "0-0:0.0", "0018:000004F3:00003140", configDesc)
	addNode(t, root, "hidraw1", "3-2:1.0", hidID, typingDesc)
	addNode(t, root, "hidraw3", "3-2:1.2", hidID, otherDesc)
	if _, err := find(filepath.Join(root, "class")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("without the configuration interface: %v", err)
	}
	addNode(t, root, "hidraw2", "3-2:1.1", hidID, configDesc)
	got, err := find(filepath.Join(root, "class"))
	if want := (Info{"/dev/hidraw2", "Telink USB Gaming Keyboard", 0x0106}); err != nil || got != want {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
}
