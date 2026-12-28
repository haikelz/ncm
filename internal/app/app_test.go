package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ncm/internal/hid"
	"ncm/internal/noir"
	"ncm/internal/remap"
)

func connectTo(sim *noir.Sim, version uint16) Connector {
	return func(context.Context, bool) (hid.Info, noir.Transport, error) {
		return hid.Info{Version: version}, sim, nil
	}
}

func newSimApp(t *testing.T, version uint16) (*App, *noir.Sim) {
	t.Helper()

	sim := noir.NewSim()

	return New(t.TempDir(), connectTo(sim, version)), sim
}

func must(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func send(t *testing.T, a *App, r *http.Request) *httptest.ResponseRecorder {
	t.Helper()

	h, err := a.Handler()
	must(t, err)

	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	return w
}

func TestOtherFirmwareIsReadOnly(t *testing.T) {
	a, sim := newSimApp(t, 0x0105)
	before := sim.Config

	s, err := a.Status(t.Context())
	must(t, err)

	if s.WriteBlocked == "" {
		t.Error("the status does not say that writes are blocked")
	}
	if a.SyncClock(t.Context()) == nil || a.SetKeymap(t.Context(), nil) == nil {
		t.Error("writes are allowed on untested firmware")
	}
	if sim.Config != before {
		t.Error("the keyboard was changed")
	}
}

func TestFirstChangeMakesABackupThatRestores(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	config, keys := sim.Config, sim.Keys
	macro := noir.Macro{
		Name:   "m",
		Events: []noir.MacroEvent{{Input: "A", Down: true}},
	}

	must(t, a.UpdateSettings(t.Context(), func(s *noir.Settings) error {
		s.Mode = 6
		s.PollingHz = 125

		return nil
	}))
	must(t, a.SetMacros(t.Context(), []noir.Macro{macro}, nil))
	must(t, a.SetKeymap(t.Context(), map[int]string{63: "Esc", 1: "Macro:m"}))
	if sim.Keys == keys {
		t.Fatal("the keymap was not written")
	}

	files, err := filepath.Glob(filepath.Join(a.dir, "backups", "*.json"))
	must(t, err)
	if len(files) != 1 {
		t.Fatalf("%d backups", len(files))
	}

	b, err := os.ReadFile(files[0])
	must(t, err)
	must(t, a.Restore(t.Context(), b))

	copy(config[0x23:], sim.Config[0x23:0x26]) // the clock is set on every write
	if sim.Config != config || sim.Keys != keys {
		t.Error("the restore did not bring back the first settings and keys")
	}
}

func TestBackupHoldsWhatAnotherProgramWrote(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	copy(sim.Keys[0][:], []byte{0x20, 0, 0x04}) // the first key types A
	copy(sim.Colors[0][3:], []byte{7, 8, 9})
	copy(sim.Macros[:], []byte{0xaa, 0x55, 0x10})
	sim.Macros[len(sim.Macros)-1] = 0x42
	keys, colors, macros := sim.Keys, sim.Colors, sim.Macros

	path, err := a.Backup(t.Context())
	must(t, err)
	must(t, a.SetMacros(t.Context(), []noir.Macro{{Name: "m"}}, nil))
	must(t, a.SetKeymap(t.Context(), map[int]string{1: "Macro:m"}))
	must(t, a.SetColors(t.Context(), 3, map[int]noir.RGB{0: {1, 2, 3}}))
	if sim.Keys == keys || sim.Colors == colors || sim.Macros == macros {
		t.Fatal("the changes did not reach the keyboard")
	}

	b, err := os.ReadFile(path)
	must(t, err)
	must(t, a.Restore(t.Context(), b))

	if sim.Keys != keys || sim.Colors != colors || sim.Macros != macros {
		t.Error("the restore did not bring back what the other program wrote")
	}
}

func TestChosenColorSetIsTheOneOnTheKeyboard(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	show := func(slot uint8) {
		must(t, a.UpdateSettings(t.Context(), func(s *noir.Settings) error {
			s.ColorSlot = slot

			return nil
		}))
	}

	must(t, a.SetColors(t.Context(), 1, map[int]noir.RGB{0: {1, 1, 1}}))
	must(t, a.SetColors(t.Context(), 4, map[int]noir.RGB{0: {4, 4, 4}}))
	if sim.Colors[0][0] != 4 {
		t.Errorf("after saving set 4 the keyboard has set %d", sim.Colors[0][0])
	}

	show(1)
	if sim.Colors[0][0] != 1 {
		t.Errorf("after choosing set 1 the keyboard has set %d", sim.Colors[0][0])
	}

	if a.SetColors(t.Context(), 5, nil) == nil || sim.Colors[0][0] != 1 {
		t.Error("a set that does not exist reached the keyboard")
	}
}

func TestAnotherProgramsColorsAreShownAndKept(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	must(t, a.SetColors(t.Context(), 1, map[int]noir.RGB{0: {1, 1, 1}}))
	copy(sim.Colors[0][:], []byte{7, 8, 9})

	c, err := a.Contents(t.Context())
	must(t, err)
	if c.Colors[1][0] != (noir.RGB{7, 8, 9}) {
		t.Errorf("the page shows %v", c.Colors[1][0])
	}

	for _, slot := range []uint8{2, 1} {
		must(t, a.UpdateSettings(t.Context(), func(s *noir.Settings) error {
			s.ColorSlot = slot

			return nil
		}))
	}
	if sim.Colors[0][0] != 7 {
		t.Error("choosing another color set lost the colors that were on the keyboard")
	}
}

func TestMacroChangeKeepsKeysOnTheRightMacro(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	x := noir.Macro{Name: "x"}
	y := noir.Macro{Name: "y"}

	must(t, a.SetMacros(t.Context(), []noir.Macro{x, y}, nil))
	must(t, a.SetKeymap(t.Context(), map[int]string{1: "Macro:y"}))
	if !strings.Contains(string(sim.Keys[0][:]), "\x70\x01\x00") {
		t.Fatal("F1 does not run macro 1")
	}

	renamed := map[int]string{1: "Macro:z"}
	must(t, a.SetMacros(t.Context(), []noir.Macro{{Name: "z"}}, renamed))
	if !strings.Contains(string(sim.Keys[0][:]), "\x70\x00\x00") {
		t.Error("F1 was not moved to macro 0")
	}

	if a.SetMacros(t.Context(), []noir.Macro{x}, renamed) == nil {
		t.Error("a macro that a key uses was removed")
	}
}

func TestDongleNeedsAKeyboardSeenOnTheCable(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	link := hid.Info{Dongle: true, Version: 0x0106} // the dongle's own version must not count
	allowed := false
	a.connect = func(_ context.Context, dongle bool) (hid.Info, noir.Transport, error) {
		allowed = dongle

		return link, sim, nil
	}
	status := func() Status {
		s, err := a.Status(t.Context())
		must(t, err)

		return s
	}

	if allowed {
		t.Error("the dongle is on before anyone turned it on")
	}
	must(t, a.SetOptions(func(o *Options) error {
		o.Dongle = true

		return nil
	}))
	if s := status(); s.WriteBlocked == "" || s.Version != "unknown" || a.SyncClock(t.Context()) == nil {
		t.Errorf("an unknown keyboard behind the dongle can change: %+v", s)
	}
	if !allowed {
		t.Error("turning the dongle on had no effect")
	}

	link = hid.Info{Version: 0x0106}
	status()
	link = hid.Info{Dongle: true}
	if s := status(); s.WriteBlocked != "" || s.Version != "1.06" {
		t.Errorf("a known keyboard behind the dongle cannot change: %+v", s)
	}
	must(t, a.SyncClock(t.Context()))
	if a.StartLive(t.Context(), "cpu") == nil {
		t.Error("live lights started over the dongle")
	}

	// Other firmware on the cable makes NCM forget the keyboard.
	link = hid.Info{Version: 0x0107}
	status()
	link = hid.Info{Dongle: true}
	if status().WriteBlocked == "" {
		t.Error("a keyboard with new firmware can change over the dongle")
	}
}

func TestSetupMovesToAnotherKeyboard(t *testing.T) {
	from, sim := newSimApp(t, 0x0106)
	copy(sim.Keys[0][:], []byte{0x20, 0x03, 0x04}) // an action NCM cannot name
	macro := noir.Macro{Name: "hi", Events: []noir.MacroEvent{{Input: "H", Down: true}, {Input: "H"}}}
	must(t, from.SetMacros(t.Context(), []noir.Macro{macro}, nil))
	must(t, from.SetKeymap(t.Context(), map[int]string{63: "Esc", 1: "Macro:hi:x3"}))
	must(t, from.SetColors(t.Context(), 0, map[int]noir.RGB{0: {1, 2, 3}}))
	must(t, from.UpdateSettings(t.Context(), func(s *noir.Settings) error {
		s.Mode = 19
		s.PollingHz = 125

		return nil
	}))
	file, err := from.Setup(t.Context())
	must(t, err)

	to, other := newSimApp(t, 0x0106)
	polling := other.Config[0x16]
	must(t, to.UseSetup(t.Context(), file))
	if other.Keys != sim.Keys || other.Macros != sim.Macros || other.Colors != sim.Colors || other.Config[1] != 19 {
		t.Error("the other keyboard has a different setup")
	}
	if other.Config[0x16] != polling {
		t.Error("the setup changed a setting that is not part of it")
	}

	// Each use saves a backup, and a bad file changes nothing.
	must(t, to.UseSetup(t.Context(), file))
	files, err := filepath.Glob(filepath.Join(to.dir, "backups", "*.json"))
	must(t, err)
	if len(files) != 2 {
		t.Errorf("%d backups", len(files))
	}
	must(t, to.SetMacros(t.Context(), nil, nil))
	must(t, to.UpdateSettings(t.Context(), func(s *noir.Settings) error {
		s.Mode = 6

		return nil
	}))
	keys, macros, config := other.Keys, other.Macros, other.Config
	for _, change := range [][2]string{
		{`"63": "Esc"`, `"63": "Nope"`},
		{`"63": "Esc"`, `"110": "Esc"`},
		{`"63": "Esc"`, `"63": "Unknown:200304"`},
		{`"115": "#`, `"999": "#`},
		{`"brightness": `, `"brightness": 9`},
		{`"input": "H"`, `"input": "Mouse:nose"`},
		{`"timeless82Setup": 1`, `"timeless82Setup": 2`},
		{`"timeless82Setup": 1`, `"created": 1`},
	} {
		bad := strings.Replace(string(file), change[0], change[1], 1)
		if bad == string(file) {
			t.Fatalf("the file has no %s", change[0])
		}
		if to.UseSetup(t.Context(), []byte(bad)) == nil {
			t.Errorf("%s was accepted", change[1])
		}
	}
	copy(config[0x23:], other.Config[0x23:0x26]) // the clock
	if other.Keys != keys || other.Macros != macros || other.Config != config {
		t.Error("a refused setup changed the keyboard")
	}
}

func TestUpdateCheck(t *testing.T) {
	for _, c := range []struct {
		current string
		tag     string
		want    string
		fails   bool
	}{
		{current: "0.1.9", tag: "v0.1.10", want: "0.1.10"},
		{current: "0.10.0", tag: "v0.9.9"},
		{current: "0.2.0", tag: "v0.2.0"},
		{current: "", tag: "v0.2.0", want: "0.2.0"},
		{current: "0.1.0", tag: "login", fails: true},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/releases/tag/"+c.tag, http.StatusFound)
		}))
		a, _ := newSimApp(t, 0x0106)
		a.Version = c.current
		a.releasesURL = srv.URL

		got, err := a.CheckUpdate(t.Context())
		if got.Version != c.want || (err != nil) != c.fails {
			t.Errorf("%s with %s released gave %+v, %v", c.current, c.tag, got, err)
		}
		srv.Close()
	}
}

