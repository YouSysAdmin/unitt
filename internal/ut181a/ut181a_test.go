package ut181a

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"unitt/internal/dmm"
)

// packet builds a measurement payload from its parts.
func packet(parts ...any) []byte {
	out := []byte{typeMeasurement}
	for _, p := range parts {
		switch v := p.(type) {
		case byte:
			out = append(out, v)
		case mode:
			out = binary.LittleEndian.AppendUint16(out, uint16(v))
		case uint32:
			out = binary.LittleEndian.AppendUint32(out, v)
		case float64:
			out = binary.LittleEndian.AppendUint32(out, math.Float32bits(float32(v)))
		case string:
			out = append(out, v...)
			out = append(out, make([]byte, unitLen-len(v))...)
		}
	}

	return out
}

func TestEncode(t *testing.T) {
	assert.Equal(t, "abcd040005010a00", hex.EncodeToString(encode(monitor(true))))
	// the length field is part of the sum
	assert.Equal(t, "abcd05000111314800", hex.EncodeToString(encode(setMode(0x3111))))
}

func TestDecoder(t *testing.T) {
	a, b := encode([]byte{1, 'O', 'K'}), encode([]byte{2, 0xAB, 0xCD, 3})
	stream := append([]byte{0x00, 0xAB}, a...)
	broken := encode([]byte{9, 9, 9})
	broken[len(broken)-1]++
	stream = append(stream, broken...)
	stream = append(stream, b...)

	var d framer
	var got [][]byte
	for _, c := range stream { // one byte at a time
		d.Feed([]byte{c})
		if p, ok := d.next(); ok {
			got = append(got, p)
		}
	}

	assert.Equal(t, [][]byte{{1, 'O', 'K'}, {2, 0xAB, 0xCD, 3}}, got)
}

func TestParseReply(t *testing.T) {
	ok, valid := parseReply([]byte{1, 'O', 'K'})
	assert.True(t, ok && valid)
	ok, valid = parseReply([]byte{1, 'E', 'R'})
	assert.True(t, !ok && valid)
	_, valid = parseReply([]byte{2, 'O', 'K'})
	assert.False(t, valid)
}

func TestParseNormal(t *testing.T) {
	m, err := parseMeasurement(packet(byte(0x0E), byte(0x03), mode(0x1121), byte(3),
		230.12, byte(0x20), "VAC", 50.01, byte(0x20), "Hz", 19.99, byte(0x20), "ms", 231.0, "VAC"))
	require.NoError(t, err)
	assert.Equal(t, "V AC Hz", m.Mode)
	assert.Equal(t, "600 V", m.Range)
	assert.Equal(t, "230.12 V AC", m.Main.String())
	assert.True(t, m.Auto && m.HighVolt)
	require.Len(t, m.Aux, 2)
	assert.Equal(t, "Frequency 50.01 Hz", m.Aux[0].Label+" "+m.Aux[0].Value.String())
	assert.Equal(t, "Period 19.99 ms", m.Aux[1].Label+" "+m.Aux[1].Value.String())
	require.NotNil(t, m.Fast)
	assert.InDelta(t, 231, m.Fast.Num, 0.001)
}

func TestParseRelative(t *testing.T) {
	m, err := parseMeasurement(packet(byte(0x96), byte(0), mode(0x3112), byte(1),
		0.5, byte(0x40), "VDC", 1.0, byte(0x40), "VDC", 1.5, byte(0x40), "VDC"))
	require.NoError(t, err)
	assert.True(t, m.Hold)
	assert.Equal(t, "V DC REL", m.Mode)
	assert.Equal(t, "0.5000", m.Main.Text())
	assert.Equal(t, "1.5000", m.Aux[1].Value.Text())
}

func TestParseMinMax(t *testing.T) {
	m, err := parseMeasurement(packet(byte(0x27), byte(0), mode(0x3111), byte(1),
		1.0, byte(0x40), 3.0, byte(0x40), uint32(5), 2.0, byte(0x40), uint32(9), 0.0, byte(3), uint32(7), "VDC"))
	require.NoError(t, err)
	assert.Equal(t, "3.0000 V DC", m.Aux[0].Value.String())
	assert.Equal(t, 5*time.Second, m.Aux[0].Elapsed)
	assert.True(t, m.Aux[2].Value.Blank())
}

func TestParsePeakAndComp(t *testing.T) {
	m, err := parseMeasurement(packet(byte(0x42), byte(0), mode(0x3131), byte(1),
		4.0, byte(0x31), "VDC", -4.0, byte(0x32), "VDC"))
	require.NoError(t, err)
	assert.Equal(t, "OL", m.Main.Text())
	assert.Equal(t, "-OL", m.Aux[0].Value.Text())

	m, err = parseMeasurement(packet(byte(0), byte(0x10), mode(0x3111), byte(1),
		0.5, byte(0x40), "VDC", byte(0), byte(1), byte(4), 3.0, 1.0))
	require.NoError(t, err)
	assert.Equal(t, "0.5000 V DC", m.Main.String(), "the comparison after the value is skipped")
}

