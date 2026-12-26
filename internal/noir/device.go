package noir

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

const (
	infoLen     = 34
	maxKeyCount = 170
	maxProfile  = 2
	colorSetLen = 512
	batteryLen  = 6
)

// Device is a connected keyboard. Open reads everything a write needs to be safe.
type Device struct {
	c       client
	info    []byte
	factory []byte // three bytes per key position, as the keyboard shipped
	leds    []byte // LED number per key position
	profile int
	slots   map[int]slot
}

type slot struct{ position, led int }

// Raw is the unparsed content of the keyboard's readable memory.
type Raw struct {
	Info    []byte `json:"info"`
	Config  []byte `json:"config"`
	Factory []byte `json:"factory"`
	LEDs    []byte `json:"leds"`
	Profile int    `json:"profile"`
}

func Open(t Transport) (*Device, error) {
	d := &Device{c: client{t: t}}
	err := d.c.session(func() (err error) {
		if d.info, err = d.c.read(cmdInfo, 0, infoLen); err != nil {
			return err
		}
		if d.info[0] != 0xaa || d.info[1] != 0x55 {
			return fmt.Errorf("the keyboard's information block is not in the expected format: % x", d.info)
		}
		n := d.keyCount()
		if n == 0 || n > maxKeyCount {
			return fmt.Errorf("the keyboard reports %d key positions", n)
		}
		if d.factory, err = d.c.read(cmdReadKeys, 0, n*3); err != nil {
			return err
		}
		d.leds, err = d.c.read(cmdReadLEDs, 0, n)
		return err
	})
	if err != nil {
		return nil, err
	}
	active, err := d.c.read(cmdReadConfig, 0, 1)
	if err != nil {
		return nil, err
	}
	if d.profile = int(active[0]); d.profile > maxProfile {
		return nil, fmt.Errorf("the keyboard reports profile %d", d.profile)
	}
	d.locateKeys()
	return d, nil
}

func (d *Device) keyCount() int      { return int(d.info[5]) }
func (d *Device) MacroCapacity() int { return int(d.info[6]) * macroBlock }