func TestTwoProcessesShareTheRecord(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	other := New(a.dir, connectTo(sim, 0x0106))

	must(t, a.SetKeymap(t.Context(), map[int]string{1: "A"}))
	must(t, other.SetColors(t.Context(), 1, map[int]noir.RGB{0: {1, 2, 3}}))

	s, err := a.State()
	must(t, err)
	if s.Keymap[1] != "A" || s.Colors[1][0] != (noir.RGB{1, 2, 3}) {
		t.Errorf("state is %+v", s)
	}
}

func TestStartedChangeFinishesAfterItsCallerLeaves(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	ctx, leave := context.WithCancel(t.Context())

	must(t, a.UpdateSettings(ctx, func(s *noir.Settings) error {
		leave()
		s.Mode = 6

		return nil
	}))
	if sim.Config[1] != 6 {
		t.Error("the change did not reach the keyboard")
	}

	err := a.UpdateSettings(ctx, func(*noir.Settings) error { return nil })
	if !errors.Is(err, context.Canceled) {
		t.Errorf("a change after its caller left gave %v", err)
	}
}

func TestLiveLightsShareTheKeyboard(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	connections := 0
	connect := a.connect
	a.connect = func(ctx context.Context, dongle bool) (hid.Info, noir.Transport, error) {
		connections++
		return connect(ctx, dongle)
	}

	must(t, a.StartLive(t.Context(), "cpu"))
	must(t, a.UpdateSettings(t.Context(), func(s *noir.Settings) error {
		s.Mode = 6

		return nil
	}))
	if got := a.Live(); got.Running != "cpu" || got.Problem != "" {
		t.Errorf("after a change the live lights are %+v", got)
	}
	a.StopLive()

	if connections != 1 || sim.Config[1] != 6 {
		t.Errorf("%d connections, effect %d", connections, sim.Config[1])
	}
	if sim.Live || a.Live().Running != "" {
		t.Error("the keys were not given back")
	}
}

