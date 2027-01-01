package ut181a

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"slices"
	"sync"
	"time"
)

const simPeriod = 100 * time.Millisecond

// Sim is a simulated meter on V DC. It speaks the wire protocol, so everything
// above the cable runs as it does with a real one.
type Sim struct {
	r *io.PipeReader
	w *io.PipeWriter

	mu      sync.Mutex // guards the fields below and writes to w
	dec     framer
	stream  bool
	mode    mode
	rang    byte
	auto    bool
	hold    bool
	held    float64
	minMax  bool
	began   time.Time
	started time.Time
	ref     float64
	lo, hi  float64
	loAt    uint32
	hiAt    uint32
	sum     float64
	count   int

	done chan struct{}
	stop func()
}

// NewSim starts a simulated meter.
func NewSim() *Sim {
	r, w := io.Pipe()
	s := &Sim{r: r, w: w, mode: 0x3111, rang: 2, auto: true, began: time.Now(), done: make(chan struct{})}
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
	s.dec.Feed(b)
	var replies [][]byte
	for payload, ok := s.dec.next(); ok; payload, ok = s.dec.next() {
		if payload[0] == cmdMonitor {
			s.stream = len(payload) > 1 && payload[1] == 1

			continue
		}

		if reply := memoryReply(payload); reply != nil {
			replies = append(replies, reply)

			continue
		}

		reply := []byte{typeReply, 'E', 'R'}
		if s.command(payload) {
			reply = []byte{typeReply, 'O', 'K'}
		}

		replies = append(replies, reply)
	}
	s.mu.Unlock()

	// the pipe blocks until read, as the reader may hold the caller's lock
	go func() {
		for _, r := range replies {
			_, _ = s.w.Write(encode(r))
		}
	}()

	return len(b), nil
}

func (s *Sim) command(p []byte) bool {
	switch {
	case p[0] == cmdSetMode && len(p) == 3:
		want := mode(binary.LittleEndian.Uint16(p[1:]))
		known := slices.ContainsFunc(s.mode.variants(), func(v variant) bool {
			other, ok := v.mode.toggleRel()

			return v.mode == want || ok && other == want
		})
		if !known {
			return false
		}

		if want.isRel() {
			s.ref = s.signal()
		}

		s.mode, s.minMax = want, false
	case p[0] == cmdSetRange && len(p) == 2:
		if int(p[1]) > len(s.mode.ranges()) {
			return false
		}

		if s.auto = p[1] == 0; !s.auto {
			s.rang = p[1]
		} else {
			s.rang = 2
		}
	case p[0] == cmdSetMinMax && len(p) == 2:
		s.minMax, s.count, s.sum, s.started = p[1] == 1, 0, 0, time.Now()
	case p[0] == cmdHold:
		s.hold, s.held = !s.hold, s.signal()
	default:
		return false
	}

	return true
}

// signal is the simulated input: 12 V with a slow swing and some noise.
func (s *Sim) signal() float64 {
	t := time.Since(s.began).Seconds()

	return 12 + 1.5*math.Sin(t/4) + 0.4*math.Sin(t*1.7) + rand.Float64()*0.05 //nolint:gosec // noise
}

func (s *Sim) run() {
	tick := time.NewTicker(simPeriod)
	defer tick.Stop()
	for {
		select {
		case <-s.done:
			_ = s.w.Close()

			return
		case <-tick.C:
		}

		s.mu.Lock()
		stream, payload := s.stream, s.packet()
		s.mu.Unlock()
		if stream {
			_, _ = s.w.Write(encode(payload))
		}
	}
}

func (s *Sim) packet() []byte {
	v := s.signal()
	if s.hold {
		v = s.held
	}

	const decimals = 0x30
	prec := byte(decimals)
	if limit := []float64{6, 60, 600, 1000}[s.rang-1]; v > limit {
		prec |= 1
	}

	short := func(p []byte, v float64, prec byte) []byte {
		return append(binary.LittleEndian.AppendUint32(p, math.Float32bits(float32(v))), prec)
	}
	full := func(p []byte, v float64, prec byte, unit string) []byte {
		return append(short(p, v, prec), fmt.Appendf(nil, "%s%s", unit, make([]byte, 8-len(unit)))...)
	}

	var flags, flags2 byte
	if s.hold {
		flags |= 0x80
	}

	if s.auto {
		flags2 |= 0x01
	}

	head := func(format byte) []byte {
		p := []byte{typeMeasurement, flags | format, flags2}

		return append(binary.LittleEndian.AppendUint16(p, uint16(s.mode)), s.rang)
	}

	if s.minMax {
		at := uint32(time.Since(s.started).Seconds())
		if s.count == 0 || v > s.hi {
			s.hi, s.hiAt = v, at
		}

		if s.count == 0 || v < s.lo {
			s.lo, s.loAt = v, at
		}

		s.sum += v
		s.count++
		p := short(head(0x20), v, prec)
		p = binary.LittleEndian.AppendUint32(short(p, s.hi, prec), s.hiAt)
		p = binary.LittleEndian.AppendUint32(short(p, s.sum/float64(s.count), prec), at)
		p = binary.LittleEndian.AppendUint32(short(p, s.lo, prec), s.loAt)

		return append(p, "VDC\x00\x00\x00\x00\x00"...)
	}

	switch s.mode {
	case 0x3112, 0x3122:
		return full(full(full(head(0x10), v-s.ref, prec, "VDC"), s.ref, prec, "VDC"), v, prec, "VDC")
	case 0x3121:
		const ac = 0.5

		return full(full(full(head(0x06), math.Hypot(v, ac), prec, "Vac+dc"), ac, decimals, "VAC"), v, prec, "VDC")
	case 0x3131:
		return full(full(head(0x40), v+0.3, prec, "VDC"), v-0.3, prec, "VDC")
	}

	return full(head(0), v, prec, "VDC")
}
