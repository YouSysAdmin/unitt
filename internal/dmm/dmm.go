// Package dmm defines what the rest of the program knows about a multimeter: a
// reading, and the protocol a model implements. Nothing here is specific to one
// model.
package dmm

import (
	"math"
	"strconv"
	"strings"
	"time"
)

// Protocol speaks the language of one multimeter model. Commands are complete
// byte sequences, ready to be written to the cable.
type Protocol interface {
	// Model is the name of the multimeter, "UT181A".
	Model() string
	// Start asks for measurements. It is sent when the cable opens and again
	// whenever the meter falls silent.
	Start() []byte
	// Stop ends the measurements, nil when there is nothing to send.
	Stop() []byte
	// PollInterval is how often Start is repeated for a meter that answers each
	// request with one reading. The next request waits for the answer, so a slow
	// meter is asked less often. 0 means the meter streams on its own.
	PollInterval() time.Duration
	// NewDecoder returns a decoder for a freshly opened cable.
	NewDecoder() Decoder
	// Controls lists what can be changed while the meter shows r, a reading
	// this protocol decoded.
	Controls(r *Reading) Controls
	// SilentHint tells the user what to check when the meter does not answer.
	SilentHint() string
}

// Decoder turns the byte stream of the meter into packets.
type Decoder interface {
	// Feed adds received bytes, split anywhere.
	Feed(p []byte)
	// Next returns the next complete packet, false when more bytes are needed.
	Next() (Packet, bool)
}

// Ack is the meter's answer to a command.
type Ack int

// Answers to a command.
const (
	AckNone Ack = iota // not an answer
	AckOK
	AckRejected
)

// Packet is one decoded message. Reading, Ack and Err are all unset for a
// message of no interest.
type Packet struct {
	Raw     []byte
	Reading *Reading
	Ack     Ack
	Err     error // the packet was a reading, but it makes no sense
}

// Option is an entry of a mode or range menu.
type Option struct {
	Name    string
	Command []byte
	Current bool
}

// Controls are the commands available at the moment. A nil command or an empty
// list means the meter does not offer it.
type Controls struct {
	Modes     []Option
	Ranges    []Option
	AutoRange []byte
	Hold      []byte
	// Relative starts the relative mode. Within it the command does what the key
	// of the meter does: take a new reference, or end the mode.
	Relative []byte
	// RelativeOff ends the relative mode, nil outside it.
	RelativeOff []byte
	MinMax      []byte
}

// Status says whether a value is a number.
type Status int

// Value states.
const (
	StatusOK    Status = iota
	StatusBlank        // the meter has no reading to give
	StatusOver         // above the range
	StatusUnder        // below the range
)

// Value is one number with its unit.
type Value struct {
	Num      float64
	Decimals int // digits after the point on the meter's display
	Status   Status
	Unit     Unit
}

// Valid reports that Num is a usable number.
func (v Value) Valid() bool {
	return v.Status == StatusOK && !math.IsNaN(v.Num) && !math.IsInf(v.Num, 0)
}

// Blank reports that there is no reading.
func (v Value) Blank() bool { return !v.Valid() && !v.Overload() }

// Overload reports a reading outside the range.
func (v Value) Overload() bool { return v.Status == StatusOver || v.Status == StatusUnder }

// Base is the number in the unprefixed unit.
func (v Value) Base() float64 { return v.Num * v.Unit.Factor() }

// Text formats the number the way the meter shows it, without the unit.
func (v Value) Text() string {
	switch {
	case v.Status == StatusOver:
		return "OL"
	case v.Status == StatusUnder:
		return "-OL"
	case !v.Valid():
		return "----"
	}

	return strconv.FormatFloat(v.Num, 'f', v.Decimals, 64)
}

// String is the number with its unit.
func (v Value) String() string { return strings.TrimSpace(v.Text() + " " + v.Unit.String()) }

// Aux is a labeled secondary value. Elapsed counts only when Timed is set.
type Aux struct {
	Label   string
	Value   Value
	Elapsed time.Duration
	Timed   bool
}

// Recording is the progress of a recording running on the meter.
type Recording struct {
	Elapsed, Remaining time.Duration
	Samples            uint32
}

// Reading is everything the meter shows at one moment.
type Reading struct {
	Mode  string // "V AC Hz"
	Range string // "600 V", "" when the mode has a fixed one
	// Series changes when readings stop being comparable, so that graphs and
	// statistics start over. A range change keeps it.
	Series   string
	Auto     bool
	Hold     bool
	MinMax   bool
	HighVolt bool
	// LeadError means the leads are in the wrong jacks for the mode. Main is
	// blank then, whatever number the meter sends along.
	LeadError  bool
	LowBattery bool
	Diode      bool // a diode test
	Main       Value
	Aux        []Aux
	Fast       *Value // the quick reading behind a bargraph
	Recording  *Recording
	// State is for the protocol's own use in Controls.
	State any
}
