package ut181a

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"

	"unitt/internal/dmm"
)

// The layouts of a measurement packet, bits 4..6 of the first flag byte.
const (
	formatMask     = 0x70
	formatNormal   = 0x00
	formatRelative = 0x10
	formatMinMax   = 0x20
	formatPeak     = 0x40
)

const (
	flagAux1 = 0x02
	flagAux2 = 0x04
	flagBar  = 0x08
	flagHold = 0x80

	flag2Auto   = 0x01
	flag2HV     = 0x02
	flag2Lead   = 0x08
	flag2Comp   = 0x10
	flag2Record = 0x20

	precOver      = 0x01
	precUnder     = 0x02
	decimalsShift = 4

	unitLen = 8
)

var errShort = errors.New("measurement packet is too short")

// reader walks over a packet. After the first short read every other one returns
// zeros and err stays set.
type reader struct {
	b   []byte
	err error
}

func (r *reader) take(n int) []byte {
	if r.err != nil || len(r.b) < n {
		r.err = errShort

		return make([]byte, n)
	}

	out := r.b[:n]
	r.b = r.b[n:]

	return out
}

func (r *reader) byte() byte     { return r.take(1)[0] }
func (r *reader) uint32() uint32 { return binary.LittleEndian.Uint32(r.take(4)) }
func (r *reader) float() float64 { return float64(math.Float32frombits(r.uint32())) }
func (r *reader) seconds() time.Duration {
	return time.Duration(r.uint32()) * time.Second
}
func (r *reader) unit() dmm.Unit { return dmm.ParseUnit(r.take(unitLen)) }

// short reads a number with its precision byte: two overload bits and the count
// of decimals. Both overload bits together mean that there is no reading.
func (r *reader) short() dmm.Value {
	v := dmm.Value{Num: r.float()}
	prec := r.byte()
	v.Decimals = int(prec >> decimalsShift)
	switch prec & (precOver | precUnder) {
	case precOver:
		v.Status = dmm.StatusOver
	case precUnder:
		v.Status = dmm.StatusUnder
	case precOver | precUnder:
		v.Status = dmm.StatusBlank
	}

	return v
}

func (r *reader) full() dmm.Value {
	v := r.short()
	v.Unit = r.unit()

	return v
}

func (r *reader) bar() *dmm.Value { return &dmm.Value{Num: r.float(), Unit: r.unit()} }

// state is what Controls needs to know about a reading.
type state struct {
	mode   mode
	rang   byte
	auto   bool
	minMax bool
}

// parseMeasurement decodes a payload of type typeMeasurement. The framer never
// returns an empty one.
func parseMeasurement(payload []byte) (*dmm.Reading, error) {
	r := &reader{b: payload[1:]}
	flags, flags2 := r.byte(), r.byte()
	md := mode(binary.LittleEndian.Uint16(r.take(2)))
	rang := r.byte()
	format := flags & formatMask
	m := &dmm.Reading{
		Mode:      md.String(),
		Series:    fmt.Sprintf("%04X/%02X", uint16(md), format),
		Hold:      flags&flagHold != 0,
		Auto:      flags2&flag2Auto != 0,
		MinMax:    format == formatMinMax,
		Diode:     md&familyMask == familyDiode,
		HighVolt:  flags2&flag2HV != 0,
		LeadError: flags2&flag2Lead != 0,
	}
	m.State = state{mode: md, rang: rang, auto: m.Auto, minMax: m.MinMax}
	if ranges := md.ranges(); rang >= 1 && int(rang) <= len(ranges) {
		m.Range = ranges[rang-1]
	}

	// The limits and the result of the meter's own COMP follow the values. They are
	// left out, the program compares by itself.
	comp := flags2&flag2Comp != 0
	switch {
	case flags2&flag2Record != 0 && format != formatMinMax && !comp:
		m.Main = r.full()
		m.Recording = &dmm.Recording{Elapsed: r.seconds(), Remaining: r.seconds(), Samples: r.uint32()}
	case format == formatNormal:
		parseNormal(r, m, md, flags)
	case format == formatRelative:
		m.Main = r.full()
		m.Aux = []dmm.Aux{{Label: "Reference", Value: r.full()}, {Label: "Absolute", Value: r.full()}}
		m.Series += " " + m.Aux[0].Value.String() // a new reference shifts all readings
		if flags&flagBar != 0 {
			m.Fast = r.bar()
		}
	case format == formatMinMax:
		parseMinMax(r, m)
	case format == formatPeak:
		m.Main = r.full()
		m.Aux = []dmm.Aux{{Label: "Peak min", Value: r.full()}}
	default:
		return nil, fmt.Errorf("unknown measurement format 0x%02X", format)
	}

	if r.err != nil {
		return nil, r.err
	}

	if m.LeadError {
		// the meter shows a warning instead of these numbers
		m.Main.Status = dmm.StatusBlank
		m.Aux, m.Fast = nil, nil
	}

	return m, nil
}

func parseNormal(r *reader, m *dmm.Reading, md mode, flags byte) {
	m.Main = r.full()
	label1, label2 := auxLabels(md)
	if flags&flagAux1 != 0 {
		m.Aux = append(m.Aux, dmm.Aux{Label: label1, Value: r.full()})
	}

	if flags&flagAux2 != 0 {
		m.Aux = append(m.Aux, dmm.Aux{Label: label2, Value: r.full()})
	}

	if flags&flagBar != 0 {
		m.Fast = r.bar()
	}
}

func parseMinMax(r *reader, m *dmm.Reading) {
	m.Main = r.short()
	m.Aux = make([]dmm.Aux, 0, 3)
	for _, label := range []string{"Max", "Average", "Min"} {
		m.Aux = append(m.Aux, dmm.Aux{Label: label, Value: r.short(), Elapsed: r.seconds(), Timed: true})
	}

	unit := r.unit()
	m.Main.Unit = unit
	for i := range m.Aux {
		m.Aux[i].Value.Unit = unit
	}
}

// auxLabels names the secondary values of a normal packet.
func auxLabels(m mode) (first, second string) {
	f, ok := m.family()
	v := m.variantNo()
	if !ok || v < 1 || v > len(f.variants) {
		return "Aux 1", "Aux 2"
	}

	switch f.variants[v-1] {
	case "Hz":
		return "Frequency", "Period"
	case "AC+DC":
		return "AC", "DC"
	case "dBV":
		return "Voltage", "Aux 2"
	case "dBm":
		return "Voltage", "Impedance"
	case "T1, T2":
		return "T2", "Aux 2"
	case "T2, T1", "T1-T2", "T2-T1":
		return "T1", "T2"
	}

	return "Aux 1", "Aux 2"
}
