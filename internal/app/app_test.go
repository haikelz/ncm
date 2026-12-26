package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ncm/internal/hid"
	"ncm/internal/noir"
)

func newSimApp(t *testing.T, version uint16) (*App, *noir.Sim) {
	sim := noir.NewSim()
	return New(t.TempDir(), func() (hid.Info, noir.Transport, error) {
		return hid.Info{Version: version}, sim, nil
	}), sim
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestOtherFirmwareIsReadOnly(t *testing.T) {
	a, sim := newSimApp(t, 0x0105)
	before := sim.Config
	s, err := a.Status()
	must(t, err)
	if s.WriteBlocked == "" || a.SyncClock() == nil || a.SetKeymap(nil) == nil {
		t.Error("writes are allowed on untested firmware")
	}
	if sim.Config != before {
		t.Error("the keyboard was changed")
	}
}

func TestFirstChangeMakesABackupThatRestores(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	config, keys := sim.Config, sim.Keys
	must(t, a.UpdateSettings(func(s *noir.Settings) error { s.Mode, s.PollingHz = 6, 125; return nil }))
	must(t, a.SetMacros([]noir.Macro{{Name: "m", Events: []noir.MacroEvent{{Input: "A", Down: true}}}}, nil))
	must(t, a.SetKeymap(map[int]string{63: "Esc", 1: "Macro:m"}))
	if sim.Keys == keys {
		t.Fatal("the keymap was not written")
	}
	files, _ := filepath.Glob(filepath.Join(a.dir, "backups", "*.json"))
	if len(files) != 1 {
		t.Fatalf("%d backups", len(files))
	}
	b, err := os.ReadFile(files[0])
	must(t, err)
	must(t, a.Restore(b))
	copy(config[0x23:], sim.Config[0x23:0x26]) // the clock is set on every write
	if sim.Config != config || sim.Keys != keys {
		t.Error("the restore did not bring back the first settings and keys")
	}
}

func TestMacroChangeKeepsKeysOnTheRightMacro(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	x, y := noir.Macro{Name: "x"}, noir.Macro{Name: "y"}
	must(t, a.SetMacros([]noir.Macro{x, y}, nil))
	must(t, a.SetKeymap(map[int]string{1: "Macro:y"}))
	if !strings.Contains(string(sim.Keys[:]), "\x70\x01\x00") {
		t.Fatal("F1 does not run macro 1")
	}
	renamed := map[int]string{1: "Macro:z"}
	must(t, a.SetMacros([]noir.Macro{{Name: "z"}}, renamed))
	if !strings.Contains(string(sim.Keys[:]), "\x70\x00\x00") {
		t.Error("F1 was not moved to macro 0")
	}
	if a.SetMacros([]noir.Macro{x}, renamed) == nil {
		t.Error("a macro that a key uses was removed")
	}
}

func TestTwoProcessesShareTheRecord(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	other := New(a.dir, func() (hid.Info, noir.Transport, error) { return hid.Info{Version: 0x0106}, sim, nil })
	must(t, a.SetKeymap(map[int]string{1: "A"}))
	must(t, other.SetColors(1, map[int]noir.RGB{0: {1, 2, 3}}))
	s, err := a.State()
	must(t, err)
	if s.Keymap[1] != "A" || s.Colors[1][0] != (noir.RGB{1, 2, 3}) {
		t.Errorf("state is %+v", s)
	}
}

func TestServerRejectsOtherSites(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	before := sim.Config
	for _, c := range []struct {
		host, origin, method string
		want                 int
	}{
		{"127.0.0.1:8282", "", "GET", 200},
		{"evil.example:8282", "", "GET", 403},
		{"127.0.0.1:8282", "https://evil.example", "PUT", 403},
	} {
		path := "/api/state"
		if c.method == "PUT" {
			path = "/api/settings"
		}
		r := httptest.NewRequest(c.method, "http://"+c.host+path, strings.NewReader(`{"mode":6}`))
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		if w.Code != c.want {
			b, _ := io.ReadAll(w.Body)
			t.Errorf("%+v: got %d %s", c, w.Code, b)
		}
	}
	if sim.Config != before {
		t.Error("another site changed the keyboard")
	}
	r := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:8282/api/settings", strings.NewReader(`{"mode":6}`))
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, r)
	if w.Code != 200 || sim.Config[1] != 6 || sim.Config[2] != before[2] {
		t.Errorf("a partial change gave %d and config % x", w.Code, sim.Config[:9])
	}
}
