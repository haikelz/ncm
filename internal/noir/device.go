package noir

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	infoLen     = 34
	maxKeyCount = 128
	maxProfile  = 2
	tableLen    = maxKeyCount * 3 // one profile's keymap or colors
	batteryLen  = 6
)

var ErrNotKept = errors.New("the keyboard did not keep the settings")

// Device is a connected keyboard. Open reads everything a write needs to be safe.
type Device struct {
	c       client
	info    []byte
	factory []byte // three bytes per key position, as the keyboard shipped
	leds    []byte // LED number per key position
	profile int
	slots   map[int]slot
}

type slot struct {
	position int
	led      int
}

// Raw is the unparsed content of the keyboard's readable memory.
type Raw struct {
	Info    []byte `json:"info"`
	Config  []byte `json:"config"`
	Factory []byte `json:"factory"`
	LEDs    []byte `json:"leds"`
	Profile int    `json:"profile"`
}

func Open(ctx context.Context, t Transport) (*Device, error) {
	d := &Device{
		c: client{
			t: t,
		},
	}

	if err := d.c.session(ctx, func() error { return d.readTables(ctx) }); err != nil {
		return nil, fmt.Errorf("read keyboard tables: %w", err)
	}

	active, err := d.c.read(ctx, cmdReadConfig, 0, 1)
	if err != nil {
		return nil, fmt.Errorf("read active profile: %w", err)
	}
	if d.profile = int(active[0]); d.profile > maxProfile {
		return nil, fmt.Errorf("the keyboard reports profile %d", d.profile)
	}

	d.locateKeys()

	return d, nil
}

func (d *Device) readTables(ctx context.Context) error {
	var err error

	d.info, err = d.c.read(ctx, cmdInfo, 0, infoLen)
	if err != nil {
		return err
	}
	if d.info[0] != 0xaa || d.info[1] != 0x55 {
		return fmt.Errorf("the keyboard's information block is not in the expected format: % x", d.info)
	}

	n := d.keyCount()
	if n == 0 || n > maxKeyCount {
		return fmt.Errorf("the keyboard reports %d key positions", n)
	}

	d.factory, err = d.c.read(ctx, cmdReadFactory, 0, n*3)
	if err != nil {
		return err
	}

	d.leds, err = d.c.read(ctx, cmdReadLEDs, 0, n)

	return err
}

func (d *Device) keyCount() int {
	return int(d.info[5])
}

func (d *Device) MacroCapacity() int {
	return int(d.info[6]) * macroBlock
}

// locateKeys matches each physical key to its position by its factory binding.
func (d *Device) locateKeys() {
	d.slots = map[int]slot{}
	for _, k := range Keys {
		def, _ := lookupBinding(k.Default)
		for p := range d.keyCount() {
			if binding(d.factory[p*3:p*3+3]) != def.Bytes {
				continue
			}

			d.slots[k.ID] = slot{
				position: p,
				led:      int(d.leds[p]),
			}
			break
		}
	}
}

// MissingKeys lists keys the factory table does not contain. While any are missing the table
// is not the one NCM expects, so key and color writes are refused.
func (d *Device) MissingKeys() []string {
	var out []string
	for _, k := range Keys {
		if _, ok := d.slots[k.ID]; !ok {
			out = append(out, k.Default)
		}
	}

	return out
}

func (d *Device) checkKeys() error {
	if m := d.MissingKeys(); len(m) > 0 {
		return Refuse("the keyboard's key table does not contain %v, so NCM will not write to it", m)
	}

	return nil
}

func (d *Device) readConfig(ctx context.Context) (config, error) {
	b, err := d.c.read(ctx, cmdReadConfig, d.profile*configStride, configLen)
	if err != nil {
		return config{}, fmt.Errorf("read settings: %w", err)
	}

	return config(b), nil
}

func (d *Device) Raw(ctx context.Context) (Raw, error) {
	c, err := d.readConfig(ctx)
	if err != nil {
		return Raw{}, err
	}

	return Raw{
		Info:    d.info,
		Config:  c[:],
		Factory: d.factory,
		LEDs:    d.leds,
		Profile: d.profile,
	}, nil
}

func (d *Device) Settings(ctx context.Context) (Settings, error) {
	c, err := d.readConfig(ctx)
	if err != nil {
		return Settings{}, err
	}

	return c.settings()
}

