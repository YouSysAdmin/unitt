// Package ut181a implements the protocol of the UNI-T UT181A.
package ut181a

import (
	"time"

	"unitt/internal/dmm"
)

// Protocol is the UT181A's dmm.Protocol.
type Protocol struct{}

var _ dmm.Protocol = Protocol{}

// Model names the meter.
func (Protocol) Model() string { return "UT181A" }

// Start turns the measurement stream on.
func (Protocol) Start() []byte { return encode(monitor(true)) }

// Stop turns the measurement stream off.
func (Protocol) Stop() []byte { return encode(monitor(false)) }

// PollInterval is 0, the meter streams.
func (Protocol) PollInterval() time.Duration { return 0 }

// SilentHint names the menu entry that enables the USB port.
func (Protocol) SilentHint() string {
	return "Turn on SETUP > Communication on the meter. It resets every time the meter is turned off."
}

// NewDecoder returns a decoder for a new session.
func (Protocol) NewDecoder() dmm.Decoder { return &decoder{} }

// Controls lists the commands for the mode of r. The meter cannot leave the
// function its dial is on, so other functions are not offered.
func (Protocol) Controls(r *dmm.Reading) dmm.Controls {
	st, ok := r.State.(state)
	if !ok {
		return dmm.Controls{}
	}

	c := dmm.Controls{Hold: encode(toggleHold()), MinMax: encode(setMinMax(!st.minMax))}
	other, hasRel := st.mode.toggleRel()
	switch {
	case hasRel && st.mode.isRel():
		// setting the mode it is in makes the meter take a new reference
		c.Relative, c.RelativeOff = encode(setMode(st.mode)), encode(setMode(other))
	case hasRel:
		c.Relative = encode(setMode(other))
	}

	for _, v := range st.mode.variants() {
		current := v.mode == st.mode || hasRel && v.mode == other
		c.Modes = append(c.Modes, dmm.Option{Name: v.name, Command: encode(setMode(v.mode)), Current: current})
	}

	ranges := st.mode.ranges()
	if len(ranges) == 0 {
		return c
	}

	c.AutoRange = encode(setRange(0))
	c.Ranges = append(c.Ranges, dmm.Option{Name: "Auto", Command: c.AutoRange, Current: st.auto})
	for i, name := range ranges {
		n := byte(i + 1)
		c.Ranges = append(c.Ranges, dmm.Option{Name: name, Command: encode(setRange(n)), Current: !st.auto && st.rang == n})
	}

	return c
}

// decoder turns frames into packets.
type decoder struct{ framer }

// Next returns the next packet.
func (d *decoder) Next() (dmm.Packet, bool) {
	payload, ok := d.next()
	if !ok {
		return dmm.Packet{}, false
	}

	p := dmm.Packet{Raw: payload}
	if payload[0] == typeMeasurement {
		p.Reading, p.Err = parseMeasurement(payload)

		return p, true
	}

	if accepted, valid := parseReply(payload); valid {
		p.Ack = dmm.AckRejected
		if accepted {
			p.Ack = dmm.AckOK
		}
	}

	return p, true
}
