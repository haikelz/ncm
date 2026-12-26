package noir

import (
	"context"
	"sync"
)

// SimVersion is the firmware version the simulated keyboard reports.
const SimVersion = 0x0106

// Sim is an in-memory keyboard for tests and for `ncm serve --sim`. It follows the rules in
// docs/PROTOCOL.md: it ignores packets with a wrong checksum, and it answers an error to
// writes outside a begin and end pair, except for colors, which the Windows app sends alone.
type Sim struct {
	mu      sync.Mutex
	replies [][]byte
	open    bool

	Config  [(maxProfile + 1) * configStride]byte
	Keys    [maxProfile + 1][tableLen]byte
	Colors  [maxProfile + 1][tableLen]byte
	Macros  [24 * macroBlock]byte
	Screen  [1 << 16]byte
	Painted [tableLen]byte // live colors
	Live    bool
	Fail    byte // answer an error to this command
	factory [tableLen]byte
	leds    [maxKeyCount]byte
}

func NewSim() *Sim {
	s := &Sim{}
	copy(s.Config[:], []byte{0, 1, 4, 2, 0, 1, 0xff, 0x00, 0x8a})
	for i := range s.factory {
		if i%3 == 0 {
			s.factory[i] = bindKey
		}
	}

	// Positions run down the columns of a 6-row matrix. LEDs run in reading order.
	for i, k := range Keys {
		p := i%6*21 + i/6
		b, _ := lookupBinding(k.Default)

		copy(s.factory[p*3:], b.Bytes[:])
		s.leds[p] = byte(i)
	}
	for i := range s.Keys {
		s.Keys[i] = s.factory
	}

	return s
}

func (s *Sim) Write(p []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(p) != packetLen || p[0] != reportID || checksum(p) != uint16(p[1])|uint16(p[2])<<8 {
		return nil
	}

	r := make([]byte, packetLen)
	copy(r, p[:headerLen])

	cmd := command(p[3])
	n := int(p[4])
	at := int(p[5]) | int(p[6])<<8
	if n > chunkLen ||
		byte(cmd) == s.Fail ||
		!s.run(cmd, at, p[headerLen:headerLen+n], r[headerLen:headerLen+n]) {
		r[7] = 0xff
	}

	s.replies = append(s.replies, r)

	return nil
}

func (s *Sim) run(
	cmd command,
	at int,
	in []byte,
	out []byte,
) bool {
	info := [infoLen]byte{0xaa, 0x55, 0, 0, 0, 128, 24}
	load := func(mem []byte) bool {
		return at+len(out) <= len(mem) && copy(out, mem[at:]) == len(out)
	}
	store := func(mem []byte) bool {
		return at+len(in) <= len(mem) && copy(mem[at:], in) == len(in)
	}

	// Each profile's table is a separate flash area, so a packet cannot run into the next one.
	table := func(tables *[maxProfile + 1][tableLen]byte) []byte {
		i := at / tableLen
		if i >= len(tables) {
			return nil
		}
		at %= tableLen

		return tables[i][:]
	}

	switch cmd {
	case cmdBegin:
		s.open = true
		return true
	case cmdEnd:
		s.open = false
		return true
	case cmdInfo:
		return load(info[:])
	case cmdReadConfig:
		return load(s.Config[:])
	case cmdReadFactory:
		return load(s.factory[:])
	case cmdReadKeys:
		return load(table(&s.Keys))
	case cmdReadColors:
		return load(table(&s.Colors))
	case cmdReadMacros:
		return load(s.Macros[:])
	case cmdReadLEDs:
		return load(s.leds[:])
	case cmdBattery:
		return load([]byte{0x4f, 1, 0, 0, 0, 0}) // as a real keyboard answered while charging
	case cmdPaint:
		s.Live = true
		return store(s.Painted[:])
	case cmdEndPaint:
		s.Live = false
		return true
	case cmdWriteColors:
		return store(table(&s.Colors))
	case cmdWriteConfig:
		return s.open && store(s.Config[:])
	case cmdWriteKeys:
		return s.open && store(table(&s.Keys))
	case cmdWriteMacros:
		return s.open && store(s.Macros[:])
	case cmdWriteScreen:
		return s.open && store(s.Screen[:])
	}

	return false
}

// Read never waits: a reply that is not there yet will not come.
func (s *Sim) Read(context.Context) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.replies) == 0 {
		return nil, context.DeadlineExceeded
	}

	r := s.replies[0]
	s.replies = s.replies[1:]

	return r, nil
}

func (s *Sim) Discard() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.replies = nil

	return nil
}

func (s *Sim) Close() error {
	return nil
}
