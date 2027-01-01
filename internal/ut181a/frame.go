package ut181a

import (
	"bytes"
	"encoding/binary"
)

const (
	headerLen   = 4 // magic and length
	checksumLen = 2
	// maxLength bounds the length field. The largest known packet holds 250
	// record samples of 9 bytes, anything far above it is a false header.
	maxLength = 4096
)

var magic = []byte{0xAB, 0xCD}

// encode wraps payload in a frame.
func encode(payload []byte) []byte {
	out := make([]byte, 0, headerLen+len(payload)+checksumLen)
	out = append(out, magic...)
	out = binary.LittleEndian.AppendUint16(out, uint16(len(payload)+checksumLen)) //nolint:gosec // payloads are far below 64 KiB
	out = append(out, payload...)

	return binary.LittleEndian.AppendUint16(out, checksum(out[2:]))
}

// checksum is the sum of the length field and the payload.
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

// next returns the payload of the next complete frame, false when more bytes are
// needed. Garbage and frames with a bad checksum are skipped. The payload stays
// valid after later calls.
func (d *framer) next() ([]byte, bool) {
	for {
		i := bytes.Index(d.buf, magic)
		if i < 0 {
			// the last byte may be the first half of the magic
			d.buf = d.buf[max(len(d.buf)-1, 0):]

			return nil, false
		}

		d.buf = d.buf[i:]
		if len(d.buf) < headerLen {
			return nil, false
		}

		n := int(binary.LittleEndian.Uint16(d.buf[2:]))
		if n <= checksumLen || n > maxLength {
			d.buf = d.buf[1:]

			continue
		}

		end := headerLen + n
		if len(d.buf) < end {
			return nil, false
		}

		sumAt := end - checksumLen
		if checksum(d.buf[2:sumAt]) != binary.LittleEndian.Uint16(d.buf[sumAt:]) {
			d.buf = d.buf[1:]

			continue
		}

		payload := bytes.Clone(d.buf[headerLen:sumAt])
		d.buf = d.buf[end:]

		return payload, true
	}
}
