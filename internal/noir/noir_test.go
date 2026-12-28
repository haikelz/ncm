package noir

import (
	"bytes"
	"encoding/hex"
	"maps"
	"slices"
	"strings"
	"testing"
)

func unhex(t *testing.T, s string) []byte {
	t.Helper()

	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		t.Fatal(err)
	}

	return b
}

func openSim(t *testing.T) (*Sim, *Device) {
	t.Helper()

	s := NewSim()
	d, err := Open(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}

	return s, d
}

// The first two packets are quoted in PeriHub's EVision notes. The third is from a Redragon
// K708 report there. The last one is summed by hand and carries into the checksum's high byte.
func TestPacketBytes(t *testing.T) {
	for _, c := range []struct {
		got  []byte
		want string
	}{
		{got: packet(cmdBegin, 0, 0, nil), want: "04 0100 01"},
		{got: packet(cmdEnd, 0, 0, nil), want: "04 0200 02"},
		{got: packet(cmdInfo, 0, 7, nil), want: "04 0a00 03 07"},
		{got: packet(cmdWriteScreen, 0x1234, 3, []byte{0xff, 0xff, 1}), want: "04 6902 21 03 3412 00 ffff01"},
	} {
		want := make([]byte, 64)
		copy(want, unhex(t, c.want))

		if !bytes.Equal(c.got, want) {
			t.Errorf("got  % x\nwant % x", c.got, want)
		}
	}
}

