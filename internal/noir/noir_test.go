package noir

import (
	"bytes"
	"encoding/hex"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/png"
	"math"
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
	d, err := Open(s)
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
		{packet(cmdBegin, 0, 0, nil), "04 0100 01"},
		{packet(cmdEnd, 0, 0, nil), "04 0200 02"},
		{packet(cmdInfo, 0, 7, nil), "04 0a00 03 07"},
		{packet(cmdWriteScreen, 0x1234, 3, []byte{0xff, 0xff, 1}), "04 6902 21 03 3412 00 ffff01"},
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

	got, err := d.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if got.Speed != 3 || got.PollingHz != 1000 || got.Color != (RGB{0x10, 0x20, 0x30}) {
		t.Fatalf("read %+v", got)
	}
	got.Speed, got.PollingHz, got.WinLock, got.FrameMS, got.Screen = 0, 250, true, 300, 2
	if err := d.SetSettings(got); err != nil {
		t.Fatal(err)
	}
	want := before
	want[0x03], want[0x15], want[0x16], want[0x27], want[0x28], want[0x21] = 4, 1, 2, 0x2c, 0x01, 2
	copy(want[0x23:], s.Config[0x23:0x26]) // the clock
	if s.Config != want {
		t.Errorf("got  % x\nwant % x", s.Config[:56], want[:56])
	}
}

func TestSettingsRejectBadValuesBeforeWriting(t *testing.T) {
	s, d := openSim(t)
	good, _ := d.Settings()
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
		if d.SetSettings(v) == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if s.Config != before {
		t.Error("a rejected change reached the keyboard")
	}
}