// updateConfig also sets the display clock, because the block that holds it is written whole.
func (d *Device) updateConfig(ctx context.Context, change func(*config) error) error {
	c, err := d.readConfig(ctx)
	if err != nil {
		return err
	}
	if err := change(&c); err != nil {
		return err
	}
	c.setClock(time.Now())

	if err := d.c.session(ctx, func() error {
		return d.c.write(ctx, cmdWriteConfig, d.profile*configStride, c[:])
	}); err != nil {
		return fmt.Errorf("write settings: %w", err)
	}

	got, err := d.readConfig(ctx)
	if err != nil {
		return fmt.Errorf("check written settings: %w", err)
	}
	if !got.sameSettings(c) {
		return fmt.Errorf("%w: wrote % x, read % x", ErrNotKept, c[:], got[:])
	}

	return nil
}

func (d *Device) SetSettings(ctx context.Context, s Settings) error {
	return d.updateConfig(ctx, func(c *config) error { return c.apply(s) })
}

func (d *Device) SyncClock(ctx context.Context) error {
	return d.updateConfig(ctx, func(*config) error { return nil })
}

// RestoreConfig writes back a settings block from a backup of the same profile.
func (d *Device) RestoreConfig(
	ctx context.Context,
	profile int,
	block []byte,
) error {
	if len(block) != configLen || profile != d.profile {
		return Refuse("the backup's settings do not match this keyboard's active profile")
	}

	return d.updateConfig(ctx, func(c *config) error {
		saved := config(block)
		if _, err := saved.settings(); err != nil {
			return err
		}

		*c = saved

		return nil
	})
}

// SetKeymap gives every key its action, or its factory action when it has none. Table positions
// without a key stay as they are.
func (d *Device) SetKeymap(
	ctx context.Context,
	actions map[int]string,
	macros []Macro,
) error {
	if err := d.checkKeys(); err != nil {
		return err
	}
	if err := CheckKeymap(actions, macros); err != nil {
		return err
	}

	now, err := d.c.read(ctx, cmdReadKeys, d.profile*tableLen, len(d.factory))
	if err != nil {
		return fmt.Errorf("read keymap: %w", err)
	}

	table := slices.Clone(now)
	for _, k := range Keys {
		at := d.slots[k.ID].position * 3
		copy(table[at:], d.factory[at:at+3])

		action, ok := actions[k.ID]
		if !ok {
			continue
		}

		b, err := parseAction(action, macros)
		if err != nil {
			return err
		}
		if strings.HasPrefix(action, unknownPrefix) && b != binding(now[at:at+3]) {
			return Refuse("the %s key can keep an action that NCM does not know, but not get a new one", k.Default)
		}

		copy(table[at:], b[:])
	}

	return d.writeKeymap(ctx, table)
}

func (d *Device) writeKeymap(ctx context.Context, table []byte) error {
	if err := d.c.session(ctx, func() error {
		return d.c.write(ctx, cmdWriteKeys, d.profile*tableLen, table)
	}); err != nil {
		return fmt.Errorf("write keymap: %w", err)
	}

	return nil
}

func (d *Device) CheckMacros(macros []Macro) error {
	_, err := encodeMacros(macros, d.MacroCapacity())

	return err
}

// SetMacros replaces the whole macro memory.
func (d *Device) SetMacros(ctx context.Context, macros []Macro) error {
	b, err := encodeMacros(macros, d.MacroCapacity())
	if err != nil {
		return err
	}

	return d.writeMacros(ctx, b)
}

func (d *Device) writeMacros(ctx context.Context, memory []byte) error {
	if err := d.c.session(ctx, func() error {
		return d.c.write(ctx, cmdWriteMacros, 0, memory)
	}); err != nil {
		return fmt.Errorf("write macros: %w", err)
	}

	return nil
}

// SetColors replaces the active profile's key colors. Keys that are not listed turn off.
func (d *Device) SetColors(ctx context.Context, colors map[int]RGB) error {
	if err := d.checkKeys(); err != nil {
		return err
	}

	if err := CheckColors(colors); err != nil {
		return err
	}

	buf := make([]byte, d.keyCount()*3)
	for id, c := range colors {
		s := d.slots[id]
		if s.led*3+3 > len(buf) {
			return Refuse("key %d has no light", id)
		}

		copy(buf[s.led*3:], c[:])
	}

	return d.writeColors(ctx, buf)
}

func (d *Device) writeColors(ctx context.Context, buf []byte) error {
	if err := d.c.write(ctx, cmdWriteColors, d.profile*tableLen, buf); err != nil {
		return fmt.Errorf("write colors: %w", err)
	}

	return nil
}

