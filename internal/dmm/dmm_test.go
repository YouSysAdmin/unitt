package dmm

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUnits(t *testing.T) {
	for wire, want := range map[string]string{
		"mVac+dc": "mV AC+DC", "VDC": "V DC", "uADC": "µA DC", "k~": "kΩ", "~": "Ω", "MHz": "MHz", "Hz": "Hz",
		"nS": "nS", "mF": "mF", "ms": "ms", "\xB0C": "°C", "%": "%", "dBm": "dBm", "V\x1b[2J": "V[2J",
	} {
		assert.Equal(t, want, ParseUnit([]byte(wire)).String())
	}

	u := ParseUnit([]byte("k~"))
	assert.InDelta(t, 1000, u.Factor(), 0)
	assert.Equal(t, "47.000 kΩ", u.FormatBase(47000))
	assert.Equal(t, "-1.5000 mV", ParseUnit([]byte("VDC")).FormatBase(-0.0015))
	assert.Equal(t, "25.500 °C", ParseUnit([]byte("\xB0C")).FormatBase(25.5))
}
