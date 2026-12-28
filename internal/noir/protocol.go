// Package noir speaks the configuration protocol of the Noir Timeless82 v1.
// docs/PROTOCOL.md describes the bytes and where each fact comes from.
package noir

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	packetLen  = 64
	headerLen  = 8
	chunkLen   = packetLen - headerLen
	reportID   = 0x04
	replyWait  = 3 * time.Second // replies through a dongle can take more than a second
	settleWait = 10 * time.Millisecond
)

type command byte

// These are the only commands NCM can send. Firmware update and pairing commands are left
// out on purpose, and exchange has no way to send a raw command byte from outside.
const (
	cmdBegin       command = 0x01
	cmdEnd         command = 0x02
	cmdInfo        command = 0x03
	cmdReadConfig  command = 0x05
	cmdWriteConfig command = 0x06
	cmdReadFactory command = 0x07
	cmdReadKeys    command = 0x08
	cmdWriteKeys   command = 0x09
	cmdReadColors  command = 0x0a
	cmdWriteColors command = 0x0b
	cmdPaint       command = 0x12
	cmdEndPaint    command = 0x13
	cmdReadMacros  command = 0x14
	cmdWriteMacros command = 0x15
	cmdBattery     command = 0x1a
	cmdReadLEDs    command = 0x1b
	cmdWriteScreen command = 0x21
)

// Transport carries 64-byte reports for one caller at a time. Discard drops the replies that
// already arrived.
type Transport interface {
	Write(p []byte) error
	Read(ctx context.Context) ([]byte, error)
	Discard() error
	Close() error
}

type client struct {
	t Transport
}

func packet(
	cmd command,
	offset int,
	n int,
	data []byte,
) []byte {
	p := make([]byte, packetLen)
	p[0] = reportID
	p[3] = byte(cmd)
	p[4] = byte(n)
	p[5] = byte(offset)
	p[6] = byte(offset >> 8)
	copy(p[headerLen:], data)

	sum := checksum(p)
	p[1], p[2] = byte(sum), byte(sum>>8)

	return p
}

func checksum(p []byte) uint16 {
	var sum uint16
	for _, b := range p[3:] {
		sum += uint16(b)
	}

	return sum
}

func (c *client) exchange(
	ctx context.Context,
	cmd command,
	offset int,
	n int,
	data []byte,
) ([]byte, error) {
	if offset < 0 || offset+n > 1<<16 || n > chunkLen {
		return nil, fmt.Errorf("command %#02x: %d bytes at offset %d do not fit in a packet", byte(cmd), n, offset)
	}

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("command %#02x: %w", byte(cmd), err)
	}

	// A reply that came after an earlier timeout would be taken for this one.
	if err := c.t.Discard(); err != nil {
		return nil, fmt.Errorf("command %#02x: %w", byte(cmd), err)
	}
	if err := c.t.Write(packet(cmd, offset, n, data)); err != nil {
		return nil, fmt.Errorf("command %#02x: %w", byte(cmd), err)
	}

	ctx, cancel := context.WithTimeout(ctx, replyWait)
	defer cancel()

	for {
		r, err := c.t.Read(ctx)
		if err != nil {
			return nil, fmt.Errorf("command %#02x at offset %d: no reply: %w", byte(cmd), offset, err)
		}
		if len(r) != packetLen || r[0] != reportID || r[3] != byte(cmd) {
			continue
		}
		if r[7] == 0xff || r[7] == 0xfe {
			return nil, fmt.Errorf("command %#02x at offset %d: keyboard answered error %#02x", byte(cmd), offset, r[7])
		}

		return r[headerLen:], nil
	}
}

func (c *client) read(
	ctx context.Context,
	cmd command,
	offset int,
	n int,
) ([]byte, error) {
	out := make([]byte, 0, n)
	for len(out) < n {
		size := min(chunkLen, n-len(out))

		r, err := c.exchange(ctx, cmd, offset+len(out), size, nil)
		if err != nil {
			return nil, err
		}

		out = append(out, r[:size]...)
	}

	return out, nil
}

func (c *client) write(
	ctx context.Context,
	cmd command,
	offset int,
	data []byte,
) error {
	for done := 0; done < len(data); {
		size := min(chunkLen, len(data)-done)

		if _, err := c.exchange(ctx, cmd, offset+done, size, data[done:done+size]); err != nil {
			return err
		}

		done += size
	}

	return nil
}

// session wraps fn in the begin and end commands. End is sent even when fn fails or ctx is
// canceled, so the keyboard is never left waiting inside a change.
func (c *client) session(ctx context.Context, fn func() error) error {
	if _, err := c.exchange(ctx, cmdBegin, 0, 0, nil); err != nil {
		return err
	}

	err := fn()
	time.Sleep(settleWait)
	_, endErr := c.exchange(context.WithoutCancel(ctx), cmdEnd, 0, 0, nil)

	return errors.Join(err, endErr)
}