func TestSettingsKeepUnknownBytes(t *testing.T) {
	s, d := openSim(t)
	copy(s.Config[:], unhex(t, "00 06 02 01 ff 00 102030"))
	s.Config[0x11], s.Config[0x12], s.Config[0x17], s.Config[0x37] = 0x21, 0x43, 0x65, 0x87
	before := s.Config

	got, err := d.Settings(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if got.Speed != 3 || got.PollingHz != 1000 || got.Color != (RGB{0x10, 0x20, 0x30}) {
		t.Fatalf("read %+v", got)
	}

	got.Speed = 0
	got.PollingHz = 250
	got.WinLock = true
	got.FrameMS = 300
	got.Screen = 2
	if err := d.SetSettings(t.Context(), got); err != nil {
		t.Fatal(err)
	}

	want := before
	want[0x03] = 4
	want[0x15] = 1
	want[0x16] = 2
	want[0x21] = 2
	want[0x27], want[0x28] = 0x2c, 0x01
	copy(want[0x23:], s.Config[0x23:0x26]) // the clock
	if s.Config != want {
		t.Errorf("got  % x\nwant % x", s.Config[:56], want[:56])
	}
}

func TestSettingsRejectBadValuesBeforeWriting(t *testing.T) {
	s, d := openSim(t)
	good, err := d.Settings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	before := s.Config

	for name, change := range map[string]func(*Settings){
		"mode":       func(v *Settings) { v.Mode = 29 },
		"brightness": func(v *Settings) { v.Brightness = 5 },
		"direction":  func(v *Settings) { v.Direction = 4 },
		"slot":       func(v *Settings) { v.ColorSlot = 5 },
		"polling":    func(v *Settings) { v.PollingHz = 8000 },
		"frame time": func(v *Settings) { v.FrameMS = 65536 },
		"screen":     func(v *Settings) { v.Screen = 5 },
		"no picture": func(v *Settings) { v.Screen = 4 },
	} {
		v := good
		change(&v)

		if d.SetSettings(t.Context(), v) == nil {
			t.Errorf("%s: no error", name)
		}
	}

	if s.Config != before {
		t.Error("a rejected change reached the keyboard")
	}
}

func TestSecondProfileUsesItsOwnMemory(t *testing.T) {
	s := NewSim()
	s.Config[0] = 1
	copy(s.Config[64:], unhex(t, "01 06 03 00 00 00 aabbcc"))

	d, err := Open(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}

	first, keys := [64]byte(s.Config[:64]), s.Keys[0]
	v, err := d.Settings(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	v.Brightness = 1
	if err := d.SetSettings(t.Context(), v); err != nil {
		t.Fatal(err)
	}

	if err := d.SetKeymap(t.Context(), map[int]string{63: "Esc"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := d.SetColors(t.Context(), map[int]RGB{0: {1, 2, 3}}); err != nil {
		t.Fatal(err)
	}

	if s.Config[64+2] != 1 || [64]byte(s.Config[:64]) != first {
		t.Errorf("config is % x", s.Config[:128])
	}
	if s.Keys[1] == keys || s.Keys[0] != keys {
		t.Error("the keymap is not in the second profile")
	}
	if s.Colors[1][0] != 1 || s.Colors[0][0] != 0 {
		t.Error("the colors are not in the second profile")
	}
}

func TestKeymapReplacesOnlyRequestedKeys(t *testing.T) {
	s, d := openSim(t)
	find := func(b string) int {
		at := bytes.Index(s.factory[:], unhex(t, b))
		if at < 0 || at%3 != 0 {
			t.Fatalf("no %s in the factory table", b)
		}

		return at
	}

	macros := []Macro{{Name: "one"}, {Name: "two"}}
	err := d.SetKeymap(t.Context(), map[int]string{
		63: "Esc",
		1:  "LCtrl+C",
		2:  "BrowserHome",
		3:  "Macro:two:x7",
		4:  "Macro:two:release-stop",
		5:  "None",
	}, macros)
	if err != nil {
		t.Fatal(err)
	}

	want := s.factory
	for from, to := range map[string]string{
		"20 00 39": "20 00 29",
		"20 00 3a": "20 01 06",
		"20 00 3b": "30 23 02",
		"20 00 3c": "71 01 07",
		"20 00 3d": "70 01 03",
		"20 00 3e": "20 00 00",
	} {
		copy(want[find(from):], unhex(t, to))
	}

	if s.Keys[0] != want {
		t.Errorf("got  % x\nwant % x", s.Keys[0], want)
	}
}

func TestKeyWritesAreRefused(t *testing.T) {
	s, d := openSim(t)
	for id, action := range map[int]string{
		keyFn: "A",
		1:     "Nope",
		2:     "A+B",
		3:     "Macro:gone",
		57:    "A",
	} {
		if d.SetKeymap(t.Context(), map[int]string{id: action}, nil) == nil {
			t.Errorf("key %d to %s: no error", id, action)
		}
	}

	if s.Keys[0] != s.factory {
		t.Error("a refused keymap reached the keyboard")
	}

	s.factory[bytes.Index(s.factory[:], []byte{0x20, 0, 0x39})+2] = 0x29 // Caps Lock already remapped
	d, err := Open(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}

	if m := d.MissingKeys(); len(m) != 1 || m[0] != "CapsLock" {
		t.Errorf("missing %v", m)
	}
	if d.SetKeymap(t.Context(), nil, nil) == nil || d.SetColors(t.Context(), nil) == nil {
		t.Error("wrote to a keyboard with an unexpected key table")
	}
}

func TestContentsKeepWhatAnotherProgramWrote(t *testing.T) {
	s, d := openSim(t)
	put := func(factory string, now string) {
		copy(s.Keys[0][bytes.Index(s.factory[:], unhex(t, factory)):], unhex(t, now))
	}
	put("20 00 39", "20 02 04") // Caps Lock
	put("20 00 3a", "30 e9 00") // F1
	put("20 00 3b", "71 01 05") // F2
	put("20 00 3c", "70 00 02") // F3
	put("20 00 3d", "20 03 04") // F4, with two modifiers
	put("20 00 3e", "70 02 00") // F5, with a macro that does not exist
	put("20 00 00", "00 88 60") // a position without a key
	copy(s.Colors[0][81*3:], []byte{4, 5, 6})
	copy(s.Macros[:], unhex(t, "aa55 2800 0200 00000000000000000000 1400 2400"+
		"0300 0000 2c01 8a 06 0100 0a 68 0000 81 02"+
		"0000 0000"))

	read := func(known ...Macro) Contents {
		m, err := d.ReadMemory(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		return d.Contents(m, known)
	}

	got := read(Macro{Name: "gone", Events: []MacroEvent{{Input: "A"}}}, Macro{Name: "empty"})
	want := map[int]string{
		63: "LShift+A",
		1:  "VolumeUp",
		2:  "Macro:empty:x5",
		3:  "Macro:Macro 1:while-pressed",
		4:  "Unknown:200304",
		5:  "Unknown:700200",
	}
	if !maps.Equal(got.Keymap, want) {
		t.Errorf("keymap is %v, want %v", got.Keymap, want)
	}
	events := []MacroEvent{
		{Input: "C", Down: true, DelayMS: 300},
		{Input: "Unknown:0a68", DelayMS: 1},
		{Input: "Mouse:right", Down: true},
	}
	if len(got.Macros) != 2 || !slices.Equal(got.Macros[0].Events, events) {
		t.Errorf("macros are %+v", got.Macros)
	}
	if got.Colors[115] != (RGB{4, 5, 6}) || len(got.Colors) != 82 {
		t.Errorf("colors are %v", got.Colors)
	}

	// Saving what was read, with one more change, must change nothing else.
	keys, macros := s.Keys[0], s.Macros
	got.Keymap[6] = "Esc"
	if err := d.SetMacros(t.Context(), got.Macros); err != nil {
		t.Fatal(err)
	}
	if err := d.SetKeymap(t.Context(), got.Keymap, got.Macros); err != nil {
		t.Fatal(err)
	}
	copy(keys[bytes.Index(s.factory[:], unhex(t, "20 00 3f")):], unhex(t, "20 00 29"))
	if s.Keys[0] != keys || s.Macros != macros {
		t.Error("saving changed more than one key")
	}

	got.Keymap[7] = "Unknown:200304"
	if d.SetKeymap(t.Context(), got.Keymap, got.Macros) == nil {
		t.Error("a key got an action that NCM does not know")
	}

	s.Macros[0x10] = 0xff
	s.Macros[0x11] = 0xff
	if got := read(); got.Macros != nil {
		t.Errorf("damaged macros are read as %+v", got.Macros)
	}
}

func TestEveryActionReadsBackAsWritten(t *testing.T) {
	macros := []Macro{{Name: "one"}, {Name: "two"}}
	for _, kind := range []byte{0x00, bindKey, bindMedia, bindSystem, bindMacro, bindMacroN, bindFn} {
		for _, second := range []byte{0, 1, 2, 3, 0x40, 0x83, 0xe9} {
			for third := range 256 {
				b := binding{kind, second, byte(third)}
				if got, err := parseAction(formatAction(b, macros), macros); err != nil || got != b {
					t.Fatalf("% x became %q, and that % x, %v", b, formatAction(b, macros), got, err)
				}
			}
		}
	}
}

func TestColorsGoToTheKeysLED(t *testing.T) {
	s, d := openSim(t)
	if err := d.SetColors(t.Context(), map[int]RGB{0: {1, 2, 3}, 115: {4, 5, 6}}); err != nil {
		t.Fatal(err)
	}

	var want [384]byte
	copy(want[0:], []byte{1, 2, 3})    // Esc is LED 0
	copy(want[81*3:], []byte{4, 5, 6}) // Right is LED 81, the last of 82

	if s.Colors[0] != want {
		t.Error("colors are in the wrong place")
	}
}

func TestBatteryReply(t *testing.T) {
	_, d := openSim(t)

	b, err := d.Battery(t.Context())
	if err != nil || b != (Battery{Percent: 79, Charging: true}) {
		t.Errorf("battery is %+v, %v", b, err)
	}
}

func TestMacroMemory(t *testing.T) {
	s, d := openSim(t)
	err := d.SetMacros(t.Context(), []Macro{
		{
			Name: "copy",
			Events: []MacroEvent{
				{Input: "LCtrl", Down: true},
				{Input: "C", Down: true, DelayMS: 300},
				{Input: "C", DelayMS: 1},
				{Input: "LCtrl"},
			},
		},
		{
			Name: "click",
			Events: []MacroEvent{
				{Input: "Mouse:right", Down: true, DelayMS: 5},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	want := unhex(t, "aa55 3000 0200 00000000000000000000 1400 2800"+
		"0400 0000 0000 89 01 2c01 8a 06 0100 0a 06 0000 09 01"+
		"0100 0000 0500 81 02")

	if !bytes.Equal(s.Macros[:len(want)], want) || s.Macros[len(want)] != 0 {
		t.Errorf("got  % x\nwant % x", s.Macros[:len(want)+4], want)
	}

	big := Macro{
		Name:   "big",
		Events: make([]MacroEvent, (24*128-16-2-4)/4),
	}
	for i := range big.Events {
		big.Events[i].Input = "A"
	}

	if err := d.SetMacros(t.Context(), []Macro{big}); err != nil {
		t.Errorf("a macro that just fits: %v", err)
	}

	big.Events = append(big.Events, MacroEvent{Input: "A"})
	if d.SetMacros(t.Context(), []Macro{big}) == nil {
		t.Error("a macro one event too long was accepted")
	}
}

func TestFailedWriteClosesTheSession(t *testing.T) {
	s, d := openSim(t)
	s.Fail = byte(cmdWriteMacros)

	if d.SetMacros(t.Context(), []Macro{{Name: "a"}}) == nil {
		t.Error("the keyboard's error was ignored")
	}
	if s.open {
		t.Error("the keyboard was left inside a change")
	}
}
