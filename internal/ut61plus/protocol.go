// Package ut61plus implements the protocol of the UNI-T UT61B+, UT61D+ and
// UT61E+. The older UT61 models without the plus speak another one.
package ut61plus

import (
	"slices"
	"time"

	"unitt/internal/dmm"
)

// Commands are single bytes, most of them stand for a key of the meter.
const (
	cmdMinMax      = 0x41 // off, MAX, MIN, MAX, ...
	cmdMinMaxOff   = 0x42
	cmdRange       = 0x46 // from auto to manual, then one range up
	cmdAuto        = 0x47
	cmdRelative    = 0x48
	cmdHz          = 0x49
	cmdHold        = 0x4A
	cmdSelect      = 0x4C
	cmdMeasurement = 0x5E
)

// A reply to a command is FF and a status, 00 when the command was taken.
const (
	replyLen  = 2
	replyMark = 0xFF
)

// pollInterval matches the display, which changes every 300 ms at best.
const pollInterval = 300 * time.Millisecond

// variant is what sets one model apart from the others.
type variant struct {
	name   string
	ranges ladder
	// noSelect lists modes at a dial position where SELECT does nothing.
	noSelect []mode
}

// Protocol is the dmm.Protocol of one model.
type Protocol struct{ variant }

var _ dmm.Protocol = Protocol{}

// The models.
var (
	UT61B = Protocol{variant{name: "UT61B+", ranges: counts6k("6 A", "10 A"), noSelect: []mode{modeVAC, modeVDC, modeNCV}}}
	UT61D = Protocol{variant{name: "UT61D+", ranges: counts6k("6 A", "20 A"), noSelect: []mode{modeLoZ, modeNCV}}}
	UT61E = Protocol{variant{name: "UT61E+", ranges: counts22k(), noSelect: []mode{modeHFE, modeNCV}}}
)

// hzModes are the modes where the Hz/% key does something.
var hzModes = []mode{modeVAC, modeMVAC, modeUAAC, modeMAAC, modeAAC, modeLoZ, modeFrequency, modeDuty}

// Model names the meter.
func (p Protocol) Model() string { return p.name }

// Start asks for one measurement.
func (Protocol) Start() []byte { return encode(cmdMeasurement) }

// Stop is nil, the meter sends nothing unasked.
func (Protocol) Stop() []byte { return nil }

// PollInterval is how often to ask.
func (Protocol) PollInterval() time.Duration { return pollInterval }

// SilentHint names the key that enables the USB port.
func (Protocol) SilentHint() string {
	return "Hold the USB/Hz key on the meter until the S icon shows."
}

// NewDecoder returns a decoder for a new session.
func (p Protocol) NewDecoder() dmm.Decoder { return &decoder{variant: p.variant} }

// Controls lists the keys that work in the mode of r. The meter has no command
// for a particular mode or range, only the keys that step through them.
func (p Protocol) Controls(r *dmm.Reading) dmm.Controls {
	st, ok := r.State.(state)
	if !ok {
		return dmm.Controls{}
	}

	fn := functions[st.mode]
	var c dmm.Controls
	if !slices.Contains(p.noSelect, st.mode) {
		c.Modes = append(c.Modes, dmm.Option{Name: "SELECT: next function", Command: encode(cmdSelect)})
	}

	if slices.Contains(hzModes, st.mode) {
		c.Modes = append(c.Modes, dmm.Option{Name: "Hz/%: frequency, duty cycle", Command: encode(cmdHz)})
	}

	if !fn.noHold {
		c.Hold = encode(cmdHold)
	}

	if !fn.noRel {
		c.Relative = encode(cmdRelative) // on and off
		if st.rel {
			c.RelativeOff = c.Relative
		}
	}

	if !fn.noMinMax {
		// the key alone never leaves MIN/MAX, so this goes off, MAX, MIN, off
		c.MinMax = encode(cmdMinMax)
		if st.min {
			c.MinMax = encode(cmdMinMaxOff)
		}
	}

	if len(p.ranges[st.mode]) < 2 || fn.noRange {
		return c
	}

	step := "Next range"
	if !st.manual {
		step = "Manual, keep this range"
	}

	c.AutoRange = encode(cmdAuto)
	c.Ranges = []dmm.Option{
		{Name: "Auto", Command: c.AutoRange, Current: !st.manual},
		{Name: step, Command: encode(cmdRange)},
	}

	return c
}

// decoder turns frames into packets.
type decoder struct {
	framer

	variant variant
	pair    pairer
}

// Next returns the next packet.
func (d *decoder) Next() (dmm.Packet, bool) {
	payload, ok := d.next()
	if !ok {
		return dmm.Packet{}, false
	}

	p := dmm.Packet{Raw: payload}
	switch {
	case len(payload) == measurementLen:
		m, err := d.variant.parse(payload)
		if err != nil {
			p.Err = err

			break
		}

		p.Reading = d.pair.join(m)
	case len(payload) == replyLen && payload[0] == replyMark:
		p.Ack = dmm.AckOK
		if payload[1] != 0 {
			p.Ack = dmm.AckRejected
		}
	}

	return p, true
}