func TestLiveLightsReportALostKeyboard(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	sim.Fail = 0x12

	if a.RunLive(t.Context(), "cpu") == nil {
		t.Error("the keyboard's error was ignored")
	}
	if got := a.Live(); got.Running != "" || got.Problem == "" {
		t.Errorf("live lights are %+v", got)
	}
}

func TestLiveLightsResume(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	must(t, a.StartLive(t.Context(), "cpu"))
	a.StopLive() // as when NCM closes

	next := New(a.dir, a.connect)
	next.resumeLive(t.Context())
	if next.Live().Running != "cpu" {
		t.Error("live lights did not come back")
	}
	must(t, next.EndLive())
	next.resumeLive(t.Context())
	if next.Live().Running != "" || sim.Live {
		t.Error("live lights that were turned off came back")
	}
}

func TestLiveLightsNeedTestedFirmware(t *testing.T) {
	a, sim := newSimApp(t, 0x0105)

	if a.StartLive(t.Context(), "cpu") == nil || a.Live().Running != "" || sim.Live {
		t.Error("live lights started on untested firmware")
	}
}

func TestLiveDisplayStopsAtTheDailyLimit(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	for range 100 {
		must(t, a.updateDisplay(t.Context(), noir.Frame{1}))
	}

	// The count must survive a restart.
	a = New(a.dir, a.connect)
	if a.updateDisplay(t.Context(), noir.Frame{2}) == nil || sim.Screen[0] != 1 {
		t.Error("update 101 of the day reached the keyboard")
	}

	must(t, a.SetScreen(t.Context(), []noir.Frame{{3}}, 100))
	if sim.Screen[0] != 3 {
		t.Error("the limit also blocks a picture the person sends")
	}
}

