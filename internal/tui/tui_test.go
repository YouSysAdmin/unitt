package tui

import (
	"bytes"
	"context"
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
	"unitt/internal/theme"
	"unitt/internal/ut181a"
)

// fakeProtocol is a meter without relative and min/max modes.
type fakeProtocol struct{ dmm.Protocol }

func (fakeProtocol) Model() string      { return "UT0" }
func (fakeProtocol) SilentHint() string { return "wake it up" }
func (fakeProtocol) Controls(*dmm.Reading) dmm.Controls {
	return dmm.Controls{
		Hold:      []byte("hold"),
		AutoRange: []byte("auto"),
		Ranges:    []dmm.Option{{Name: "Auto", Command: []byte("auto")}, {Name: "6 V", Command: []byte("r2")}},
	}
}

type fakeClient struct{ sent [][]byte }

func (f *fakeClient) Events() <-chan meter.Event { return nil }
func (f *fakeClient) Do(_ context.Context, c []byte) error {
	f.sent = append(f.sent, c)

	return nil
}

func (f *fakeClient) Ask(context.Context, []byte, func([]byte) bool) ([]byte, error) {
	return nil, meter.ErrNoReply
}

func newModel(t *testing.T) (*Model, *fakeClient) {
	t.Helper()
	th, err := theme.Load(theme.Default)
	require.NoError(t, err)
	c := &fakeClient{}
	m := New(t.Context(), c, Options{Protocol: fakeProtocol{}, Theme: th, LogDir: t.TempDir()})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	return m, c
}

func reading(mode string, v float64, unit dmm.Unit) *dmm.Reading {
	return &dmm.Reading{Mode: mode, Series: mode, Range: "6 V", Auto: true, Main: dmm.Value{Num: v, Decimals: 3, Unit: unit}}
}

func feed(m *Model, at time.Time, r *dmm.Reading) {
	m.Update(eventMsg{State: meter.Connected, Cable: "test", Time: at, Reading: r})
}

func press(m *Model, keys string) {
	for _, r := range keys {
		if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}); cmd != nil {
			if msg, ok := cmd().(doneMsg); ok {
				m.Update(msg)
			}
		}
	}
}

func TestEveryThemeIsComplete(t *testing.T) {
	require.NotEmpty(t, theme.Names())
	for _, name := range theme.Names() {
		th, err := theme.Load(name)
		require.NoError(t, err)
		for _, c := range []lipgloss.Color{th.Accent, th.Border, th.Normal, th.Muted, th.SelectedFg, th.SelectedBg, th.Good, th.Warn, th.Bad} {
			assert.NotEmpty(t, c, name)
		}
	}
}

func TestViewFitsAnySize(t *testing.T) {
	m, _ := newModel(t)
	now := time.Now()
	check := func() {
		for _, size := range [][2]int{{100, 30}, {60, 18}, {40, 12}, {20, 6}, {200, 60}, {5, 3}} {
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			for _, open := range []func(){func() { m.popup = nil }, m.openHelp, func() { m.popup, m.inMemory = nil, true }} {
				m.inMemory = false
				open()
				lines := strings.Split(m.View(), "\n")
				assert.Len(t, lines, size[1], "%v", size)
				for _, l := range lines {
					assert.LessOrEqual(t, lipgloss.Width(l), size[0], "%v", size)
				}
			}
		}
	}

	check()
	for i := range 50 {
		feed(m, now.Add(time.Duration(i)*time.Second), reading("V DC", float64(i%7), dmm.Unit{Base: "V", Coupling: "DC"}))
	}
	check()
}

func TestStatsSurviveRangeChangeNotModeChange(t *testing.T) {
	m, _ := newModel(t)
	now := time.Now()
	feed(m, now, reading("Resistance", 500, dmm.Unit{Base: "Ω"}))
	feed(m, now.Add(time.Second), reading("Resistance", 4.7, dmm.Unit{Prefix: "k", Base: "Ω"}))
	assert.Equal(t, 2, m.stats.count)
	assert.InDelta(t, 4700, m.stats.max, 1e-6)

	blank := reading("V DC", 0, dmm.Unit{Base: "V"})
	blank.Main.Status = dmm.StatusBlank
	feed(m, now.Add(2*time.Second), blank)
	assert.Equal(t, 2, m.stats.count)
	feed(m, now.Add(3*time.Second), reading("V DC", 1, dmm.Unit{Base: "V"}))
	assert.Equal(t, 1, m.stats.count)
}

func TestKeysSendCommands(t *testing.T) {
	m, c := newModel(t)
	press(m, "h") // not connected yet
	assert.Empty(t, c.sent)

	feed(m, time.Now(), reading("V DC", 1, dmm.Unit{Base: "V", Coupling: "DC"}))
	press(m, "hear2")
	assert.Equal(t, "hold auto r2", string(bytes.Join(c.sent, []byte(" "))))
	assert.Contains(t, m.View(), "UT0")

	press(m, "e")
	assert.Contains(t, m.message, "not available")
	press(m, "р") // h on a Cyrillic layout
	assert.Equal(t, "hold", string(c.sent[len(c.sent)-1]))
}

