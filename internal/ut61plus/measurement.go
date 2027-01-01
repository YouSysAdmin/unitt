package ut61plus

import (
	"fmt"
	"strconv"
	"strings"

	"unitt/internal/dmm"
)

// A measurement is: mode, range, seven characters of the display, two bytes of
// bargraph, three bytes of flags. The range and the flags have 0x30 added.
const (
	measurementLen = 14
	displayAt      = 2
	displayEnd     = 9
	flagsAt        = 11
	lowNibble      = 0x0F
)

// Bits of the three flag bytes.
const (
	flag1Rel  = 0x01
	flag1Hold = 0x02
	flag1Min  = 0x04
	flag1Max  = 0x08

	flag2HighVolt   = 0x01
	flag2LowBattery = 0x02
	flag2Manual     = 0x04

	flag3PeakMin = 0x02
	flag3PeakMax = 0x04
	flag3AC      = 0x08 // only meaningful in AC+DC
)

// state is what Controls needs to know about a reading.
type state struct {
	mode     mode
	manual   bool
	min, max bool
	rel      bool
}

// measurement is a decoded packet. ac marks the AC component of AC+DC.
type measurement struct {
	dmm.Reading

	ac bool
}

func (v variant) parse(p []byte) (*measurement, error) {
	md := mode(p[0])
	fn, known := functions[md]
	if !known {
		return nil, fmt.Errorf("unknown mode 0x%02X", p[0])
	}

	ranges := v.ranges[md]
	n := int(p[1] & lowNibble)
	if n >= len(ranges) {
		return nil, fmt.Errorf("the %s has no range %d in %s", v.name, n, fn.name)
	}

	number, unitName, hasNumber := strings.Cut(ranges[n], " ")
	if !hasNumber {
		unitName = number
	}

	f1, f2, f3 := p[flagsAt], p[flagsAt+1], p[flagsAt+2]
	st := state{mode: md, manual: f2&flag2Manual != 0, min: f1&flag1Min != 0, max: f1&flag1Max != 0, rel: f1&flag1Rel != 0}
	m := &measurement{ac: md == modeACDC && f3&flag3AC != 0}
	m.Mode = fn.name
	for _, tag := range []struct {
		on   bool
		name string
	}{
		{f1&flag1Rel != 0, " REL"},
		{st.max, " MAX"},
		{st.min, " MIN"},
		{f3&flag3PeakMax != 0, " Peak MAX"},
		{f3&flag3PeakMin != 0, " Peak MIN"},
	} {
		if tag.on {
			m.Mode += tag.name
		}
	}

	m.Series = m.Mode
	if hasNumber {
		m.Range = ranges[n]
	}

	m.Auto = !st.manual && len(ranges) > 1
	m.Hold = f1&flag1Hold != 0
	m.MinMax = st.min || st.max
	m.HighVolt = f2&flag2HighVolt != 0
	m.Diode = md == modeDiode
	m.LowBattery = f2&flag2LowBattery != 0
	m.State = st

	value, err := parseDisplay(md, string(p[displayAt:displayEnd]))
	if err != nil {
		return nil, err
	}

	value.Unit = dmm.Unit{Prefix: strings.TrimSuffix(unitName, fn.base), Base: fn.base, Coupling: fn.coupling}
	if m.ac {
		value.Unit.Coupling = "AC"
	}

	m.Main = value

	return m, nil
}

// parseDisplay reads the characters on the display. The decimal point and the
// sign may stand apart from the digits: " .OL   ", "- 1.609".
func parseDisplay(md mode, display string) (dmm.Value, error) {
	s := strings.ReplaceAll(display, " ", "")
	dashes := strings.Count(s, "-")
	onlyDashes := dashes == len(s)

	switch {
	case md == modeNCV && s == "EF":
		return dmm.Value{}, nil // no field
	case md == modeNCV && onlyDashes && !strings.Contains(display[:3], "-"):
		return dmm.Value{Num: float64(dashes)}, nil // a dash for each level
	case onlyDashes:
		return dmm.Value{Status: dmm.StatusBlank}, nil
	case strings.Contains(s, "O") && strings.Contains(s, "L"):
		if dashes > 0 {
			return dmm.Value{Status: dmm.StatusUnder}, nil
		}

		return dmm.Value{Status: dmm.StatusOver}, nil
	}

	if strings.Trim(s, "-.0123456789") != "" { // ParseFloat also takes "1e5" and "inf"
		return dmm.Value{}, fmt.Errorf("unexpected display %q", display)
	}

	num, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return dmm.Value{}, fmt.Errorf("unexpected display %q", display)
	}

	_, fraction, _ := strings.Cut(s, ".")

	return dmm.Value{Num: num, Decimals: len(fraction)}, nil
}

// pairer joins the components of AC+DC. The meter sends them in turns, as its
// display does.
type pairer struct {
	series string
	dc, ac *dmm.Value
}

// join makes DC the main value and AC the secondary one.
func (j *pairer) join(m *measurement) *dmm.Reading {
	r := &m.Reading
	st, _ := r.State.(state)
	if st.mode != modeACDC || r.Series != j.series {
		*j = pairer{series: r.Series}
	}

	if st.mode != modeACDC {
		return r
	}

	v := r.Main
	if m.ac {
		j.ac = &v
	} else {
		j.dc = &v
	}

	r.Main = dmm.Value{Status: dmm.StatusBlank, Unit: dmm.Unit{Base: "V", Coupling: "DC"}}
	if j.dc != nil {
		r.Main = *j.dc
	}

	if j.ac != nil {
		r.Aux = []dmm.Aux{{Label: "AC", Value: *j.ac}}
	}

	return r
}