func TestOwnPictureEndsTheLiveDisplay(t *testing.T) {
	a, _ := newSimApp(t, 0x0106)
	must(t, a.StartDisplay(t.Context(), "cpu"))
	if a.Display().Running != "cpu" {
		t.Fatal("the live display is not running")
	}

	must(t, a.SetScreen(t.Context(), []noir.Frame{{3}}, 100))
	if got := a.Display(); got.Running != "" || got.Problem != "" {
		t.Errorf("the live display is %+v", got)
	}
}

func TestRulesRunAndResume(t *testing.T) {
	a, _ := newSimApp(t, 0x0106)
	started := make(chan remap.Rules, 4)
	watch := func(a *App) {
		a.typed.Change = func(ctx context.Context, r remap.Rules, _ <-chan string) error {
			started <- r
			<-ctx.Done()

			return nil
		}
	}
	watch(a)

	if a.StartRules() == nil {
		t.Error("rules started without any rule")
	}
	must(t, a.SetRules(remap.Rules{Holds: []remap.Hold{{Key: 63, Tap: "Esc", Hold: "LCtrl"}}}))
	must(t, a.StartRules())
	<-started
	must(t, a.SetRules(remap.Rules{Holds: []remap.Hold{{Key: 63, Tap: "Esc", Hold: "LAlt"}}}))
	if r := <-started; r.Holds[0].Hold != "LAlt" {
		t.Errorf("after a change the old rules run: %+v", r)
	}
	a.endRules()

	// Rules that were on come back when NCM opens again, and stay off once turned off.
	next := New(a.dir, a.connect)
	watch(next)
	next.resumeRules()
	<-started
	must(t, next.StopRules())
	next.resumeRules()
	if len(started) != 0 {
		t.Error("rules that were turned off came back")
	}

	if a.SetRules(remap.Rules{Holds: []remap.Hold{{Key: 110, Tap: "A", Hold: "B"}}}) == nil {
		t.Error("a rule for the Fn key was accepted")
	}
}

