package ut181a

import (
	"fmt"
	"slices"
)

// mode is the meter's mode word. The high byte is the function family, the next
// nibble the variant, the last one 1 for plain and 2 for relative.
type mode uint16

const (
	familyMask  = 0xFF00
	familyDiode = 0x6100
	variantMask = 0x00F0
	lowMask     = 0x000F
	lowPlain    = 1
	lowSecond   = 2
)

// variant is a mode the meter can switch to without moving the dial.
type variant struct {
	mode mode
	name string
}

// family describes one dial function.
type family struct {
	name     string
	variants []string // names of variant nibbles 1, 2, ...
	second   string   // what low nibble 2 means when it is not relative
	rel      []int    // variant nibbles that have a relative mode
	ranges   []string // names of ranges 1, 2, ...
}

var (
	voltRanges     = []string{"6 V", "60 V", "600 V", "1000 V"}
	millivolts     = []string{"60 mV", "600 mV"}
	microamps      = []string{"600 µA", "6000 µA"}
	milliamps      = []string{"60 mA", "600 mA"}
	dcVariants     = []string{"", "AC+DC", "Peak"}
	acVariants     = []string{"", "Hz", "Peak"}
	tempVariants   = []string{"T1, T2", "T2, T1", "T1-T2", "T2-T1"}
	numberedRanges = []string{"range 1", "range 2", "range 3", "range 4"}
)

var families = map[mode]family{
	0x1100: {name: "V AC", variants: []string{"", "Hz", "Peak", "Low pass", "dBV", "dBm"}, rel: []int{1, 4, 5, 6}, ranges: voltRanges},
	0x2100: {name: "mV AC", variants: []string{"", "Hz", "Peak", "AC+DC"}, rel: []int{1, 4}, ranges: millivolts},
	0x3100: {name: "V DC", variants: dcVariants, rel: []int{1, 2}, ranges: voltRanges},
	0x4100: {name: "mV DC", variants: []string{"", "Peak"}, rel: []int{1}, ranges: millivolts},
	0x4200: {name: "Temperature °C", variants: tempVariants, rel: []int{1, 2}},
	0x4300: {name: "Temperature °F", variants: tempVariants, rel: []int{1, 2}},
	0x5100: {name: "Resistance", variants: []string{""}, rel: []int{1},
		ranges: []string{"600 Ω", "6 kΩ", "60 kΩ", "600 kΩ", "6 MΩ", "60 MΩ"}},
	0x5200:      {name: "Continuity", variants: []string{"Short"}, second: "Open"},
	0x5300:      {name: "Conductance", variants: []string{""}, rel: []int{1}},
	familyDiode: {name: "Diode", variants: []string{""}, second: "Alarm"},
	0x6200: {name: "Capacitance", variants: []string{""}, rel: []int{1},
		ranges: []string{"6 nF", "60 nF", "600 nF", "6 µF", "60 µF", "600 µF", "6 mF", "60 mF"}},
	0x7100: {name: "Frequency", variants: []string{""}, rel: []int{1},
		ranges: []string{"60 Hz", "600 Hz", "6 kHz", "60 kHz", "600 kHz", "6 MHz", "60 MHz"}},
	0x7200: {name: "Duty cycle", variants: []string{""}, rel: []int{1}, ranges: numberedRanges},
	0x7300: {name: "Pulse width", variants: []string{""}, rel: []int{1}, ranges: numberedRanges},
	0x8100: {name: "µA DC", variants: dcVariants, rel: []int{1, 2}, ranges: microamps},
	0x8200: {name: "µA AC", variants: acVariants, rel: []int{1}, ranges: microamps},
	0x9100: {name: "mA DC", variants: dcVariants, rel: []int{1, 2}, ranges: milliamps},
	0x9200: {name: "mA AC", variants: acVariants, rel: []int{1}, ranges: milliamps},
	0xA100: {name: "A DC", variants: dcVariants, rel: []int{1, 2}},
	0xA200: {name: "A AC", variants: acVariants, rel: []int{1}},
}

func (m mode) family() (family, bool) {
	f, ok := families[m&familyMask]

	return f, ok
}

func (m mode) variantNo() int { return int(m&variantMask) >> 4 }

// hasRel reports whether low nibble 2 means relative in this variant.
func (m mode) hasRel() bool {
	f, _ := m.family()

	return slices.Contains(f.rel, m.variantNo())
}

// String names the mode, "V AC Hz" or "Resistance REL".
func (m mode) String() string {
	f, ok := m.family()
	v := m.variantNo()
	if !ok || v < 1 || v > len(f.variants) {
		return fmt.Sprintf("mode 0x%04X", uint16(m))
	}

	second := m&lowMask == lowSecond
	suffix := f.variants[v-1]
	if second && f.second != "" {
		suffix = f.second
	}

	name := f.name
	if suffix != "" {
		name += " " + suffix
	}

	if m.isRel() {
		name += " REL"
	}

	return name
}

// isRel reports whether relative is on.
func (m mode) isRel() bool { return m.hasRel() && m&lowMask == lowSecond }

// toggleRel returns the mode with relative switched, false when it has none.
func (m mode) toggleRel() (mode, bool) {
	if !m.hasRel() {
		return m, false
	}

	if m&lowMask == lowSecond {
		return m&^lowMask | lowPlain, true
	}

	return m&^lowMask | lowSecond, true
}

// variants lists the modes reachable at the current dial position.
func (m mode) variants() []variant {
	f, ok := m.family()
	if !ok {
		return nil
	}

	out := make([]variant, 0, len(f.variants)+1)
	for i := range f.variants {
		v := m&familyMask | mode(i+1)<<4 | lowPlain
		out = append(out, variant{mode: v, name: v.String()})
	}

	if f.second != "" {
		v := m&familyMask | 1<<4 | lowSecond
		out = append(out, variant{mode: v, name: v.String()})
	}

	return out
}

// ranges lists the manual ranges, the first one is range 1. Nil means the mode
// has a fixed range.
func (m mode) ranges() []string {
	f, _ := m.family()

	return f.ranges
}