func TestSecondProfileUsesItsOwnBlock(t *testing.T) {
	s := NewSim()
	s.Config[0] = 1
	copy(s.Config[56:], unhex(t, "01 06 03 00 00 00 aabbcc"))
	d, err := Open(s)
	if err != nil {
		t.Fatal(err)
	}
	first := [56]byte(s.Config[:56])
	v, _ := d.Settings()
	v.Brightness = 1
	if err := d.SetSettings(v); err != nil {
		t.Fatal(err)
	}
	if s.Config[56+2] != 1 || [56]byte(s.Config[:56]) != first {
		t.Errorf("config is % x", s.Config[:112])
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
	err := d.SetKeymap(map[int]string{63: "Esc", 1: "LCtrl+C", 2: "BrowserHome", 3: "Macro:two:x7", 4: "Macro:two:release-stop", 5: "None"}, macros)
	if err != nil {
		t.Fatal(err)
	}
	want := s.factory
	for from, to := range map[string]string{
		"20 00 39": "20 00 29", "20 00 3a": "20 01 06", "20 00 3b": "30 23 02",
		"20 00 3c": "71 01 07", "20 00 3d": "70 01 03", "20 00 3e": "20 00 00",
	} {
		copy(want[find(from):], unhex(t, to))
	}
	if s.Keys != want {
		t.Errorf("got  % x\nwant % x", s.Keys, want)
	}
}

func TestKeyWritesAreRefused(t *testing.T) {
	s, d := openSim(t)
	for id, action := range map[int]string{keyFn: "A", 1: "Nope", 2: "A+B", 3: "Macro:gone", 57: "A"} {
		if d.SetKeymap(map[int]string{id: action}, nil) == nil {
			t.Errorf("key %d to %s: no error", id, action)
		}
	}
	if s.Keys != s.factory {
		t.Error("a refused keymap reached the keyboard")
	}

	s.factory[bytes.Index(s.factory[:], []byte{0x20, 0, 0x39})+2] = 0x29 // Caps Lock already remapped
	d, err := Open(s)
	if err != nil {
		t.Fatal(err)
	}
	if m := d.MissingKeys(); len(m) != 1 || m[0] != "CapsLock" {
		t.Errorf("missing %v", m)
	}
	if d.SetKeymap(nil, nil) == nil || d.SetColors(0, nil) == nil {
		t.Error("wrote to a keyboard with an unexpected key table")
	}
}

func TestColorsGoToTheKeysLED(t *testing.T) {
	s, d := openSim(t)
	if err := d.SetColors(2, map[int]RGB{0: {1, 2, 3}, 115: {4, 5, 6}}); err != nil {
		t.Fatal(err)
	}
	var want [ColorSlots * 512]byte
	copy(want[1024:], []byte{1, 2, 3})      // Esc is LED 0
	copy(want[1024+81*3:], []byte{4, 5, 6}) // Right is LED 81, the last of 82
	if s.Colors != want {
		t.Error("colors are in the wrong place")
	}
}

func TestBatteryReply(t *testing.T) {
	_, d := openSim(t)
	b, err := d.Battery()
	if err != nil || b != (Battery{Percent: 79, Charging: true}) {
		t.Errorf("battery is %+v, %v", b, err)
	}
}

func TestMacroMemory(t *testing.T) {
	s, d := openSim(t)
	err := d.SetMacros([]Macro{
		{"copy", []MacroEvent{{"LCtrl", true, 0}, {"C", true, 300}, {"C", false, 1}, {"LCtrl", false, 0}}},
		{"click", []MacroEvent{{"Mouse:right", true, 5}}},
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

	big := Macro{Name: "big", Events: make([]MacroEvent, (24*128-16-2-4)/4)}
	for i := range big.Events {
		big.Events[i].Input = "A"
	}
	if err := d.SetMacros([]Macro{big}); err != nil {
		t.Errorf("a macro that just fits: %v", err)
	}
	big.Events = append(big.Events, MacroEvent{Input: "A"})
	if d.SetMacros([]Macro{big}) == nil {
		t.Error("a macro one event too long was accepted")
	}
}

func TestScreenPixelOrder(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 128, 64))
	for _, p := range []image.Point{{0, 0}, {1, 9}, {127, 63}} {
		img.SetGray(p.X, p.Y, color.Gray{255})
	}
	var file bytes.Buffer
	if err := png.Encode(&file, img); err != nil {
		t.Fatal(err)
	}
	frames, ms, err := DecodeScreen(file.Bytes(), ScreenOptions{Threshold: 128})
	if err != nil || len(frames) != 1 || ms != 0 {
		t.Fatalf("%d frames, %d ms, %v", len(frames), ms, err)
	}
	s, d := openSim(t)
	if err := d.SetScreen(frames, 100); err != nil {
		t.Fatal(err)
	}
	want := make([]byte, 1024)
	want[0], want[9], want[1023] = 0x80, 0x40, 0x01
	if !bytes.Equal(s.Screen[:1024], want) {
		t.Error("pixels are in the wrong place")
	}
	if !bytes.Equal(s.Config[0x21:0x23], []byte{4, 1}) || !bytes.Equal(s.Config[0x27:0x29], []byte{100, 0}) {
		t.Errorf("config is % x", s.Config[:56])
	}
}

// Pure red has a brightness of 76 of 255. Without dithering it falls below the threshold and
// disappears; with dithering about 30% of the pixels light up, or 70% when inverted.
func TestDitherKeepsShadesOfAColorPicture(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 256, 128))
	for i := range img.Pix {
		if i%4 == 0 || i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	var file bytes.Buffer
	if err := png.Encode(&file, img); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		o        ScreenOptions
		min, max int
	}{
		{ScreenOptions{Threshold: 128}, 0, 0},
		{ScreenOptions{Threshold: 128, Dither: true}, 28, 32},
		{ScreenOptions{Threshold: 128, Dither: true, Invert: true}, 68, 72},
	} {
		frames, _, err := DecodeScreen(file.Bytes(), c.o)
		if err != nil {
			t.Fatal(err)
		}
		lit := 0
		for y := range ScreenH {
			for x := range ScreenW {
				if frames[0].At(x, y) {
					lit++
				}
			}
		}
		if pct := lit * 100 / (ScreenW * ScreenH); pct < c.min || pct > c.max {
			t.Errorf("%+v: %d%% lit, want %d%% to %d%%", c.o, pct, c.min, c.max)
		}
	}
}

// The picture is 3:1 or 1:3 with a lit middle third, so each way of fitting lights other pixels.
func TestPicturesTakeTheDisplaysShape(t *testing.T) {
	for _, c := range []struct {
		fit  Fit
		w, h int
		lit  image.Rectangle // on the display
	}{
		{"", 300, 100, image.Rect(32, 0, 96, 64)},
		{FitFill, 100, 300, image.Rect(0, 0, 128, 64)},
		{FitStretch, 300, 100, image.Rect(43, 0, 85, 64)},
		{FitStretch, 100, 300, image.Rect(0, 22, 128, 42)},
		{FitWhole, 300, 100, image.Rect(43, 11, 85, 53)},
		{FitFill, 9000, 3000, image.Rect(32, 0, 96, 64)},
		{FitFill, 30, 10, image.Rect(32, 0, 96, 64)},
	} {
		img := image.NewGray(image.Rect(0, 0, c.w, c.h))
		mid := image.Rect(c.w/3, 0, c.w*2/3, c.h)
		if c.h > c.w {
			mid = image.Rect(0, c.h/3, c.w, c.h*2/3)
		}
		draw.Draw(img, mid, image.White, image.Point{}, draw.Src)
		var file bytes.Buffer
		if err := png.Encode(&file, img); err != nil {
			t.Fatal(err)
		}
		frames, _, err := DecodeScreen(file.Bytes(), ScreenOptions{Threshold: 128, Fit: c.fit})
		if err != nil {
			t.Fatal(err)
		}
		wrong := 0
		for y := range ScreenH {
			for x := range ScreenW {
				p := image.Pt(x, y)
				// One pixel either way at an edge is rounding.
				if in := p.In(c.lit); in == frames[0].At(x, y) || in && !p.In(c.lit.Inset(1)) || !in && p.In(c.lit.Inset(-1)) {
					continue
				}
				wrong++
			}
		}
		if wrong > 0 {
			t.Errorf("%q %d×%d: %d pixels differ", c.fit, c.w, c.h, wrong)
		}
	}
}

