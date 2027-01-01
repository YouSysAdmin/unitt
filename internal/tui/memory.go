package tui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"unitt/internal/csvlog"
	"unitt/internal/dmm"
)

const (
	// readingsPage is how far pgup and pgdown go in the saved readings.
	readingsPage = 10
	// minWindowSamples is how far a recording can be zoomed in.
	minWindowSamples = 10
	// cursorSteps is how many key presses take the cursor across the window.
	cursorSteps = 50
)

// task is a running download. The download goroutine updates done, the view
// reads it with the next reading.
type task struct {
	name   string
	total  int
	done   atomic.Int64
	cancel context.CancelFunc
}

func (t *task) String() string {
	if t.total == 0 {
		return t.name
	}

	return fmt.Sprintf("%s %d of %d", t.name, t.done.Load(), t.total)
}

// entry is something to choose in the memory of the meter: a recording, or all the saved readings
// together. What was downloaded stays with it.
type entry struct {
	rec      dmm.Record
	isSaved  bool
	count    int
	loaded   bool
	samples  []dmm.Sample
	points   []sample
	readings []dmm.SavedReading

	cursor int // index into samples or readings
	zoom   int // the window is the whole recording halved this many times
	from   time.Time
}

// key tells whether an entry of a new list is the one already downloaded.
func (e *entry) key() string {
	return fmt.Sprint(e.isSaved, e.rec.Name, e.rec.Start.Unix(), e.count)
}

func (e *entry) title() string {
	if e.isSaved {
		return "Saved readings"
	}

	return e.rec.Name
}

// span is the time the samples cover, never 0.
func (e *entry) span() time.Duration {
	if len(e.points) == 0 {
		return time.Second
	}

	return max(e.points[len(e.points)-1].t.Sub(e.points[0].t), time.Second)
}

func (e *entry) window() time.Duration {
	return max(e.span()>>e.zoom, min(e.span(), minWindowSamples*e.rec.Interval))
}

// gap is the longest pause between samples that is not a break in the line.
func (e *entry) gap() time.Duration { return max(maxGap, e.rec.Interval*5/2) }

// moveTo puts the cursor on item i and scrolls the window to it.
func (e *entry) moveTo(i int) {
	if !e.loaded || e.count == 0 {
		return
	}

	e.cursor = max(min(i, max(len(e.points), len(e.readings))-1), 0)
	if len(e.points) == 0 {
		return
	}

	at, window := e.points[e.cursor].t, e.window()
	if at.Before(e.from) {
		e.from = at
	} else if at.After(e.from.Add(window)) {
		e.from = at.Add(-window)
	}

	if last := e.points[len(e.points)-1].t.Add(-window); e.from.After(last) {
		e.from = last
	}

	if first := e.points[0].t; e.from.Before(first) {
		e.from = first
	}
}

// moveBy moves the cursor by a fraction of the window, at least one item.
func (e *entry) moveBy(windows float64) {
	step := 1
	if len(e.points) > 0 {
		visible := float64(len(e.points)) * float64(e.window()) / float64(e.span())
		step = int(max(visible*max(windows, -windows), 1))
	} else if windows >= 1 || windows <= -1 {
		step = readingsPage
	}

	if windows < 0 {
		step = -step
	}

	e.moveTo(e.cursor + step)
}

func (e *entry) zoomBy(delta int) {
	if len(e.points) == 0 {
		return
	}

	next := max(e.zoom+delta, 0)
	before := e.window()
	e.zoom = next
	if delta > 0 && e.window() == before {
		e.zoom -= delta // already at the closest

		return
	}

	e.from = e.points[e.cursor].t.Add(-e.window() / 2)
	e.moveTo(e.cursor)
}

type (
	memoryMsg struct {
		entries []*entry
		err     error
	}
	loadedMsg struct {
		entry    *entry
		samples  []dmm.Sample
		readings []dmm.SavedReading
		err      error
	}
)

// memory is the state of the memory mode.
type memory struct {
	entries []*entry
	shown   *entry // what the screen shows, nil before the first download
}

// start makes name the running task. Its context ends when the user stops it.
func (m *Model) start(name string, total int) (context.Context, *task) {
	ctx, cancel := context.WithCancel(m.ctx)
	m.task = &task{name: name, total: total, cancel: cancel}

	return ctx, m.task
}

// endTask forgets the running task and reports err, if any.
func (m *Model) endTask(err error) {
	if m.task != nil {
		m.task.cancel()
		m.task = nil
	}

	switch {
	case errors.Is(err, context.Canceled):
		m.say("stopped")
	case err != nil:
		m.fail(err)
	default:
		m.say("")
	}
}

// hasMemory reports whether the meter stores recordings, so that there is a Rec
// mode.
func (m *Model) hasMemory() bool {
	_, ok := m.opts.Protocol.(dmm.Memory)

	return ok
}

