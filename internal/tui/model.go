// Package tui is the terminal interface of the multimeter.
package tui

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"runtime"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"unitt/internal/csvlog"
	"unitt/internal/dmm"
	"unitt/internal/keymap"
	"unitt/internal/meter"
	"unitt/internal/theme"
)

// Options configure the interface.
type Options struct {
	Protocol    dmm.Protocol
	Theme       theme.Theme
	LogDir      string
	LogInterval time.Duration
}

// client is the part of meter.Client the interface uses.
type client interface {
	Events() <-chan meter.Event
	Do(ctx context.Context, command []byte) error
	Ask(ctx context.Context, command []byte, match func(raw []byte) bool) ([]byte, error)
}

// stats summarizes the readings since the last reset, in the unprefixed unit.
type stats struct {
	since    time.Time
	min, max float64
	sum      float64
	count    int
}

func (s *stats) add(t time.Time, v float64) {
	if s.count == 0 {
		*s = stats{since: t, min: v, max: v}
	}

	s.min, s.max = min(s.min, v), max(s.max, v)
	s.sum += v
	s.count++
}

// Model is the bubbletea model.
type Model struct {
	ctx    context.Context //nolint:containedctx // commands run under the program's context
	client client
	opts   Options

	width, height int
	state         meter.State
	cable         string
	connErr       error
	last          *dmm.Reading
	lastAt        time.Time

	series  string // what the history was measured with
	history []sample
	stats   stats
	window  int // index into windows

	limits  *limits // nil when nothing is compared
	verdict verdict // on the last reading
	failing bool    // the last reading with a verdict failed
	fails   int     // how often readings began to fail

	log      *csvlog.Log
	end      time.Time // right edge of the scrolled live graph, zero follows the readings
	inMemory bool      // the memory mode is shown instead of the live one
	memory   memory
	task     *task // a running download
	popup    *popup
	form     *limitForm
	message  string
	failed   bool // message is an error
}

type (
	eventMsg  meter.Event
	closedMsg struct{}
	doneMsg   struct {
		name string
		err  error
	}
)

// New returns the model. Commands to the meter run under ctx.
func New(ctx context.Context, c client, opts Options) *Model {
	return &Model{ctx: ctx, client: c, opts: opts, window: 1}
}

// Init starts listening to the meter.
func (m *Model) Init() tea.Cmd { return m.listen }

// Close ends a running log.
func (m *Model) Close() error {
	if m.log == nil {
		return nil
	}

	err := m.log.Close()
	m.log = nil

	return err //nolint:wrapcheck // csvlog names the problem
}

func (m *Model) listen() tea.Msg {
	e, ok := <-m.client.Events()
	if !ok {
		return closedMsg{}
	}

	return eventMsg(e)
}

// Update handles a message.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case eventMsg:
		m.handleEvent(meter.Event(msg))

		return m, m.listen
	case doneMsg:
		m.message, m.failed = "", msg.err != nil
		if msg.err != nil {
			m.message = msg.name + ": " + msg.err.Error()
		}
	case memoryMsg:
		m.showMemory(msg)
	case loadedMsg:
		m.finishLoad(msg)
	case tea.KeyMsg:
		cmd := m.handleKey(keymap.LatinKey(msg.String()))

		return m, cmd
	}

	return m, nil
}

func (m *Model) handleEvent(e meter.Event) {
	m.state, m.cable, m.connErr = e.State, e.Cable, e.Err
	if e.Reading == nil {
		return
	}

	m.last, m.lastAt = e.Reading, e.Time
	m.record(e.Time, e.Reading)
	if m.log == nil {
		return
	}

	compared := csvlog.Comparison{Verdict: string(m.verdict)}
	if m.limits != nil {
		compared.Limits = limitNames[m.limits.kind] + " " + m.limits.String()
	}

	if err := m.log.Add(e.Time, e.Reading, compared); err != nil {
		m.fail(err)
		_ = m.Close() // the write error is already shown
	}
}