// Only one 2:1 part of the picture is lit, so the lit share tells which part a frame holds.
func TestAreaPicksThePartOfThePicture(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 400, 400))
	lit := image.Rect(300, 50, 400, 100) // 2:1, against the right edge
	draw.Draw(img, lit, image.White, image.Point{}, draw.Src)
	var file bytes.Buffer
	if err := png.Encode(&file, img); err != nil {
		t.Fatal(err)
	}
	share := func(a Area) int {
		frames, _, err := DecodeScreen(file.Bytes(), ScreenOptions{Threshold: 128, Area: a})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for y := range ScreenH {
			for x := range ScreenW {
				if frames[0].At(x, y) {
					n++
				}
			}
		}
		return n * 100 / (ScreenW * ScreenH)
	}
	for _, c := range []struct {
		a    Area
		want int
	}{
		{Area{0.875, 0.1875, 4}, 100}, // exactly the lit part
		{Area{1, 0.1875, 4}, 100},     // past the edge, so it stays inside
		{Area{0.75, 0.1875, 4}, 50},   // half a frame to the left
		{Area{0.875, 0.3125, 4}, 0},   // just below
		{Area{0.75, 0.1875, 2}, 25},   // twice as wide and high
		{Area{}, 0},                   // the middle band misses it
		{Area{0.5, 0, 1}, 6},          // the top half holds it: 1/16
	} {
		if got := share(c.a); got != c.want {
			t.Errorf("%+v: %d%% lit, want %d%%", c.a, got, c.want)
		}
	}
	for _, a := range []Area{{0.5, 0.5, 0.5}, {0.5, 0.5, 9}, {-1, 0.5, 1}, {0.5, math.NaN(), 1}, {0.5, 0.5, math.NaN()}} {
		if _, _, err := DecodeScreen(file.Bytes(), ScreenOptions{Threshold: 128, Area: a}); err == nil {
			t.Errorf("%+v was accepted", a)
		}
	}
}

func TestGIFFramesBuildOnEachOther(t *testing.T) {
	pal := color.Palette{color.Transparent, color.White}
	left := image.NewPaletted(image.Rect(0, 0, 128, 64), pal)
	left.SetColorIndex(3, 4, 1)
	patch := image.NewPaletted(image.Rect(10, 20, 11, 21), pal)
	patch.SetColorIndex(10, 20, 1)
	g := &gif.GIF{Image: []*image.Paletted{left, patch}, Delay: []int{5, 15}, Disposal: []byte{gif.DisposalNone, gif.DisposalNone}}
	encode := func() []byte {
		var b bytes.Buffer
		if err := gif.EncodeAll(&b, g); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	frames, ms, err := DecodeScreen(encode(), ScreenOptions{Threshold: 128})
	if err != nil || len(frames) != 2 || ms != 100 {
		t.Fatalf("%d frames, %d ms, %v", len(frames), ms, err)
	}
	if frames[0].At(10, 20) || !frames[1].At(3, 4) || !frames[1].At(10, 20) {
		t.Error("the second frame does not build on the first")
	}
	for len(g.Image) < 65 {
		g.Image, g.Delay, g.Disposal = append(g.Image, patch), append(g.Delay, 1), append(g.Disposal, 1)
	}
	if _, _, err := DecodeScreen(encode(), ScreenOptions{Threshold: 128}); err == nil {
		t.Error("65 frames were accepted")
	}
}

func TestFailedWriteClosesTheSession(t *testing.T) {
	s, d := openSim(t)
	s.Fail = byte(cmdWriteMacros)
	if d.SetMacros([]Macro{{Name: "a"}}) == nil {
		t.Error("the keyboard's error was ignored")
	}
	if s.open {
		t.Error("the keyboard was left inside a change")
	}
}
