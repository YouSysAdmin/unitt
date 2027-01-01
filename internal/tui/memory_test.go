package tui

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"unitt/internal/dmm"
	"unitt/internal/meter"
	"unitt/internal/ut181a"
)

// keys presses named keys and runs the commands they return.
func keys(m *Model, names ...string) {
	types := map[string]tea.KeyType{
		"tab": tea.KeyTab, "enter": tea.KeyEnter, "esc": tea.KeyEsc, "up": tea.KeyUp, "down": tea.KeyDown,
		"left": tea.KeyLeft, "right": tea.KeyRight, "home": tea.KeyHome, "end": tea.KeyEnd, "pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown,
	}
	for _, name := range names {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(name)}
		if typ, ok := types[name]; ok {
			msg = tea.KeyMsg{Type: typ}
		}

		if _, cmd := m.Update(msg); cmd != nil {
			m.Update(cmd())
		}
	}
}

// memoryModel is a model on the simulator.
func memoryModel(t *testing.T) *Model {
	t.Helper()
	m, _ := newModel(t)
	c := meter.New(ut181a.Protocol{}, func() (meter.Port, error) { return ut181a.NewSim(), nil })
	m.client, m.opts.Protocol = c, ut181a.Protocol{}
	go c.Run(t.Context())
	for e := range c.Events() {
		if e.Reading != nil {
			m.Update(eventMsg(e))

			break
		}
	}
	go func() {
		for range c.Events() { // drained on purpose
		}
	}()

	return m
}

func TestMemoryMode(t *testing.T) {
	m := memoryModel(t)
	keys(m, "tab")
	require.Len(t, m.memory.entries, 3)
	require.NotNil(t, m.popup, "the list opens on its own")
	assert.Contains(t, ansi.Strip(m.View()), "LONG")

	// closing the list leaves a hint, and nothing to save
	keys(m, "esc", "s")
	assert.True(t, m.inMemory)
	assert.Contains(t, ansi.Strip(m.View()), "Press enter to choose")

	// the saved readings are last
	keys(m, "enter", "3")
	require.Nil(t, m.popup)
	assert.Contains(t, ansi.Strip(m.View()), "reading 1 of 2")
	keys(m, "down")
	assert.Contains(t, ansi.Strip(m.View()), "reading 2 of 2")

	keys(m, "enter", "2")
	e := m.memory.shown
	require.Len(t, e.points, 600)
	view := ansi.Strip(m.View())
	assert.Contains(t, view, "Sample 1 of 600")
	assert.Contains(t, view, "██", "the value under the cursor is large")
	assert.Contains(t, view, "12:00:00──")

	keys(m, "s")
	assert.Contains(t, m.message, "saved ")
	data, err := os.ReadFile(strings.TrimPrefix(m.message, "saved "))
	require.NoError(t, err)
	assert.Equal(t, 601, strings.Count(string(data), "\n"))
	keys(m, "s")
	assert.Contains(t, m.message, "already saved")

	// a new list keeps the download, picking it again is instant
	keys(m, "u")
	require.NotNil(t, m.popup)
	assert.Equal(t, 1, m.popup.cursor)
	keys(m, "enter")
	assert.Same(t, e, m.memory.shown)

	// coming back shows the same recording without the list
	keys(m, "esc")
	assert.False(t, m.inMemory)
	keys(m, "tab")
	assert.Nil(t, m.popup)
	assert.Same(t, e, m.memory.shown)
}

func TestMemoryScrollAndZoom(t *testing.T) {
	m := memoryModel(t)
	keys(m, "tab", "2")
	e := m.memory.shown
	first, last := e.points[0].t, e.points[599].t
	assert.Equal(t, last.Sub(first), e.window())

	keys(m, "+", "+")
	assert.Equal(t, last.Sub(first)/4, e.window())
	inside := func() {
		t.Helper()
		at := e.points[e.cursor].t
		assert.False(t, at.Before(e.from) || at.After(e.from.Add(e.window())), "cursor out of view")
		assert.False(t, e.from.Before(first) || e.from.Add(e.window()).After(last), "window out of the recording")
		for l := range strings.Lines(m.View()) {
			assert.LessOrEqual(t, lipgloss.Width(strings.TrimSuffix(l, "\n")), 100)
		}
	}
	for _, k := range []string{"pgdown", "right", "end", "right", "left", "pgup", "-", "+", "home", "left", "end"} {
		keys(m, k)
		inside()
	}
	assert.Equal(t, 599, e.cursor)

	for range 20 {
		keys(m, "+")
	}
	assert.Equal(t, 10*time.Second, e.window())
	keys(m, "-")
	assert.Greater(t, e.window(), 10*time.Second)
}

func TestLiveScroll(t *testing.T) {
	m, _ := newModel(t)
	now := time.Now()
	for i := range 300 {
		feed(m, now.Add(time.Duration(i)*time.Second), reading("V DC", float64(i), dmm.Unit{Base: "V"}))
	}
	keys(m, "right")
	assert.True(t, m.end.IsZero())
	keys(m, "pgup")
	assert.Equal(t, now.Add(239*time.Second), m.end)
	assert.NotContains(t, ansi.Strip(m.View()), "─now")
	feed(m, now.Add(300*time.Second), reading("V DC", 300, dmm.Unit{Base: "V"}))
	assert.Equal(t, now.Add(239*time.Second), m.end, "a scrolled graph stays where it is")
	keys(m, "home")
	assert.Equal(t, now.Add(time.Minute), m.end)
	keys(m, "end")
	assert.True(t, m.end.IsZero())
	keys(m, "pgup", "pgdown")
	assert.True(t, m.end.IsZero())
}