// record adds a reading to the graph and the statistics. They start over when
// the meter begins to measure something else.
func (m *Model) record(t time.Time, r *dmm.Reading) {
	if r.Series != m.series && !r.Main.Blank() {
		m.series = r.Series
		m.reset()
	}

	if r.Hold {
		return
	}

	m.compareReading(r)

	s := sample{t: t, v: r.Main.Base(), ok: r.Main.Valid()}
	m.history = append(m.history, s)
	for len(m.history) > 0 && t.Sub(m.history[0].t) > maxHistory {
		m.history = m.history[1:]
	}

	if s.ok {
		m.stats.add(t, s.v)
	}
}

func (m *Model) reset() {
	m.history = nil
	m.stats = stats{}
	m.resetVerdict()
	m.end = time.Time{}
}

func (m *Model) fail(err error) { m.message, m.failed = err.Error(), true }

func (m *Model) say(text string) { m.message, m.failed = text, false }

func (m *Model) handleKey(key string) tea.Cmd {
	if key == "ctrl+c" {
		return tea.Quit
	}

	if m.form != nil {
		if l, done := m.form.handleKey(key); done {
			m.form = nil
			if l != nil {
				m.setLimits(l)
			}
		}

		return nil
	}

	if m.popup != nil {
		picked, closed := m.popup.handleKey(key)
		if closed {
			m.popup = nil
		}

		if picked != nil && picked.pick != nil {
			return picked.pick(m)
		}

		return nil
	}

	switch key {
	case "q":
		return tea.Quit
	case "?":
		m.openHelp()
	case "t":
		m.openThemes()
	case "esc":
		if m.task != nil {
			m.task.cancel()
		}

		if !m.inMemory {
			m.end = time.Time{}
		}
	}

	if m.inMemory {
		return m.memoryKey(key)
	}

	switch key {
	case "tab", "d":
		return m.openMemory()
	case "c":
		m.reset()
	case "p":
		m.openLimits()
	case "l":
		m.toggleLog()
	default:
		m.graphKey(key)

		return m.meterKey(key)
	}

	return nil
}

// graphKey handles the keys that scroll and scale the live graph.
func (m *Model) graphKey(key string) {
	switch key {
	case "+", "=":
		m.window = max(m.window-1, 0)
		m.scroll(0)
	case "-":
		m.window = min(m.window+1, len(windows)-1)
		m.scroll(0)
	case "left":
		m.scroll(-0.1)
	case "right":
		m.scroll(0.1)
	case "pgup":
		m.scroll(-1)
	case "pgdown":
		m.scroll(1)
	case "home":
		m.scroll(-float64(maxHistory / windows[m.window]))
	case "end":
		m.end = time.Time{}
	}
}

// scroll moves the live graph by a number of windows. At the newest reading it
// follows the readings again.
func (m *Model) scroll(by float64) {
	if len(m.history) == 0 {
		return
	}

	window := windows[m.window]
	end := m.end
	if end.IsZero() {
		if by >= 0 {
			return
		}

		end = m.lastAt
	}

	end = end.Add(time.Duration(by * float64(window)))
	if first := m.history[0].t.Add(window); end.Before(first) {
		end = first
	}

	if !end.Before(m.lastAt) {
		end = time.Time{}
	}

	m.end = end
}

// meterKey handles the keys that control the meter.
func (m *Model) meterKey(key string) tea.Cmd {
	if m.last == nil || m.state != meter.Connected {
		return nil
	}

	c := m.opts.Protocol.Controls(m.last)
	switch key {
	case "m":
		return m.openOptions("Mode", c.Modes)
	case "r":
		return m.openOptions("Range", c.Ranges)
	case "a":
		return m.control("Auto range", c.AutoRange)
	case "h":
		return m.control("Hold", c.Hold)
	case "x":
		return m.control("Min/max", c.MinMax)
	case "e":
		return m.control("Relative", c.Relative)
	case "E":
		return m.control("Relative off", c.RelativeOff)
	}

	return nil
}

