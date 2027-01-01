package ut61plus

import (
	"bytes"
	"encoding/binary"
)

const (
	headerLen   = 3 // magic and length
	checksumLen = 2
	// maxLength bounds the length field. A measurement has 16, a name less.
	// Anything far above is a false header, and waiting for it would stall.
	maxLength = 32
)

var magic = []byte{0xAB, 0xCD}

// encode wraps payload in a frame.
func encode(payload ...byte) []byte {
	out := make([]byte, 0, headerLen+len(payload)+checksumLen)
	out = append(out, magic...)
	out = append(out, byte(len(payload)+checksumLen)) //nolint:gosec // payloads are a few bytes
	out = append(out, payload...)

	return binary.BigEndian.AppendUint16(out, checksum(out))
}

// checksum is the sum of everything before it, the header included.
func checksum(b []byte) uint16 {
	var sum uint16
	for _, c := range b {
		sum += uint16(c)
	}

	return sum
}

// framer finds frames in a byte stream that arrives in arbitrary pieces.
type framer struct {
	buf []byte
}

// Feed adds received bytes.
func (d *framer) Feed(p []byte) { d.buf = append(d.buf, p...) }

// next returns the payload of the next frame, skipping garbage and frames with a
// bad checksum. The payload is never empty.
func (d *framer) next() ([]byte, bool) {
	for {
		i := bytes.Index(d.buf, magic)
		if i < 0 {
			// the last byte may be the first half of a header
			d.buf = d.buf[max(len(d.buf)-1, 0):]

			return nil, false
		}

		d.buf = d.buf[i:]
		if len(d.buf) < headerLen {
			return nil, false
		}

		n := int(d.buf[2])
		if n <= checksumLen || n > maxLength {
			d.buf = d.buf[1:]

			continue
		}

		end := headerLen + n
		if len(d.buf) < end {
			return nil, false
		}

		sumAt := end - checksumLen
		if checksum(d.buf[:sumAt]) != binary.BigEndian.Uint16(d.buf[sumAt:]) {
			d.buf = d.buf[1:]

			continue
		}

		payload := bytes.Clone(d.buf[headerLen:sumAt])
		d.buf = d.buf[end:]

		return payload, true
	}
}