func TestLogKey(t *testing.T) {
	m, _ := newModel(t)
	press(m, "l")
	require.NotNil(t, m.log)
	path := m.log.Path()
	feed(m, time.Now(), reading("V DC", 1.5, dmm.Unit{Base: "V", Coupling: "DC"}))
	press(m, "l")
	assert.Nil(t, m.log)
	data, err := os.ReadFile(path) //nolint:gosec // the log just written
	require.NoError(t, err)
	assert.Contains(t, string(data), "V DC,6 V,false,1.500")
}

func TestPlot(t *testing.T) {
	now := time.Now()
	rows := plot([]sample{{now, 0, true}, {now.Add(time.Second), 1, true}}, now, time.Second, maxGap, 0, 1, 2, 1)
	assert.Equal(t, []string{"⡠⠊"}, rows)
}

// A meter without recordings has no Rec mode.
func TestNoRecWithoutMemory(t *testing.T) {
	m, _ := newModel(t)
	assert.NotContains(t, m.View(), "Rec")
	assert.NotContains(t, m.View(), "[tab]")
	keys(m, "tab")
	assert.False(t, m.inMemory)
	assert.Contains(t, m.View(), "UT0 has no recordings to read")

	m.opts.Protocol = ut181a.Protocol{}
	assert.Contains(t, m.View(), "Rec")
	assert.Contains(t, m.View(), "[tab]")
}

// Neither the unit nor the sign moves the digits.
func TestDigitsDoNotMove(t *testing.T) {
	m, _ := newModel(t)
	for _, unit := range []dmm.Unit{
		{}, {Base: "V", Coupling: "DC"}, {Prefix: "m", Base: "V", Coupling: "AC+DC"}, {Prefix: "M", Base: "Ω"}, {Prefix: "M", Base: "Hz"},
		{Prefix: "µ", Base: "A", Coupling: "AC"}, {Prefix: "n", Base: "F"}, {Base: "dBm"}, {Base: "°C"}, {Base: "%"}, {Prefix: "n", Base: "S"},
		{Prefix: "m", Base: "s"}, {Prefix: "k", Base: "Ω"}, {Base: "dBV"}, {Base: "β"}, // the last has no large letters
	} {
		if unit.Base != "" && unit.Base != "β" {
			_, ok := unitText(unit.Prefix + unit.Base)
			assert.True(t, ok, unit)
		}

		for _, v := range []dmm.Value{{Num: 8}, {Num: -8}, {Status: dmm.StatusOver}, {Status: dmm.StatusUnder}} {
			v.Unit = unit
			rows := m.viewValue(&dmm.Reading{Main: v, Diode: unit.Prefix+unit.Base == "V"})
			require.Len(t, rows, digitRows)
			before, _, found := strings.Cut(ansi.Strip(rows[0]), "██████")
			require.True(t, found, rows[0])
			assert.Equal(t, 24, lipgloss.Width(before), "%v", unit)
			assert.Equal(t, v.Num < 0 || v.Status == dmm.StatusUnder, strings.HasPrefix(ansi.Cut(ansi.Strip(rows[2]), 18, 24), "████  "), "%v", v)
		}
	}
}

// The coupling stands exactly in the middle below the letters of the unit.
func TestCouplingIsCentered(t *testing.T) {
	for _, name := range []string{"V", "mV", "A", "mA", "µA"} {
		for _, coupling := range []string{"DC", "AC", "AC+DC"} {
			rows := unitColumn(dmm.Unit{Base: name, Coupling: coupling}, false)
			text := strings.TrimLeft(rows[digitRows-1], " ")
			left := len(rows[digitRows-1]) - len(text)
			assert.Equal(t, lipgloss.Width(rows[0]), 2*left+len(text), "%s %s", name, coupling)
		}
	}
}

// Wrong jacks replace the reading, and nothing is recorded of it.
func TestLeadError(t *testing.T) {
	m, _ := newModel(t)
	now := time.Now()
	unit := dmm.Unit{Prefix: "µ", Base: "A", Coupling: "DC"}
	feed(m, now, reading("µA DC", 5, unit))
	m.setLimits(&limits{kind: limitBelow, high: 1, unit: plainUnit(unit)})
	r := reading("µA DC", 0.1, unit)
	r.LeadError, r.Main.Status = true, dmm.StatusBlank
	feed(m, now.Add(time.Second), r)
	assert.Equal(t, 1, m.stats.count)
	assert.Equal(t, verdictNone, m.verdict)
	view := ansi.Strip(m.View())
	assert.Contains(t, view, "wrong jacks for µA DC")
	assert.NotContains(t, view, "FAIL")
	assert.Contains(t, strings.Join(m.viewValue(r), "\n"), ansi.Strip(bigText("LEAD")[0]))

	m.width, m.height = 60, 12
	assert.Contains(t, ansi.Strip(m.View()), "µA DC     LEAD ERROR")
	feed(m, now.Add(2*time.Second), reading("µA DC", 5, unit))
	assert.NotContains(t, ansi.Strip(m.View()), "LEAD")
}

// The largest readings of 60000 and 22000 counts leave the verdict its place.
func TestLongestReadingsFit(t *testing.T) {
	for _, text := range []string{"59.999", "600.00", "6000.0", "1000.0", "220.00", "2.2000"} {
		assert.LessOrEqual(t, len(indent)+unitWidth+1+signWidth+lipgloss.Width(bigText(text)[0])+4, verdictColumn, text)
	}
}
