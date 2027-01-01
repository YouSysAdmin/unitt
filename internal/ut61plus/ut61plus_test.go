package ut61plus

import (
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"unitt/internal/dmm"
)

// decode feeds one measurement to a fresh decoder. The flags come without 0x30.
func decode(t *testing.T, p Protocol, md mode, rang byte, display string, f1, f2, f3 byte) *dmm.Reading {
	t.Helper()
	d := p.NewDecoder()

	return feed(t, d, md, rang, display, f1, f2, f3)
}

func feed(t *testing.T, d dmm.Decoder, md mode, rang byte, display string, f1, f2, f3 byte) *dmm.Reading {
	t.Helper()
	require.Len(t, display, 7)
	payload := append([]byte{byte(md), 0x30 | rang}, display...)
	d.Feed(encode(append(payload, 0, 0, 0x30|f1, 0x30|f2, 0x30|f3)...))
	pkt, ok := d.Next()
	require.True(t, ok)
	require.NoError(t, pkt.Err)
	require.NotNil(t, pkt.Reading)

	return pkt.Reading
}

func TestFraming(t *testing.T) {
	assert.Equal(t, "abcd035e01d9", hex.EncodeToString(UT61E.Start()))

	d := UT61E.NewDecoder()
	broken := encode(replyMark, 1)
	broken[len(broken)-1]++
	stream := append([]byte{0x00, 0xAB, 0xAB, 0xCD, 0xFF}, broken...)
	stream = append(stream, encode(replyMark, 0)...)
	stream = append(stream, encode(replyMark, 1)...)
	var acks []dmm.Ack
	for _, b := range stream { // the cable delivers single bytes
		d.Feed([]byte{b})
		for p, ok := d.Next(); ok; p, ok = d.Next() {
			acks = append(acks, p.Ack)
		}
	}
	assert.Equal(t, []dmm.Ack{dmm.AckOK, dmm.AckRejected}, acks)
}

// The displays are ones real meters are known to send.
func TestReadings(t *testing.T) {
	for _, c := range []struct {
		name     string
		proto    Protocol
		mode     mode
		rang     byte
		display  string
		flags    [3]byte
		want     string
		base     float64
		wantMode string
		wantRang string
	}{
		{"battery", UT61E, modeVDC, 0, " 1.6109", [3]byte{}, "1.6109 V DC", 1.6109, "V DC", "2.2 V"},
		{"sign apart", UT61E, modeVDC, 1, "- 1.609", [3]byte{0, 4, 1}, "-1.609 V DC", -1.609, "V DC", "22 V"},
		{"sign inside", UT61B, modeVDC, 1, " - 9.33", [3]byte{}, "-9.33 V DC", -9.33, "V DC", "60 V"},
		{"no decimals", UT61B, modeVDC, 3, "     0 ", [3]byte{0, 4, 0}, "0 V DC", 0, "V DC", "1000 V"},
		{"resistor", UT61E, modeResistance, 3, "  80.45", [3]byte{}, "80.45 kΩ", 80450, "Resistance", "220 kΩ"},
		{"relative", UT61E, modeResistance, 3, "   0.00", [3]byte{1, 4, 0}, "0.00 kΩ", 0, "Resistance REL", "220 kΩ"},
		{"maximum", UT61E, modeVAC, 0, " 0.0791", [3]byte{8, 4, 0}, "0.0791 V AC", 0.0791, "V AC MAX", "2.2 V"},
		{"peak", UT61E, modeVAC, 0, "-0.6668", [3]byte{0, 4, 2}, "-0.6668 V AC", -0.6668, "V AC Peak MIN", "2.2 V"},
		{"capacitor", UT61B, modeCapacitance, 5, "  4.514", [3]byte{}, "4.514 mF", 4.514e-3, "Capacitance", "6 mF"},
		{"millivolts", UT61E, modeMVDC, 0, "- 34.70", [3]byte{0, 4, 1}, "-34.70 mV DC", -0.0347, "mV DC", "220 mV"},
		{"duty", UT61E, modeDuty, 0, "    0.0", [3]byte{}, "0.0 %", 0, "Duty cycle", ""},
		{"ampere", UT61E, modeAAC, 1, "  0.024", [3]byte{0, 4, 0}, "0.024 A AC", 0.024, "A AC", "20 A"},
		{"celsius", UT61D, modeCelsius, 0, "   19.7", [3]byte{}, "19.7 °C", 19.7, "Temperature °C", "300 °C"},
		{"no field", UT61E, modeNCV, 0, "   EF  ", [3]byte{0, 4, 0}, "0", 0, "NCV", ""},
		{"field", UT61B, modeNCV, 0, "   ----", [3]byte{0, 4, 0}, "4", 4, "NCV", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := decode(t, c.proto, c.mode, c.rang, c.display, c.flags[0], c.flags[1], c.flags[2])
			assert.Equal(t, c.want, r.Main.String())
			assert.InDelta(t, c.base, r.Main.Base(), 1e-9)
			assert.Equal(t, c.wantMode, r.Mode)
			assert.Equal(t, c.wantRang, r.Range)
		})
	}
}

func TestDisplayWithoutNumber(t *testing.T) {
	for display, want := range map[string]dmm.Status{
		" .OL   ": dmm.StatusOver, "  O.L  ": dmm.StatusOver, "   OL. ": dmm.StatusOver,
		"- OL.  ": dmm.StatusUnder,
		"  ---- ": dmm.StatusBlank, " ----- ": dmm.StatusBlank, "       ": dmm.StatusBlank,
	} {
		assert.Equal(t, want, decode(t, UT61E, modeResistance, 1, display, 0, 0, 0).Main.Status, display)
	}

	// the dial turned to NCV, nothing measured yet
	assert.True(t, decode(t, UT61D, modeNCV, 0, "  ---- ", 0, 0, 0).Main.Blank())
}