// openMemory switches to the memory mode, "Rec" on the screen. With nothing to show yet it offers the
// list.
func (m *Model) openMemory() tea.Cmd {
	if !m.hasMemory() {
		m.say(m.opts.Protocol.Model() + " has no recordings to read")

		return nil
	}

	m.inMemory = true
	if m.memory.shown != nil {
		return nil
	}

	return m.choose()
}

// choose opens the list of entries, reading it from the meter when there is none.
func (m *Model) choose() tea.Cmd {
	if m.task != nil {
		return nil
	}

	if len(m.memory.entries) == 0 {
		return m.readMemory()
	}

	p := &popup{title: "Recordings in the meter", cursor: len(m.memory.entries) - 1}
	for i, e := range m.memory.entries {
		if e == m.memory.shown {
			p.cursor = i
		}

		p.items = append(p.items, menuItem{label: e.label(), pick: func(m *Model) tea.Cmd { return m.load(e) }})
	}

	m.popup = p

	return nil
}

// readMemory lists what the meter has stored.
func (m *Model) readMemory() tea.Cmd {
	mem, ok := m.opts.Protocol.(dmm.Memory)
	if !ok || m.task != nil {
		return nil
	}

	ctx, _ := m.start("Reading the list", 0)

	return func() tea.Msg {
		records, err := mem.Records(ctx, m.client.Ask)
		if err != nil {
			return memoryMsg{err: err}
		}

		saved, err := mem.SavedCount(ctx, m.client.Ask)
		entries := make([]*entry, 0, len(records)+1)
		for _, r := range records {
			entries = append(entries, &entry{rec: r, count: r.Samples})
		}

		if saved > 0 {
			entries = append(entries, &entry{isSaved: true, count: saved})
		}

		return memoryMsg{entries: entries, err: err}
	}
}

// showMemory takes a new list and opens it. Entries downloaded before keep their
// data.
func (m *Model) showMemory(msg memoryMsg) {
	m.endTask(msg.err)
	if msg.err != nil {
		return
	}

	for i, e := range msg.entries {
		j := slices.IndexFunc(m.memory.entries, func(o *entry) bool { return o.key() == e.key() })
		if j < 0 {
			continue
		}

		// the meter renumbers recordings when one is deleted
		kept := m.memory.entries[j]
		kept.rec.Index = e.rec.Index
		msg.entries[i] = kept
	}

	m.memory.entries = msg.entries
	switch {
	case len(msg.entries) == 0:
		m.say("the meter has no recordings")
	case m.inMemory:
		m.choose()
	}
}

// load shows an entry, downloading it first if needed.
func (m *Model) load(e *entry) tea.Cmd {
	if e.loaded {
		m.memory.shown = e

		return nil
	}

	mem, ok := m.opts.Protocol.(dmm.Memory)
	if m.task != nil || !ok {
		return nil
	}

	ctx, t := m.start("Downloading "+e.title(), e.count)
	rec, isSaved := e.rec, e.isSaved
	progress := func(done int) { t.done.Store(int64(done)) }

	return func() tea.Msg {
		msg := loadedMsg{entry: e}
		if isSaved {
			msg.readings, msg.err = mem.Saved(ctx, m.client.Ask, progress)
		} else {
			msg.samples, msg.err = mem.Samples(ctx, m.client.Ask, rec, progress)
		}

		return msg
	}
}

func (m *Model) finishLoad(msg loadedMsg) {
	m.endTask(msg.err)
	if msg.err != nil {
		return
	}

	e := msg.entry
	e.samples, e.readings, e.loaded = msg.samples, msg.readings, true
	e.points = make([]sample, len(e.samples))
	for i, s := range e.samples {
		e.points[i] = sample{t: s.Time, v: s.Value.Base(), ok: s.Value.Valid()}
	}

	e.moveTo(0)
	m.memory.shown = e
}

// save writes the shown entry to a CSV file.
func (m *Model) save() {
	e := m.memory.shown
	var path string
	var err error
	if e.isSaved {
		path, err = csvlog.WriteSaved(m.opts.LogDir, m.opts.Protocol.Model(), e.readings)
	} else {
		path, err = csvlog.WriteRecord(m.opts.LogDir, m.opts.Protocol.Model(), e.rec, e.samples)
	}

	var exists *fs.PathError
	switch {
	case errors.Is(err, fs.ErrExist) && errors.As(err, &exists):
		m.say("already saved: " + filepath.Base(exists.Path))
	case err != nil:
		m.fail(err)
	default:
		m.say("saved " + path)
	}
}

// memoryKey handles the keys of the memory mode.
func (m *Model) memoryKey(key string) tea.Cmd {
	switch key {
	case "tab", "d":
		m.inMemory = false

		return nil
	case "esc":
		if m.task == nil {
			m.inMemory = false
		}

		return nil
	case "enter":
		return m.choose()
	case "u":
		return m.readMemory()
	}

	e := m.memory.shown
	if e == nil {
		return nil
	}

	switch key {
	case "s":
		m.save()
	case "up":
		if e.isSaved {
			e.moveTo(e.cursor - 1)
		}
	case "down":
		if e.isSaved {
			e.moveTo(e.cursor + 1)
		}
	case "left":
		e.moveBy(-1.0 / cursorSteps)
	case "right":
		e.moveBy(1.0 / cursorSteps)
	case "pgup":
		e.moveBy(-1)
	case "pgdown":
		e.moveBy(1)
	case "home":
		e.moveTo(0)
	case "end":
		e.moveTo(e.count)
	case "+", "=":
		e.zoomBy(1)
	case "-":
		e.zoomBy(-1)
	}

	return nil
}

