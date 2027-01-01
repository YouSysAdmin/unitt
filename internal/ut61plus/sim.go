package ut61plus

import (
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Sim is a simulated meter with its dial on V DC. It speaks the wire protocol, so
// everything above the cable runs as it does with a real one.
type Sim struct {
	r *io.PipeReader
	w *io.PipeWriter

	out  chan []byte
	done chan struct{}
	stop func()

	mu     sync.Mutex // guards the fields below
	dec    framer
	model  variant
	modes  []mode // the SELECT ring
	mode   mode
	rang   int
	manual bool
	hold   bool
	held   float64
	rel    bool
	ref    float64
	minMax byte // 0 or the flag shown
	lo, hi float64
	ac     bool // the component of AC+DC sent last
	began  time.Time
}

// NewSim starts a simulated meter of this model.
func (p Protocol) NewSim() *Sim {
	r, w := io.Pipe()
	s := &Sim{
		r: r, w: w, out: make(chan []byte, 16), done: make(chan struct{}),
		model: p.variant, modes: []mode{modeVDC}, mode: modeVDC, began: time.Now(),
	}
	if len(p.ranges[modeACDC]) > 0 {
		s.modes = append(s.modes, modeACDC)
	}

	s.stop = sync.OnceFunc(func() { close(s.done) })
	go s.run()

	return s
}

// Name names the link.
func (s *Sim) Name() string { return "simulator" }

// Read returns what the meter sent.
func (s *Sim) Read(b []byte) (int, error) { return s.r.Read(b) } //nolint:wrapcheck // in-memory pipe

// Close turns the meter off.
func (s *Sim) Close() error {
	s.stop()

	return s.r.Close() //nolint:wrapcheck // in-memory pipe
}

// Write takes command frames.
func (s *Sim) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dec.Feed(b)
	for payload, ok := s.dec.next(); ok; payload, ok = s.dec.next() {
		reply := encode(replyMark, 0)
		if payload[0] == cmdMeasurement {
			reply = encode(s.packet()...)
		} else {
			s.press(payload[0])
		}

		select {
		case s.out <- reply:
		default: // a busy meter drops requests too
		}
	}

	return len(b), nil
}

// run sends the replies, as a write to the pipe blocks until it is read.
func (s *Sim) run() {
	for {
		select {
		case <-s.done:
			_ = s.w.Close()

			return
		case b := <-s.out:
			_, _ = s.w.Write(b)
		}
	}
}

// press acts on a key. Like the meter, it ignores keys without a use.
func (s *Sim) press(key byte) {
	switch key {
	case cmdHold:
		s.hold, s.held = !s.hold, s.signal()
	case cmdRelative:
		if s.mode != modeACDC {
			s.rel, s.ref = !s.rel, s.signal()
			s.lockRange()
		}
	case cmdMinMax:
		if s.minMax == 0 {
			s.lo, s.hi = math.Inf(1), math.Inf(-1)
			s.lockRange()
		}

		if s.minMax == flag1Max {
			s.minMax = flag1Min
		} else {
			s.minMax = flag1Max
		}
	case cmdMinMaxOff:
		s.minMax = 0
	case cmdAuto:
		s.manual, s.hold = false, false
	case cmdRange:
		if s.manual {
			s.rang = (s.rang + 1) % len(s.model.ranges[s.mode])
		}

		s.lockRange()
		s.hold = false
	case cmdSelect:
		next := (slices.Index(s.modes, s.mode) + 1) % len(s.modes)
		s.mode = s.modes[next]
		s.manual, s.hold, s.rel, s.minMax = false, false, false, 0
	}
}

// lockRange leaves auto-ranging on the range in use.
func (s *Sim) lockRange() {
	if !s.manual {
		s.rang, s.manual = s.fit(s.signal()), true
	}
}

// signal is the simulated input: 12 V with a slow swing and some noise.
func (s *Sim) signal() float64 {
	t := time.Since(s.began).Seconds()

	return 12 + 1.5*math.Sin(t/4) + 0.4*math.Sin(t*1.7) + rand.Float64()*0.05 //nolint:gosec // noise
}

// limit is the full scale of a range.
func (s *Sim) limit(n int) float64 {
	number, _, _ := strings.Cut(s.model.ranges[s.mode][n], " ")
	v, _ := strconv.ParseFloat(number, 64) // the volt ranges all have a number

	return v
}

// fit is the lowest range that holds v.
func (s *Sim) fit(v float64) int {
	last := len(s.model.ranges[s.mode]) - 1
	for n := range last {
		if math.Abs(v) <= s.limit(n) {
			return n
		}
	}

	return last
}

func (s *Sim) packet() []byte {
	v := s.signal()
	if s.hold {
		v = s.held
	}

	s.lo, s.hi = min(s.lo, v), max(s.hi, v)
	switch s.minMax {
	case flag1Max:
		v = s.hi
	case flag1Min:
		v = s.lo
	}

	if !s.manual {
		s.rang = s.fit(v)
	}

	overload := math.Abs(v) > s.limit(s.rang)
	if s.rel {
		v -= s.ref
	}

	flag1, flag2, flag3 := byte(0x30)|s.minMax, byte(0x30), byte(0x30)
	if s.hold {
		flag1 |= flag1Hold
	}

	if s.rel {
		flag1 |= flag1Rel
	}

	if s.manual {
		flag2 |= flag2Manual
	}

	if s.mode == modeACDC {
		if s.ac = !s.ac; s.ac {
			v = 0.5
			flag3 |= flag3AC
		}
	}

	// the seven characters hold a sign, the digits and the point
	decimals := 3 - s.rang
	if s.limit(0) < 6 {
		decimals++ // 22000 counts
	}

	display := fmt.Sprintf("%7.*f", decimals, v)
	if overload {
		display = "  OL.  "
	}

	p := append([]byte{byte(s.mode), 0x30 + byte(s.rang)}, display...) //nolint:gosec // at most 7

	return append(p, 0, 0, flag1, flag2, flag3)
}