// control sends a command, or says that the meter has none for it.
func (m *Model) control(name string, command []byte) tea.Cmd {
	if command == nil {
		m.say(name + " is not available in " + m.last.Mode)

		return nil
	}

	return m.do(name, command)
}

func (m *Model) do(name string, command []byte) tea.Cmd {
	return func() tea.Msg { return doneMsg{name: name, err: m.client.Do(m.ctx, command)} }
}

func (m *Model) toggleLog() {
	if m.log != nil {
		path := m.log.Path()
		if err := m.Close(); err != nil {
			m.fail(err)

			return
		}

		m.say("saved " + path)

		return
	}

	log, err := csvlog.Create(m.opts.LogDir, m.opts.Protocol.Model(), m.opts.LogInterval, time.Now())
	if err != nil {
		m.fail(err)

		return
	}

	m.log = log
	m.say("writing to " + filepath.Base(log.Path()))
}

// openOptions shows a menu of commands.
func (m *Model) openOptions(title string, options []dmm.Option) tea.Cmd {
	if len(options) == 0 {
		return m.control(title, nil)
	}

	p := &popup{title: title}
	for i, o := range options {
		if o.Current {
			p.cursor = i
		}

		p.items = append(p.items, menuItem{label: o.Name, pick: func(m *Model) tea.Cmd { return m.do(o.Name, o.Command) }})
	}

	m.popup = p

	return nil
}

func (m *Model) openThemes() {
	p := &popup{title: "Theme"}
	for i, name := range theme.Names() {
		if name == m.opts.Theme.Name {
			p.cursor = i
		}

		p.items = append(p.items, menuItem{label: name, pick: func(m *Model) tea.Cmd {
			th, err := theme.Load(name)
			if err != nil {
				m.fail(err)

				return nil
			}

			m.opts.Theme = th

			return nil
		}})
	}

	m.popup = p
}

func (m *Model) openHelp() {
	p := &popup{title: "Help"}
	for _, line := range []string{
		"tab    switch between live and rec, the recordings in the meter",
		"t      theme",
		"q      quit",
		"",
		"Live",
		"m r a  mode at this dial position, range, auto range",
		"h x    hold, min/max on the meter",
		"e E    relative, on the UT181A again for a new reference, E ends it",
		"p      COMP, pass or fail by limits set here and not on the meter",
		"l      start or stop writing readings to a CSV file",
		"c      clear the graph and the statistics",
		"+ -    time scale",
		"← →    scroll the graph, pgup pgdn by a window, end for now",
		"",
		"Rec",
		"enter  choose a recording",
		"← →    move the cursor, pgup pgdn by a window, home end",
		"+ -    zoom",
		"s      save to a CSV file",
		"u      read the list again",
		"esc    stop a download, back to live",
	} {
		p.items = append(p.items, menuItem{label: line})
	}

	m.popup = p
}

// connectionHint explains what to do about the current connection state.
func (m *Model) connectionHint() []string {
	switch {
	case m.state == meter.Waiting:
		return []string{"The cable is open, the meter is silent.", m.opts.Protocol.SilentHint()}
	case errors.Is(m.connErr, fs.ErrPermission):
		return []string{"No access to the cable.", permissionHint(runtime.GOOS)}
	case m.connErr != nil:
		return []string{m.connErr.Error(), "Plug in the USB cable. The program keeps looking for it."}
	}

	return []string{"Connecting..."}
}

// permissionHint says how to get access to the cable.
func permissionHint(system string) string {
	if system == "darwin" {
		return "Allow your terminal in System Settings > Privacy & Security > Input Monitoring, then restart it."
	}

	return "Install udev/70-unitt.rules (see README), then replug the cable."
}
