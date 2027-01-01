package meter

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"unitt/internal/dmm"
	"unitt/internal/ut181a"
	"unitt/internal/ut61plus"
)

// next returns the first measurement that satisfies want.
func next(t *testing.T, c *Client, want func(*dmm.Reading) bool) *dmm.Reading {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case e, ok := <-c.Events():
			require.True(t, ok, "events closed")
			if e.Reading != nil && want(e.Reading) {
				return e.Reading
			}
		case <-timeout:
			require.Fail(t, "no such measurement")
		}
	}
}

func TestClientWithSim(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	c := New(ut181a.Protocol{}, func() (Port, error) { return ut181a.NewSim(), nil })
	done := make(chan struct{})
	go func() { defer close(done); c.Run(ctx) }()

	m := next(t, c, func(*dmm.Reading) bool { return true })
	assert.Equal(t, "V DC", m.Mode)
	controls := ut181a.Protocol{}.Controls(m)

	require.NoError(t, c.Do(ctx, controls.Hold))
	next(t, c, func(m *dmm.Reading) bool { return m.Hold })
	require.NoError(t, c.Do(ctx, controls.Ranges[1].Command))
	m = next(t, c, func(m *dmm.Reading) bool { return !m.Auto })
	assert.Equal(t, "6 V", m.Range)
	assert.True(t, m.Main.Overload())
	require.NoError(t, c.Do(ctx, controls.MinMax))
	m = next(t, c, func(m *dmm.Reading) bool { return m.MinMax })
	assert.Len(t, m.Aux, 3)
	require.NoError(t, c.Do(ctx, controls.AutoRange))
	require.NoError(t, c.Do(ctx, controls.Relative))
	m = next(t, c, func(m *dmm.Reading) bool { return m.Mode == "V DC REL" })
	// again takes a new reference, off ends it
	controls = ut181a.Protocol{}.Controls(m)
	require.NoError(t, c.Do(ctx, controls.Relative))
	updated := next(t, c, func(n *dmm.Reading) bool { return n.Series != m.Series })
	assert.Equal(t, "V DC REL", updated.Mode)
	require.NoError(t, c.Do(ctx, controls.RelativeOff))
	next(t, c, func(m *dmm.Reading) bool { return m.Mode == "V DC" })

	// a command the meter does not know
	require.ErrorIs(t, c.Do(ctx, []byte{0xAB, 0xCD, 0x03, 0x00, 0x7F, 0x82, 0x00}), dmm.ErrRejected)

	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		require.Fail(t, "Run did not stop")
	}

	require.ErrorIs(t, c.Do(t.Context(), controls.Hold), ErrNotConnected)
}

func TestClientReconnects(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first := ut181a.NewSim()
	opened := 0
	c := New(ut181a.Protocol{}, func() (Port, error) {
		opened++
		switch opened {
		case 1:
			return first, nil
		case 2:
			return nil, errors.New("unplugged")
		}

		return ut181a.NewSim(), nil
	})
	go c.Run(ctx)

	next(t, c, func(*dmm.Reading) bool { return true })
	require.NoError(t, first.Close())
	assert.Eventually(t, func() bool { return (<-c.Events()).State == Disconnected }, 5*time.Second, time.Millisecond)
	next(t, c, func(*dmm.Reading) bool { return true })
}

// polled is a meter that sends one byte for each byte it gets.
type polled struct {
	ut181a.Protocol

	buf []byte
}

func (*polled) Start() []byte               { return []byte{'?'} }
func (*polled) Stop() []byte                { return nil }
func (*polled) PollInterval() time.Duration { return 10 * time.Millisecond }
func (p *polled) NewDecoder() dmm.Decoder   { return p }
func (p *polled) Feed(b []byte)             { p.buf = append(p.buf, b...) }
func (p *polled) Next() (dmm.Packet, bool) {
	if len(p.buf) == 0 {
		return dmm.Packet{}, false
	}

	p.buf = p.buf[1:]

	return dmm.Packet{Reading: &dmm.Reading{Mode: "polled"}}, true
}

// echo is a cable that returns what was written.
type echo struct{ ch chan byte }

func (echo) Name() string { return "echo" }
func (e echo) Close() error {
	close(e.ch)

	return nil
}

func (e echo) Write(b []byte) (int, error) {
	for _, c := range b {
		e.ch <- c
	}

	return len(b), nil
}

func (e echo) Read(b []byte) (int, error) {
	c, ok := <-e.ch
	if !ok {
		return 0, errors.New("closed")
	}

	b[0] = c

	return 1, nil
}

func TestClientPolls(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := New(&polled{}, func() (Port, error) { return echo{ch: make(chan byte, 64)}, nil })
	go c.Run(ctx)
	for range 5 {
		next(t, c, func(m *dmm.Reading) bool { return m.Mode == "polled" })
	}
}

func TestClientWithPolledSim(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := New(ut61plus.UT61E, func() (Port, error) { return ut61plus.UT61E.NewSim(), nil })
	go c.Run(ctx)

	first := next(t, c, func(*dmm.Reading) bool { return true })
	assert.Equal(t, "V DC", first.Mode)
	controls := ut61plus.UT61E.Controls(first)
	require.NoError(t, c.Do(ctx, controls.MinMax))
	m := next(t, c, func(m *dmm.Reading) bool { return m.MinMax })
	assert.Equal(t, "V DC MAX", m.Mode)
	require.NoError(t, c.Do(ctx, ut61plus.UT61E.Controls(m).MinMax))
	m = next(t, c, func(m *dmm.Reading) bool { return m.Mode == "V DC MIN" })
	require.NoError(t, c.Do(ctx, ut61plus.UT61E.Controls(m).MinMax))
	m = next(t, c, func(m *dmm.Reading) bool { return !m.MinMax })
	assert.False(t, m.Auto)
	require.NoError(t, c.Do(ctx, controls.Modes[0].Command))
	m = next(t, c, func(m *dmm.Reading) bool { return m.Main.Valid() && len(m.Aux) == 1 })
	assert.Equal(t, "V AC+DC", m.Mode)
}

// mute is a meter that never answers. It counts the requests.
type mute struct {
	requests chan time.Time
	closed   chan struct{}
}

func (m *mute) Name() string                { return "mute" }
func (m *mute) Read([]byte) (int, error)    { <-m.closed; return 0, io.EOF }
func (m *mute) Write(b []byte) (int, error) { m.requests <- time.Now(); return len(b), nil }
func (m *mute) Close() error                { close(m.closed); return nil }

// A slow meter must not be flooded with requests it cannot keep up with.
func TestClientWaitsForAnswer(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	port := &mute{requests: make(chan time.Time, 64), closed: make(chan struct{})}
	c := New(ut61plus.UT61E, func() (Port, error) { return port, nil })
	go c.Run(ctx)

	first := <-port.requests
	assert.GreaterOrEqual(t, (<-port.requests).Sub(first), pollTimeout-50*time.Millisecond)
}
