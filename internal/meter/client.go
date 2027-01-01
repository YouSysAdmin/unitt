// Package meter keeps a session with a multimeter of any model: it opens the
// cable, starts the measurements, sends commands and reconnects when the cable
// goes away.
package meter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"unitt/internal/dmm"
)

// State is the state of the connection.
type State int

// Connection states.
const (
	Disconnected State = iota // no cable, or it cannot be opened
	Waiting                   // cable open, the meter is silent
	Connected                 // measurements arrive
)

// Event is what Events delivers. A nil Reading means the state changed.
type Event struct {
	State   State
	Cable   string
	Err     error
	Time    time.Time
	Reading *dmm.Reading
	Raw     []byte // the packet Reading came in, also set with Err for a bad one
}

// Port is an open link to the meter.
type Port interface {
	io.ReadWriteCloser
	Name() string
}

// Errors Do returns.
var (
	ErrNotConnected = errors.New("the meter is not connected")
	ErrNoReply      = errors.New("the meter did not reply")
)

const (
	reopenDelay  = time.Second
	replyTimeout = time.Second
	// askTimeout leaves room for the largest reply, over two seconds at 9600 baud.
	askTimeout = 6 * time.Second
	// silence is how long the stream may pause before it is started again. The
	// user may turn communication on, or the meter itself, after the program.
	silence = 2 * time.Second
	// pollTimeout is when an unanswered request for a reading counts as lost.
	pollTimeout = time.Second
)

// Client talks to one meter. Run drives it, Do may be called from any goroutine.
type Client struct {
	proto   dmm.Protocol
	open    func() (Port, error)
	events  chan Event
	replies chan dmm.Packet // everything but readings
	heard   atomic.Int64    // when bytes last arrived, in Unix nanoseconds

	cmdMu sync.Mutex // one command waits for its reply at a time
	mu    sync.Mutex // guards port and writes to it
	port  Port
}

// New returns a client that speaks proto over the link open returns.
func New(proto dmm.Protocol, open func() (Port, error)) *Client {
	return &Client{proto: proto, open: open, events: make(chan Event, 64), replies: make(chan dmm.Packet, 4)}
}

// Events delivers measurements and state changes. It is closed when Run ends.
func (c *Client) Events() <-chan Event { return c.events }

// Run keeps the session up until ctx is canceled.
func (c *Client) Run(ctx context.Context) {
	defer close(c.events)
	for ctx.Err() == nil {
		port, err := c.open()
		if err == nil {
			err = c.session(ctx, port)
		}

		if ctx.Err() != nil {
			return
		}

		c.emit(ctx, Event{State: Disconnected, Err: err, Time: time.Now()})
		select {
		case <-ctx.Done():
		case <-time.After(reopenDelay):
		}
	}
}

// Do sends a command and waits for the meter to accept it.
func (c *Client) Do(ctx context.Context, command []byte) error {
	_, err := c.exchange(ctx, command, replyTimeout, func(p dmm.Packet) bool { return p.Ack == dmm.AckOK })

	return err
}

// Ask is the client's dmm.Ask.
func (c *Client) Ask(ctx context.Context, command []byte, match func(raw []byte) bool) ([]byte, error) {
	p, err := c.exchange(ctx, command, askTimeout, func(p dmm.Packet) bool { return p.Ack == dmm.AckNone && match(p.Raw) })

	return p.Raw, err
}

// exchange sends a command and returns the first reply match accepts.
func (c *Client) exchange(ctx context.Context, command []byte, timeout time.Duration, match func(dmm.Packet) bool) (dmm.Packet, error) {
	c.cmdMu.Lock()
	defer c.cmdMu.Unlock()

	// drop a late reply to an earlier command
	for len(c.replies) > 0 {
		<-c.replies
	}

	if err := c.write(command); err != nil {
		return dmm.Packet{}, err
	}

	expired := time.After(timeout)
	for {
		select {
		case p := <-c.replies:
			if p.Ack == dmm.AckRejected {
				return dmm.Packet{}, dmm.ErrRejected
			}

			if match(p) {
				return p, nil
			}
		case <-expired:
			return dmm.Packet{}, ErrNoReply
		case <-ctx.Done():
			return dmm.Packet{}, context.Cause(ctx) //nolint:wrapcheck // the caller's own cause
		}
	}
}

func (c *Client) write(command []byte) error {
	if len(command) == 0 {
		return nil
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.port == nil {
		return ErrNotConnected
	}

	if _, err := c.port.Write(command); err != nil {
		return fmt.Errorf("sending a command: %w", err)
	}

	return nil
}

func (c *Client) setPort(p Port) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.port = p
}

func (c *Client) emit(ctx context.Context, e Event) {
	select {
	case c.events <- e:
	case <-ctx.Done():
	}
}

// session runs one open link until it fails or ctx is canceled.
func (c *Client) session(ctx context.Context, port Port) error {
	ctx, cancel := context.WithCancelCause(ctx)
	c.setPort(port)

	var wg sync.WaitGroup
	packets := make(chan dmm.Packet, 16)
	wg.Go(func() { cancel(c.readPackets(ctx, port, c.proto.NewDecoder(), packets)) })
	defer func() {
		_ = c.write(c.proto.Stop()) // best effort, the cable may be gone
		c.setPort(nil)
		_ = port.Close()
		cancel(nil)
		wg.Wait()
	}()

	state := Waiting
	c.emit(ctx, Event{State: state, Cable: port.Name(), Time: time.Now()})
	if err := c.write(c.proto.Start()); err != nil {
		return err
	}

	started := time.Now() // when the stream was last started
	asked := started      // when a polled meter was last asked
	answered := false     // whether a reading came since
	tick := time.NewTicker(silence / 4)
	defer tick.Stop()
	var poll <-chan time.Time
	if d := c.proto.PollInterval(); d > 0 {
		poll = time.Tick(d)
	}

	for {
		select {
		case <-ctx.Done():
			return context.Cause(ctx) //nolint:wrapcheck // the reader's error
		case p := <-packets:
			if p.Reading == nil && p.Err == nil {
				select {
				case c.replies <- p:
				default: // nobody waits for it
				}

				continue
			}

			state, answered = Connected, true
			c.emit(ctx, Event{State: state, Cable: port.Name(), Time: time.Now(), Err: p.Err, Reading: p.Reading, Raw: p.Raw})
		case <-poll:
			if !answered && time.Since(asked) < pollTimeout {
				continue
			}

			asked, answered = time.Now(), false
			if err := c.write(c.proto.Start()); err != nil {
				return err
			}
		case <-tick.C:
			// a long reply holds readings back, so any byte counts as a sign of life
			if time.Since(started) < silence || time.Since(time.Unix(0, c.heard.Load())) < silence {
				continue
			}

			started = time.Now()
			if state != Waiting {
				state = Waiting
				c.emit(ctx, Event{State: state, Cable: port.Name(), Time: started})
			}

			if poll != nil {
				continue // asked anyway
			}

			if err := c.write(c.proto.Start()); err != nil {
				return err
			}
		}
	}
}

// readPackets decodes the stream until a read fails.
func (c *Client) readPackets(ctx context.Context, r io.Reader, dec dmm.Decoder, out chan<- dmm.Packet) error {
	buf := make([]byte, 256)
	for {
		n, err := r.Read(buf)
		if err != nil {
			return err //nolint:wrapcheck // the port names itself
		}

		c.heard.Store(time.Now().UnixNano())
		dec.Feed(buf[:n])
		for p, ok := dec.Next(); ok; p, ok = dec.Next() {
			select {
			case out <- p:
			case <-ctx.Done():
				return nil
			}
		}
	}
}