func TestAppColors(t *testing.T) {
	set := 2
	s := State{
		Colors: map[int]map[int]noir.RGB{2: {0: {9, 8, 7}}},
		Rules:  remap.Rules{Apps: []remap.App{{App: "game", Colors: &set}, {App: "editor"}}},
	}

	if got := s.appColors("game"); len(got) != 82 || got[0] != (noir.RGB{9, 8, 7}) || got[1] != (noir.RGB{}) {
		t.Errorf("the game shows %v", got)
	}
	if s.appColors("editor") != nil || s.appColors("other") != nil {
		t.Error("an app without a color set does not keep the normal lighting")
	}
}

func TestServerRejectsOtherSites(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	before := sim.Config

	for _, c := range []struct {
		name   string
		host   string
		origin string
		method string
		path   string
		want   int
	}{
		{
			name:   "own page",
			host:   "127.0.0.1:8282",
			method: http.MethodGet,
			path:   "/api/rules",
			want:   http.StatusOK,
		},
		{
			name:   "other name for this computer",
			host:   "evil.example:8282",
			method: http.MethodGet,
			path:   "/api/rules",
			want:   http.StatusForbidden,
		},
		{
			name:   "change from another site",
			host:   "127.0.0.1:8282",
			origin: "https://evil.example",
			method: http.MethodPut,
			path:   "/api/settings",
			want:   http.StatusForbidden,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(c.method, "http://"+c.host+c.path, strings.NewReader(`{"mode":6}`))
			if c.origin != "" {
				r.Header.Set("Origin", c.origin)
			}

			if w := send(t, a, r); w.Code != c.want {
				t.Errorf("got %d %s, want %d", w.Code, w.Body, c.want)
			}
		})
	}

	if sim.Config != before {
		t.Error("another site changed the keyboard")
	}
}

func TestPartialSettingsKeepTheRest(t *testing.T) {
	a, sim := newSimApp(t, 0x0106)
	brightness := sim.Config[2]

	r := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:8282/api/settings", strings.NewReader(`{"mode":6}`))
	w := send(t, a, r)

	if w.Code != http.StatusOK || sim.Config[1] != 6 || sim.Config[2] != brightness {
		t.Errorf("a partial change gave %d and config % x", w.Code, sim.Config[:9])
	}
}

func TestPageSeesOnlyMessagesWrittenForIt(t *testing.T) {
	for _, c := range []struct {
		name    string
		connect error
		body    string
		want    string
	}{
		{
			name: "refused value",
			body: `{"brightness":5}`,
			want: "Brightness and speed go from 0 to 4.",
		},
		{
			name: "broken request",
			body: `{"brightness":`,
			want: "The request is not valid",
		},
		{
			name:    "known failure",
			connect: hid.ErrNotFound,
			want:    "Connect the cable",
		},
		{
			name:    "unexpected failure",
			connect: errors.New("open /dev/hidraw1: secret detail"),
			want:    "Something went wrong.",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			sim := noir.NewSim()
			a := New(t.TempDir(), func(context.Context, bool) (hid.Info, noir.Transport, error) {
				return hid.Info{Version: 0x0106}, sim, c.connect
			})

			r := httptest.NewRequest(http.MethodPut, "http://127.0.0.1:8282/api/settings", strings.NewReader(c.body))
			w := send(t, a, r)

			got := w.Body.String()
			if w.Code != http.StatusBadRequest || !strings.Contains(got, c.want) || strings.Contains(got, "secret") {
				t.Errorf("got %d %s, want %q", w.Code, got, c.want)
			}
		})
	}
}