// Memory is the active profile's keymap and key colors, and the macros, as the keyboard stores
// them. It also holds what other programs wrote.
type Memory struct {
	Keymap []byte `json:"keymap"`
	Colors []byte `json:"colors"`
	Macros []byte `json:"macros"`
}

func (d *Device) ReadMemory(ctx context.Context) (Memory, error) {
	var m Memory
	size := d.keyCount() * 3

	for _, part := range []struct {
		name   string
		cmd    command
		offset int
		size   int
		into   *[]byte
	}{
		{name: "keymap", cmd: cmdReadKeys, offset: d.profile * tableLen, size: size, into: &m.Keymap},
		{name: "colors", cmd: cmdReadColors, offset: d.profile * tableLen, size: size, into: &m.Colors},
		{name: "macros", cmd: cmdReadMacros, size: d.MacroCapacity(), into: &m.Macros},
	} {
		b, err := d.c.read(ctx, part.cmd, part.offset, part.size)
		if err != nil {
			return Memory{}, fmt.Errorf("read %s: %w", part.name, err)
		}

		*part.into = b
	}

	return m, nil
}

// CheckMemory reports why this keyboard cannot take m.
func (d *Device) CheckMemory(m Memory) error {
	size := d.keyCount() * 3
	if len(m.Keymap) != size || len(m.Colors) != size || len(m.Macros) != d.MacroCapacity() {
		return Refuse("the backup's keys, colors or macros do not fit this keyboard")
	}

	fn := d.slots[keyFn].position * 3
	if !slices.Equal(m.Keymap[fn:fn+3], d.factory[fn:fn+3]) {
		return Refuse("the backup changes the Fn key, whose shortcuts are the way back without NCM")
	}

	return nil
}

func (d *Device) RestoreMemory(ctx context.Context, m Memory) error {
	if err := d.checkKeys(); err != nil {
		return err
	}
	if err := d.CheckMemory(m); err != nil {
		return err
	}

	if err := d.writeMacros(ctx, m.Macros); err != nil {
		return err
	}
	if err := d.writeKeymap(ctx, m.Keymap); err != nil {
		return err
	}

	return d.writeColors(ctx, m.Colors)
}

// Paint shows one color per key in Keys until EndPaint, or until paints stop coming. It writes
// only to working memory, so it does not wear the keyboard out.
func (d *Device) Paint(ctx context.Context, colors []RGB) error {
	buf := make([]byte, 0, tableLen)
	for i, k := range Keys {
		s, ok := d.slots[k.ID]
		if !ok || i >= len(colors) {
			continue
		}

		end := s.led*3 + 3
		if end > tableLen {
			continue
		}
		buf = buf[:max(len(buf), end)]
		copy(buf[end-3:], colors[i][:])
	}

	if err := d.c.write(ctx, cmdPaint, 0, buf); err != nil {
		return fmt.Errorf("paint keys: %w", err)
	}

	return nil
}

func (d *Device) EndPaint(ctx context.Context) error {
	if _, err := d.c.exchange(ctx, cmdEndPaint, 0, 0, nil); err != nil {
		return fmt.Errorf("end live lights: %w", err)
	}

	return nil
}

// SetScreen uploads frames and shows them.
func (d *Device) SetScreen(
	ctx context.Context,
	frames []Frame,
	frameMS int,
) error {
	if len(frames) == 0 || len(frames) > MaxFrames {
		return Refuse("the display takes 1 to %d frames", MaxFrames)
	}
	if err := checkFrameMS(frameMS); err != nil {
		return err
	}

	data := make([]byte, 0, len(frames)*frameLen)
	for _, f := range frames {
		data = append(data, f[:]...)
	}

	if err := d.c.session(ctx, func() error {
		return d.c.write(ctx, cmdWriteScreen, 0, data)
	}); err != nil {
		return fmt.Errorf("write pictures: %w", err)
	}

	return d.updateConfig(ctx, func(c *config) error {
		c[cfgScreenMode] = screenCustom
		c[cfgScreenFrames] = byte(len(frames))
		c.setFrameMS(frameMS)

		return nil
	})
}

type Battery struct {
	Percent  int  `json:"percent"`
	Charging bool `json:"charging"`
}

func (d *Device) Battery(ctx context.Context) (Battery, error) {
	b, err := d.c.read(ctx, cmdBattery, 0, batteryLen)
	if err != nil {
		return Battery{}, fmt.Errorf("read battery: %w", err)
	}
	if b[0] > 100 {
		return Battery{}, fmt.Errorf("the keyboard reports a battery level of %d%%", b[0])
	}

	return Battery{
		Percent:  int(b[0]),
		Charging: b[1] == 1,
	}, nil
}