// viewMemory draws the memory mode in at most height lines, laid out as the live
// one.
func (m *Model) viewMemory(height int) []string {
	th := m.opts.Theme
	e := m.memory.shown
	switch {
	case e == nil && m.task != nil:
		return nil
	case e == nil:
		return []string{indent + fg(th.Normal).Render("Press enter to choose a recording, u to read the list again.")}
	case e.isSaved:
		return m.viewSaved(e, height)
	case len(e.points) == 0:
		return []string{indent + fg(th.Normal).Render(e.title()+" is empty. Press enter to choose another recording.")}
	}

	at := e.samples[e.cursor]
	unit := at.Value.Unit
	lo, hi, _ := visibleRange(e.points, e.from, e.from.Add(e.window()))
	part := func(label, value string) string { return fg(th.Muted).Render(label+" ") + fg(th.Normal).Render(value) }
	lines := []string{
		indent + fg(th.Accent).Bold(true).Render(e.title()) + "  " + fg(th.Muted).Render(fmt.Sprintf("%s, %s, every %s",
			e.rec.Start.Format(time.DateTime), clock(e.rec.Duration), e.rec.Interval)),
		"",
	}
	lines = append(lines, m.viewValue(&dmm.Reading{Main: at.Value})...)
	lines = append(lines, "",
		indent+strings.Join([]string{
			part("At", at.Time.Format(time.DateTime)), part("Sample", fmt.Sprintf("%d of %d", e.cursor+1, len(e.samples))),
			part("In view min", unit.FormatBase(lo)), part("max", unit.FormatBase(hi)),
		}, "   "),
		indent+strings.Join([]string{
			fg(th.Muted).Render("Recording"), part("min", unit.FormatBase(e.rec.Min.Base())),
			part("avg", unit.FormatBase(e.rec.Avg.Base())), part("max", unit.FormatBase(e.rec.Max.Base())),
		}, "   "), "")

	g := graph{
		points: e.points, from: e.from, window: e.window(), gap: e.gap(), unit: unit, decimals: at.Value.Decimals,
		cursor: at.Time, left: graphTime(e.from, e.span()), right: graphTime(e.from.Add(e.window()), e.span()),
	}

	return append(lines, m.viewGraph(g, height-len(lines))...)
}

// graphTime labels an end of the time axis, with the date for long recordings.
func graphTime(t time.Time, span time.Duration) string {
	if span >= 12*time.Hour {
		return t.Format("2006-01-02 15:04")
	}

	return t.Format(time.TimeOnly)
}

// label describes the entry in the list.
func (e *entry) label() string {
	text := fmt.Sprintf("%-14s %d readings", e.title(), e.count)
	if !e.isSaved {
		text = fmt.Sprintf("%-10s %s  %-8s %7s %6d pts",
			e.title(), e.rec.Start.Format(time.DateTime), e.rec.Avg.Unit, clock(e.rec.Duration), e.count)
	}

	if e.loaded {
		text += " ✓"
	}

	return text
}

// viewSaved draws the saved reading under the cursor and a list of them in place
// of the graph.
func (m *Model) viewSaved(e *entry, height int) []string {
	th := m.opts.Theme
	if len(e.readings) == 0 {
		return nil
	}

	r := e.readings[e.cursor]
	lines := []string{m.viewMode(r.Reading), ""}
	lines = append(lines, m.viewValue(r.Reading)...)
	lines = append(lines, "")
	if aux := m.viewAux(r.Reading); aux != "" {
		lines = append(lines, aux)
	}

	lines = append(lines, indent+fg(th.Muted).Render(fmt.Sprintf("Saved %s   reading %d of %d",
		r.Time.Format(time.DateTime), e.cursor+1, len(e.readings))), "")

	return append(lines, m.viewReadings(e, height-len(lines))...)
}

// viewReadings lists the saved readings around the cursor.
func (m *Model) viewReadings(e *entry, height int) []string {
	th := m.opts.Theme
	visible := max(min(len(e.readings), height), 0)
	first := max(min(e.cursor-visible/2, len(e.readings)-visible), 0)
	lines := make([]string, 0, visible)
	for i := first; i < first+visible; i++ {
		r := e.readings[i]
		color, mark := th.Normal, "  "
		if i == e.cursor {
			color, mark = th.Warn, "┃ "
		}

		lines = append(lines, indent+fg(color).Render(fmt.Sprintf("%s%4d  %s  %-18s %s",
			mark, i+1, r.Time.Format(time.DateTime), r.Reading.Mode, r.Reading.Main)))
	}

	return lines
}
