package noir

import (
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const configLen = 56

// config is one profile's settings block as stored on the keyboard. Bytes NCM does not
// understand keep the value they had when the block was read.
type config [configLen]byte

const (
	cfgMode         = 0x01
	cfgBrightness   = 0x02
	cfgDelay        = 0x03 // 0 is the fastest effect speed
	cfgDirection    = 0x04
	cfgRainbow      = 0x05
	cfgColor        = 0x06
	cfgSwapWASD     = 0x13
	cfgNKRO         = 0x14
	cfgWinLock      = 0x15
	cfgPolling      = 0x16
	cfgColorSlot    = 0x19
	cfgScreenMode   = 0x21
	cfgScreenFrames = 0x22
	cfgClock        = 0x23 // seconds, minutes, hours in BCD
	cfgFrameMS      = 0x27 // 16 bits, low byte first

	screenCustom = 4 // the uploaded frames
	maxLevel     = 4
	// ColorSlots is how many per-key color sets the keyboard stores.
	ColorSlots = 5
	// ModeCustom shows the per-key colors of the selected slot.
	ModeCustom = 19
)

type Mode struct {
	ID   uint8  `json:"id"`
	Name string `json:"name"`
}

// Modes lists the lighting effects under the names the Windows app shows.
var Modes = []Mode{
	{1, "Corrugated"}, {2, "Cloud"}, {3, "Serpentine"}, {4, "Spectrum"}, {5, "Breath"},
	{6, "Normal"}, {7, "Reaction"}, {8, "Ripples"}, {9, "Traverse"}, {10, "Stars"},
	{11, "Flowers"}, {12, "Roll"}, {13, "Wave"}, {14, "Cartoon"}, {15, "Rain"},
	{16, "Scan"}, {17, "Surmount"}, {18, "Speed"}, {ModeCustom, "Custom"}, {20, "Off"},
}

// Screens lists what the display can show after the startup logo. Fn+Ins steps through them.
var Screens = []Mode{{0, "Status"}, {1, "Rocket"}, {2, "Timeless82"}, {3, "Turntable"}, {screenCustom, "Pictures"}}

var pollingRates = []int{1000, 500, 250, 125}

type RGB [3]uint8

func ParseRGB(s string) (RGB, error) {
	b, err := hex.DecodeString(strings.TrimPrefix(s, "#"))
	if err != nil || len(b) != 3 {
		return RGB{}, fmt.Errorf("color %q is not in the form #rrggbb", s)
	}
	return RGB(b), nil
}

func (c RGB) MarshalText() ([]byte, error) { return []byte("#" + hex.EncodeToString(c[:])), nil }

func (c *RGB) UnmarshalText(b []byte) (err error) {
	*c, err = ParseRGB(string(b))
	return err
}

type Settings struct {
	Mode       uint8 `json:"mode"`
	Brightness uint8 `json:"brightness"` // 0 to 4
	Speed      uint8 `json:"speed"`      // 0 (slow) to 4 (fast)
	Direction  uint8 `json:"direction"`  // 0 to 3
	Rainbow    bool  `json:"rainbow"`
	Color      RGB   `json:"color"`
	ColorSlot  uint8 `json:"colorSlot"`
	SwapWASD   bool  `json:"swapWASD"`
	NKRO       bool  `json:"nkro"`
	WinLock    bool  `json:"winLock"`
	PollingHz  int   `json:"pollingHz"`
	Screen     uint8 `json:"screen"`
	FrameMS    int   `json:"frameMs"`
}

func (c *config) settings() (Settings, error) {
	if int(c[cfgPolling]) >= len(pollingRates) || c[cfgDelay] > maxLevel || c[cfgBrightness] > maxLevel || c[cfgColorSlot] >= ColorSlots {
		return Settings{}, fmt.Errorf("the settings block has values NCM does not know: % x", c[:])
	}
	return Settings{
		Mode: c[cfgMode], Brightness: c[cfgBrightness], Speed: maxLevel - c[cfgDelay],
		Direction: c[cfgDirection], Rainbow: c[cfgRainbow] != 0, Color: RGB(c[cfgColor : cfgColor+3]),
		ColorSlot: c[cfgColorSlot], SwapWASD: c[cfgSwapWASD] != 0, NKRO: c[cfgNKRO] != 0,
		WinLock: c[cfgWinLock] != 0, PollingHz: pollingRates[c[cfgPolling]], Screen: c[cfgScreenMode],
		FrameMS: int(c[cfgFrameMS]) | int(c[cfgFrameMS+1])<<8,
	}, nil
}

// apply validates s and changes only the bytes whose setting differs from the block, so a
// value the keyboard set itself, such as direction 255, survives an unrelated change.
func (c *config) apply(s Settings) error {
	old, err := c.settings()
	if err != nil {
		return err
	}
	polling := -1
	for i, hz := range pollingRates {
		if hz == s.PollingHz {
			polling = i
		}
	}
	has := func(list []Mode, id uint8) bool {
		return slices.ContainsFunc(list, func(m Mode) bool { return m.ID == id })
	}
	switch {
	case s.Mode != old.Mode && !has(Modes, s.Mode):
		return fmt.Errorf("unknown lighting mode %d", s.Mode)
	case s.Screen != old.Screen && !has(Screens, s.Screen):
		return fmt.Errorf("unknown screen %d", s.Screen)
	case s.Screen != old.Screen && s.Screen == screenCustom && c[cfgScreenFrames] == 0:
		return errors.New("the keyboard has no pictures yet; send one to the display first")
	case s.Brightness > maxLevel || s.Speed > maxLevel:
		return errors.New("brightness and speed go from 0 to 4")
	case s.Direction > 3 && s.Direction != old.Direction:
		return errors.New("direction goes from 0 to 3")
	case s.ColorSlot >= ColorSlots:
		return fmt.Errorf("color slot goes from 0 to %d", ColorSlots-1)
	case polling < 0:
		return errors.New("polling rate must be 125, 250, 500 or 1000 Hz")
	case s.FrameMS < 0 || s.FrameMS > 0xffff:
		return errors.New("frame time goes from 0 to 65535 ms")
	}
	c[cfgMode], c[cfgBrightness], c[cfgDelay], c[cfgDirection] = s.Mode, s.Brightness, maxLevel-s.Speed, s.Direction
	copy(c[cfgColor:], s.Color[:])
	c[cfgColorSlot], c[cfgPolling], c[cfgScreenMode] = s.ColorSlot, byte(polling), s.Screen
	setFlag(&c[cfgRainbow], s.Rainbow)
	setFlag(&c[cfgSwapWASD], s.SwapWASD)
	setFlag(&c[cfgNKRO], s.NKRO)
	setFlag(&c[cfgWinLock], s.WinLock)
	c[cfgFrameMS], c[cfgFrameMS+1] = byte(s.FrameMS), byte(s.FrameMS>>8)
	return nil
}

func setFlag(b *byte, on bool) {
	if on == (*b != 0) {
		return
	}
	*b = 0
	if on {
		*b = 1
	}
}

func (c *config) setClock(t time.Time) {
	for i, v := range []int{t.Second(), t.Minute(), t.Hour()} {
		c[cfgClock+i] = byte(v/10<<4 | v%10)
	}
}

// sameSettings compares two blocks without the clock, which advances on its own.
func (c config) sameSettings(o config) bool {
	clear(c[cfgClock : cfgClock+3])
	clear(o[cfgClock : cfgClock+3])
	return c == o
}
