package noir

import (
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	configLen    = 56
	configStride = 64
)

// config is one profile's settings block as stored on the keyboard. Bytes NCM does not
// understand keep the value they had when the block was read.
type config [configLen]byte

var ErrUnknownSettings = errors.New("the settings block has values NCM does not know")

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
	cfgColorSlot    = 0x19 // the firmware ignores it; NCM remembers the chosen set here
	cfgScreenMode   = 0x21
	cfgScreenFrames = 0x22
	cfgClock        = 0x23 // seconds, minutes, hours in BCD
	cfgFrameMS      = 0x27 // 16 bits, low byte first

	screenCustom = 4 // the uploaded frames
	maxLevel     = 4
	ColorSlots   = 5
	ModeCustom   = 19 // shows the per-key colors of the selected slot
)

type Mode struct {
	ID   uint8  `json:"id"`
	Name string `json:"name"`
}

// Modes lists the lighting effects under the names the Windows app shows.
var Modes = []Mode{
	{ID: 1, Name: "Corrugated"},
	{ID: 2, Name: "Cloud"},
	{ID: 3, Name: "Serpentine"},
	{ID: 4, Name: "Spectrum"},
	{ID: 5, Name: "Breath"},
	{ID: 6, Name: "Normal"},
	{ID: 7, Name: "Reaction"},
	{ID: 8, Name: "Ripples"},
	{ID: 9, Name: "Traverse"},
	{ID: 10, Name: "Stars"},
	{ID: 11, Name: "Flowers"},
	{ID: 12, Name: "Roll"},
	{ID: 13, Name: "Wave"},
	{ID: 14, Name: "Cartoon"},
	{ID: 15, Name: "Rain"},
	{ID: 16, Name: "Scan"},
	{ID: 17, Name: "Surmount"},
	{ID: 18, Name: "Speed"},
	{ID: ModeCustom, Name: "Custom"},
	{ID: 20, Name: "Off"},
}

// Screens lists what the display can show after the startup logo.
var Screens = []Mode{
	{ID: 0, Name: "Status"},
	{ID: 1, Name: "Rocket"},
	{ID: 2, Name: "Timeless82"},
	{ID: 3, Name: "Turntable"},
	{ID: screenCustom, Name: "Pictures"},
}

var pollingRates = []int{1000, 500, 250, 125}

type RGB [3]uint8

func ParseRGB(s string) (RGB, error) {
	b, err := hex.DecodeString(strings.TrimPrefix(s, "#"))
	if err != nil || len(b) != 3 {
		return RGB{}, Refuse("color %q is not in the form #rrggbb", s)
	}

	return RGB(b), nil
}

func (c RGB) MarshalText() ([]byte, error) {
	return []byte("#" + hex.EncodeToString(c[:])), nil
}

func (c *RGB) UnmarshalText(b []byte) error {
	parsed, err := ParseRGB(string(b))
	if err != nil {
		return err
	}

	*c = parsed

	return nil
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
	if int(c[cfgPolling]) >= len(pollingRates) ||
		c[cfgDelay] > maxLevel ||
		c[cfgBrightness] > maxLevel ||
		c[cfgColorSlot] >= ColorSlots {
		return Settings{}, fmt.Errorf("%w: % x", ErrUnknownSettings, c[:])
	}

	return Settings{
		Mode:       c[cfgMode],
		Brightness: c[cfgBrightness],
		Speed:      maxLevel - c[cfgDelay],
		Direction:  c[cfgDirection],
		Rainbow:    c[cfgRainbow] != 0,
		Color:      RGB(c[cfgColor : cfgColor+3]),
		ColorSlot:  c[cfgColorSlot],
		SwapWASD:   c[cfgSwapWASD] != 0,
		NKRO:       c[cfgNKRO] != 0,
		WinLock:    c[cfgWinLock] != 0,
		PollingHz:  pollingRates[c[cfgPolling]],
		Screen:     c[cfgScreenMode],
		FrameMS:    int(c[cfgFrameMS]) | int(c[cfgFrameMS+1])<<8,
	}, nil
}

// apply changes only the bytes whose setting differs from the block, so a value the keyboard
// set itself, such as direction 255, survives an unrelated change.
func (c *config) apply(s Settings) error {
	old, err := c.settings()
	if err != nil {
		return err
	}
	if err := c.check(s, old); err != nil {
		return err
	}

	c[cfgMode] = s.Mode
	c[cfgBrightness] = s.Brightness
	c[cfgDelay] = maxLevel - s.Speed
	c[cfgDirection] = s.Direction
	copy(c[cfgColor:], s.Color[:])
	c[cfgColorSlot] = s.ColorSlot
	c[cfgPolling] = byte(slices.Index(pollingRates, s.PollingHz))
	c[cfgScreenMode] = s.Screen
	c.setFrameMS(s.FrameMS)

	setFlag(&c[cfgRainbow], s.Rainbow)
	setFlag(&c[cfgSwapWASD], s.SwapWASD)
	setFlag(&c[cfgNKRO], s.NKRO)
	setFlag(&c[cfgWinLock], s.WinLock)

	return nil
}

func (c *config) check(s Settings, old Settings) error {
	switch {
	case s.Mode != old.Mode && !hasMode(Modes, s.Mode):
		return Refuse("unknown lighting effect %d", s.Mode)
	case s.Screen != old.Screen && !hasMode(Screens, s.Screen):
		return Refuse("unknown screen %d", s.Screen)
	case s.Screen != old.Screen && s.Screen == screenCustom && c[cfgScreenFrames] == 0:
		return Refuse("the keyboard has no pictures yet; send one to the display first")
	case s.Brightness > maxLevel || s.Speed > maxLevel:
		return Refuse("brightness and speed go from 0 to %d", maxLevel)
	case s.Direction > 3 && s.Direction != old.Direction:
		return Refuse("direction goes from 0 to 3")
	case s.ColorSlot >= ColorSlots:
		return Refuse("color set goes from 0 to %d", ColorSlots-1)
	case !slices.Contains(pollingRates, s.PollingHz):
		return Refuse("polling rate must be 125, 250, 500 or 1000 Hz")
	}

	return checkFrameMS(s.FrameMS)
}

func hasMode(list []Mode, id uint8) bool {
	return slices.ContainsFunc(list, func(m Mode) bool { return m.ID == id })
}

func checkFrameMS(ms int) error {
	if ms < 0 || ms > 0xffff {
		return Refuse("time per frame goes from 0 to 65535 ms")
	}

	return nil
}

func (c *config) setFrameMS(ms int) {
	c[cfgFrameMS] = byte(ms)
	c[cfgFrameMS+1] = byte(ms >> 8)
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