// locateKeys matches each physical key to its position by its factory binding.
func (d *Device) locateKeys() {
	d.slots = map[int]slot{}
	for _, k := range Keys {
		def, _ := lookupBinding(k.Default)
		for p := range d.keyCount() {
			if binding(d.factory[p*3:p*3+3]) == def.Bytes {
				d.slots[k.ID] = slot{p, int(d.leds[p])}
				break
			}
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
		return fmt.Errorf("the keyboard's key table does not contain %v, so NCM will not write to it", m)
	}
	return nil
}

func (d *Device) readConfig() (config, error) {
	b, err := d.c.read(cmdReadConfig, d.profile*configLen, configLen)
	if err != nil {
		return config{}, err
	}
	return config(b), nil
}

func (d *Device) Raw() (Raw, error) {
	c, err := d.readConfig()
	return Raw{Info: d.info, Config: c[:], Factory: d.factory, LEDs: d.leds, Profile: d.profile}, err
}

func (d *Device) Settings() (Settings, error) {
	c, err := d.readConfig()
	if err != nil {
		return Settings{}, err
	}
	return c.settings()
}

// updateConfig changes the settings block, sets the display clock and reads the block back.
func (d *Device) updateConfig(change func(*config) error) error {
	c, err := d.readConfig()
	if err != nil {
		return err
	}
	if err := change(&c); err != nil {
		return err
	}
	c.setClock(time.Now())
	if err := d.c.session(func() error { return d.c.write(cmdWriteConfig, d.profile*configLen, c[:]) }); err != nil {
		return err
	}
	got, err := d.readConfig()
	if err != nil {
		return fmt.Errorf("check the settings after writing them: %w", err)
	}
	if !got.sameSettings(c) {
		return fmt.Errorf("the keyboard did not keep the settings: wrote % x, read % x", c[:], got[:])
	}
	return nil
}

func (d *Device) SetSettings(s Settings) error {
	return d.updateConfig(func(c *config) error { return c.apply(s) })
}

func (d *Device) SyncClock() error {
	return d.updateConfig(func(*config) error { return nil })
}

// RestoreConfig writes back a settings block from a backup of the same profile.
func (d *Device) RestoreConfig(profile int, block []byte) error {
	if len(block) != configLen || profile != d.profile {
		return errors.New("the backup's settings block does not match this keyboard's active profile")
	}
	return d.updateConfig(func(c *config) error {
		saved := config(block)
		if _, err := saved.settings(); err != nil {
			return err
		}
		*c = saved
		return nil
	})
}

// SetKeymap writes the whole key table: the factory table with these keys replaced.
func (d *Device) SetKeymap(actions map[int]string, macros []Macro) error {
	if err := d.checkKeys(); err != nil {
		return err
	}
	table := slices.Clone(d.factory)
	for id, action := range actions {
		s, ok := d.slots[id]
		if !ok {
			return fmt.Errorf("no key with ID %d", id)
		}
		if id == keyFn {
			return errors.New("the Fn key cannot be remapped, because its shortcuts are the way back without NCM")
		}
		b, err := parseAction(action, macros)
		if err != nil {
			return err
		}
		copy(table[s.position*3:], b[:])
	}
	return d.c.session(func() error { return d.c.write(cmdWriteKeys, 0, table) })
}

// SetMacros replaces the whole macro memory.
func (d *Device) SetMacros(macros []Macro) error {
	b, err := encodeMacros(macros, d.MacroCapacity())
	if err != nil {
		return err
	}
	return d.c.session(func() error { return d.c.write(cmdWriteMacros, 0, b) })
}

// SetColors replaces one per-key color set. Keys that are not listed turn off.
func (d *Device) SetColors(set int, colors map[int]RGB) error {
	if set < 0 || set >= ColorSlots {
		return fmt.Errorf("color slot goes from 0 to %d", ColorSlots-1)
	}
	if err := d.checkKeys(); err != nil {
		return err
	}
	buf := make([]byte, d.keyCount()*3)
	for id, c := range colors {
		s, ok := d.slots[id]
		if !ok {
			return fmt.Errorf("no key with ID %d", id)
		}
		if s.led*3+3 > len(buf) {
			return fmt.Errorf("key %d has no LED", id)
		}
		copy(buf[s.led*3:], c[:])
	}
	return d.c.write(cmdWriteColors, set*colorSetLen, buf)
}

// SetScreen uploads frames and shows them.
func (d *Device) SetScreen(frames []Frame, frameMS int) error {
	if len(frames) == 0 || len(frames) > MaxFrames {
		return fmt.Errorf("the display takes 1 to %d frames", MaxFrames)
	}
	if frameMS < 0 || frameMS > 0xffff {
		return errors.New("frame time goes from 0 to 65535 ms")
	}
	data := make([]byte, 0, len(frames)*frameLen)
	for _, f := range frames {
		data = append(data, f[:]...)
	}
	if err := d.c.session(func() error { return d.c.write(cmdWriteScreen, 0, data) }); err != nil {
		return err
	}
	return d.updateConfig(func(c *config) error {
		c[cfgScreenMode], c[cfgScreenFrames] = screenCustom, byte(len(frames))
		c[cfgFrameMS], c[cfgFrameMS+1] = byte(frameMS), byte(frameMS>>8)
		return nil
	})
}

type Battery struct {
	Percent  int  `json:"percent"`
	Charging bool `json:"charging"`
}

func (d *Device) Battery() (Battery, error) {
	b, err := d.c.read(cmdBattery, 0, batteryLen)
	if err != nil {
		return Battery{}, err
	}
	if b[0] > 100 {
		return Battery{}, fmt.Errorf("the keyboard reports a battery level of %d%%", b[0])
	}
	return Battery{Percent: int(b[0]), Charging: b[1] == 1}, nil
}