func TestFlags(t *testing.T) {
	r := decode(t, UT61E, modeVDC, 2, "  31.00", flag1Hold, flag2HighVolt|flag2LowBattery, 0)
	assert.True(t, r.Hold)
	assert.True(t, r.HighVolt)
	assert.True(t, r.LowBattery)
	assert.True(t, r.Auto)
	assert.False(t, r.Diode)
	assert.True(t, decode(t, UT61E, modeDiode, 0, " 0.1968", 0, 0, 0).Diode)
	assert.False(t, r.MinMax)
	assert.False(t, decode(t, UT61E, modeVDC, 2, "  31.00", 0, flag2Manual, 0).Auto)
	assert.True(t, decode(t, UT61E, modeVDC, 2, "  31.00", flag1Min, flag2Manual, 0).MinMax)
}

func TestBadMeasurements(t *testing.T) {
	for name, payload := range map[string]string{
		"mode":    "\x40\x30 1.6109\x00\x00000",
		"range":   "\x02\x37 1.6109\x00\x00000",
		"display": "\x02\x30 1e6109\x00\x00000",
		"point":   "\x02\x30 1.6.09\x00\x00000",
	} {
		d := UT61E.NewDecoder()
		d.Feed(encode([]byte(payload)...))
		p, ok := d.Next()
		require.True(t, ok, name)
		require.Error(t, p.Err, name)
		assert.Nil(t, p.Reading, name)
	}
}

func TestACDCComponents(t *testing.T) {
	d := UT61E.NewDecoder()
	r := feed(t, d, modeACDC, 0, " 0.0200", 0, 0, flag3AC)
	assert.True(t, r.Main.Blank())
	require.Len(t, r.Aux, 1)
	assert.Equal(t, "0.0200 V AC", r.Aux[0].Value.String())

	r = feed(t, d, modeACDC, 0, " 1.6113", 0, 0, 0)
	assert.Equal(t, "1.6113 V DC", r.Main.String())
	assert.Equal(t, "0.0200 V AC", r.Aux[0].Value.String())

	series := r.Series
	r = feed(t, d, modeACDC, 0, " 0.0300", 0, 0, flag3AC)
	assert.Equal(t, "1.6113 V DC", r.Main.String())
	assert.Equal(t, "0.0300 V AC", r.Aux[0].Value.String())
	assert.Equal(t, series, r.Series)

	// another mode in between, and MIN/MAX, forget the old components
	feed(t, d, modeVDC, 0, " 1.0000", 0, 0, 0)
	assert.Empty(t, feed(t, d, modeACDC, 0, " 1.0000", 0, 0, 0).Aux)
	assert.True(t, feed(t, d, modeACDC, 0, " 0.0300", flag1Max, 0, flag3AC).Main.Blank())
}

func TestControls(t *testing.T) {
	c := UT61E.Controls(decode(t, UT61E, modeVAC, 0, " 0.0791", 0, 0, 0))
	require.Len(t, c.Modes, 2)
	assert.Equal(t, encode(cmdSelect), c.Modes[0].Command)
	assert.Equal(t, encode(cmdHz), c.Modes[1].Command)
	assert.Equal(t, encode(cmdMinMax), c.MinMax)
	require.Len(t, c.Ranges, 2)
	assert.True(t, c.Ranges[0].Current)

	// MAX leads to MIN, MIN leads out
	c = UT61E.Controls(decode(t, UT61E, modeVAC, 0, " 0.0791", flag1Max, flag2Manual, 0))
	assert.Equal(t, encode(cmdMinMax), c.MinMax)
	assert.False(t, c.Ranges[0].Current)
	c = UT61E.Controls(decode(t, UT61E, modeVAC, 0, " 0.0791", flag1Min, flag2Manual, 0))
	assert.Equal(t, encode(cmdMinMaxOff), c.MinMax)
	assert.Nil(t, c.RelativeOff)
	c = UT61E.Controls(decode(t, UT61E, modeVAC, 0, " 0.0000", flag1Rel, flag2Manual, 0))
	assert.Equal(t, encode(cmdRelative), c.RelativeOff)

	assert.Equal(t, dmm.Controls{}, UT61E.Controls(decode(t, UT61E, modeNCV, 0, "   EF  ", 0, 0, 0)))
	c = UT61E.Controls(decode(t, UT61E, modeCapacitance, 0, "  0.015", 0, 0, 0))
	assert.Nil(t, c.MinMax)
	assert.Empty(t, c.Ranges)
	assert.NotNil(t, c.Relative)
	assert.Empty(t, UT61B.Controls(decode(t, UT61B, modeVDC, 0, "  0.000", 0, 0, 0)).Modes)
	assert.Equal(t, dmm.Controls{}, UT61E.Controls(&dmm.Reading{}))
}

// Every mode in a ladder has a function, and every unit a known prefix.
func TestLadders(t *testing.T) {
	for _, p := range []Protocol{UT61B, UT61D, UT61E} {
		for md, ranges := range p.ranges {
			require.Contains(t, functions, md)
			for n := range ranges {
				r := decode(t, p, md, byte(n), "  1.000", 0, 0, 0)
				assert.Positive(t, r.Main.Base(), "%s %s range %d", p.Model(), r.Mode, n)
				assert.Equal(t, functions[md].base, r.Main.Unit.Base)
			}
		}
	}
}