func TestParseTruncated(t *testing.T) {
	full := packet(byte(0x0E), byte(0), mode(0x1121), byte(3),
		1.0, byte(0), "VAC", 1.0, byte(0), "Hz", 1.0, byte(0), "ms", 1.0, "VAC")
	for n := 1; n < len(full); n++ {
		_, err := parseMeasurement(full[:n])
		assert.Error(t, err, "%d bytes", n)
	}
}

func TestModes(t *testing.T) {
	total := 0
	for base := range families {
		for _, v := range (base | 0x11).variants() {
			total++
			assert.False(t, strings.HasPrefix(v.name, "mode 0x"), v.name)
			if rel, ok := v.mode.toggleRel(); ok {
				total++
				back, _ := rel.toggleRel()
				assert.Equal(t, v.mode, back)
				assert.Contains(t, rel.String(), "REL")
			}
		}
	}

	// the number of mode words both known implementations list
	assert.Equal(t, 79, total)
	assert.Equal(t, "Continuity Open", mode(0x5212).String())
	assert.Equal(t, "mode 0xFFFF", mode(0xFFFF).String())
	_, ok := mode(0x5211).toggleRel()
	assert.False(t, ok)
}

func TestControls(t *testing.T) {
	m, err := parseMeasurement(packet(byte(0), byte(0), mode(0x3122), byte(2), 1.0, byte(0x40), "VDC"))
	require.NoError(t, err)
	c := Protocol{}.Controls(m)
	require.Len(t, c.Modes, 3)
	assert.True(t, c.Modes[1].Current)
	assert.Equal(t, encode(setMode(0x3131)), c.Modes[2].Command)
	require.Len(t, c.Ranges, 5)
	assert.True(t, c.Ranges[2].Current)
	assert.Equal(t, encode(setRange(0)), c.AutoRange)
	assert.Equal(t, encode(setMode(0x3122)), c.Relative, "a new reference")
	assert.Equal(t, encode(setMode(0x3121)), c.RelativeOff)
	assert.Equal(t, encode(setMinMax(true)), c.MinMax)

	m, err = parseMeasurement(packet(byte(0x40), byte(1), mode(0x5211), byte(1), 1.0, byte(0), "~", 1.0, byte(0), "~"))
	require.NoError(t, err)
	c = Protocol{}.Controls(m)
	assert.Nil(t, c.Relative)
	assert.Empty(t, c.Ranges)
}

// TestParseRecordFromMeter decodes what a real UT181A sent for a recording.
func TestParseRecordFromMeter(t *testing.T) {
	raw, err := hex.DecodeString("045245435f303000d1384056564443002f00005b3d00180000000100000016ed82ba4016ed82ba4016ed82ba405b040b21")
	require.NoError(t, err)
	r, err := parseRecord(raw)
	require.NoError(t, err)
	assert.Equal(t, "REC_00", r.Name)
	assert.Equal(t, 61*time.Second, r.Interval)
	assert.Equal(t, 24*time.Second, r.Duration)
	assert.Equal(t, 1, r.Samples)
	assert.Equal(t, "2027-01-01 22:16:08", r.Start.Format(time.DateTime))

	_, err = parseRecord(raw[:30])
	require.Error(t, err)
	_, err = parseSamples([]byte{5, 2, 1, 2, 3}, dmm.Unit{})
	require.Error(t, err)
}

func TestMemoryBusy(t *testing.T) {
	ask := func(context.Context, []byte, func([]byte) bool) ([]byte, error) { return nil, dmm.ErrRejected }
	_, err := Protocol{}.Records(t.Context(), ask)
	require.ErrorIs(t, err, errBusy)
}

// Captured from a UT181A on µA DC showing a lead error.
func TestLeadError(t *testing.T) {
	p, err := hex.DecodeString("02080911" + "8101" + "5d0cca3d20754144430063005b" + "837f603e7541444300815bd9")
	require.NoError(t, err)
	m, err := parseMeasurement(p)
	require.NoError(t, err)
	assert.True(t, m.LeadError)
	assert.True(t, m.Main.Blank())
	assert.Equal(t, "µA DC", m.Main.Unit.String())
	assert.Nil(t, m.Fast)

	p[2] &^= flag2Lead
	m, err = parseMeasurement(p)
	require.NoError(t, err)
	assert.Equal(t, "0.10 µA DC", m.Main.String())
}
