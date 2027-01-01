package dmm

import (
	"bytes"
	"math"
	"strconv"
	"strings"
)

// Unit is a unit of measurement. Base and Coupling stay the same when the meter
// changes its range, Prefix does not.
type Unit struct {
	Prefix   string // "k", "µ", ...
	Base     string // "V", "Ω", ...
	Coupling string // "DC", "AC", "AC+DC" or ""
}

var prefixFactor = map[string]float64{"n": 1e-9, "µ": 1e-6, "m": 1e-3, "": 1, "k": 1e3, "M": 1e6}

// ParseUnit reads a unit the way UNI-T meters send it: 0-terminated Latin-1,
// "u" for micro and "~" for ohm.
func ParseUnit(b []byte) Unit {
	b, _, _ = bytes.Cut(b, []byte{0})
	runes := make([]rune, 0, len(b))
	for _, c := range b {
		switch {
		case c == '~':
			runes = append(runes, 'Ω')
		case c >= 0x20 && c < 0x7F || c >= 0xA0:
			runes = append(runes, rune(c))
		}
	}

	s := string(runes)
	var u Unit
	for _, c := range []struct{ wire, name string }{{"ac+dc", "AC+DC"}, {"DC", "DC"}, {"AC", "AC"}} {
		if rest, ok := strings.CutSuffix(s, c.wire); ok {
			s, u.Coupling = rest, c.name

			break
		}
	}

	u.Base = s
	for _, p := range []struct{ wire, name string }{{"n", "n"}, {"u", "µ"}, {"m", "m"}, {"k", "k"}, {"M", "M"}} {
		if rest, ok := strings.CutPrefix(s, p.wire); ok && rest != "" {
			u.Prefix, u.Base = p.name, rest

			break
		}
	}

	return u
}

// String is the unit as shown, "mV DC".
func (u Unit) String() string {
	return strings.TrimSpace(u.Prefix + u.Base + " " + u.Coupling)
}

// Factor converts a number in this unit to the unprefixed one.
func (u Unit) Factor() float64 { return prefixFactor[u.Prefix] }

// FormatBase formats v, a number in the unprefixed unit, with the prefix that
// suits its size. Units without prefixes keep their plain form.
func (u Unit) FormatBase(v float64) string {
	prefix := ""
	switch u.Base {
	case "V", "A", "Ω", "F", "S", "Hz", "s":
		prefix = bestPrefix(math.Abs(v))
	}

	return FormatNumber(v/prefixFactor[prefix]) + " " + prefix + u.Base
}

func bestPrefix(abs float64) string {
	if abs == 0 {
		return ""
	}

	for _, p := range []string{"M", "k", "", "m", "µ"} {
		if abs >= prefixFactor[p] {
			return p
		}
	}

	return "n"
}

// FormatNumber formats v with about five significant digits and no exponent.
func FormatNumber(v float64) string {
	decimals := 4
	for limit := 10.0; decimals > 0 && math.Abs(v) >= limit; limit *= 10 {
		decimals--
	}

	return strconv.FormatFloat(v, 'f', decimals, 64)
}
