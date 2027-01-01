package tui

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"unitt/internal/dmm"
)

var voltDC = dmm.Unit{Base: "V", Coupling: "DC"}

func TestJudge(t *testing.T) {
	for _, c := range []struct {
		kind limitKind
		pass string // of 0.9 1.0 2.0 3.1 3.2 OL -OL
	}{
		{limitInside, ".PPP..."},
		{limitOutside, "P...P.."},
		{limitBelow, "PPP...."},
		{limitAbove, "..PPP.."},
	} {
		l := limits{kind: c.kind, low: 1, high: 3.1, unit: voltDC}
		var got strings.Builder
		for _, v := range []dmm.Value{
			{Num: 0.9}, {Num: 1}, {Num: 2}, {Num: float64(float32(3.1))}, {Num: 3.2},
			{Status: dmm.StatusOver}, {Status: dmm.StatusUnder},
		} {
			v.Unit, v.Decimals = voltDC, 4
			if l.judge(v) == verdictPass {
				got.WriteByte('P')
			} else {
				got.WriteByte('.')
			}
		}
		assert.Equal(t, c.pass, got.String(), limitNames[c.kind])
	}

	l := limits{kind: limitInside, low: 0.3, high: 0.3, unit: voltDC}
	millivolts := dmm.Unit{Prefix: "m", Base: "V", Coupling: "DC"}
	assert.Equal(t, verdictPass, l.judge(dmm.Value{Num: 300, Decimals: 1, Unit: millivolts}))
	assert.Equal(t, verdictNone, l.judge(dmm.Value{Num: 0.3, Decimals: 1, Unit: dmm.Unit{Base: "V", Coupling: "AC"}}))
	assert.Equal(t, verdictNone, l.judge(dmm.Value{Status: dmm.StatusBlank, Unit: voltDC}))
	assert.Equal(t, verdictNone, l.judge(dmm.Value{Num: math.NaN(), Unit: voltDC}))
}

func TestLimitForm(t *testing.T) {
	m, _ := newModel(t)
	press(m, "p")
	assert.Nil(t, m.popup, "no unit yet")

	now := time.Now()
	kohm := dmm.Unit{Prefix: "k", Base: "Ω"}
	feed(m, now, reading("Resistance", 4.7, kohm))
	press(m, "p1")
	require.NotNil(t, m.form)
	press(m, "5200") // plain ohms, though the display is in kΩ
	assert.Contains(t, m.View(), "5200▏Ω")
	keys(m, "enter")
	press(m, "q4,5M") // letters that are no prefix are ignored
	assert.Contains(t, m.View(), "4.5M▏Ω")
	keys(m, "enter")
	require.Nil(t, m.form)
	require.NotNil(t, m.limits)
	assert.InDelta(t, 5200, m.limits.low, 1e-6)
	assert.InDelta(t, 4.5e6, m.limits.high, 1e-3)
	assert.Equal(t, verdictFail, m.verdict)

	// the old numbers are there to edit
	press(m, "p1")
	assert.Equal(t, "5.2k", m.form.fields[0].text)
	keys(m, "enter", "ctrl+u")
	press(m, "4500")
	press(m, "m")
	keys(m, "backspace", "backspace", "backspace", "backspace")
	press(m, ".")
	press(m, "5k")
	keys(m, "enter")
	require.Nil(t, m.form)
	assert.InDelta(t, 4500, m.limits.low, 1e-6, "swapped")
	assert.InDelta(t, 5200, m.limits.high, 1e-6)
	assert.Equal(t, verdictPass, m.verdict)

	press(m, "p4")
	keys(m, "ctrl+u", "enter")
	assert.Equal(t, "Low: not a number", m.form.err)
	keys(m, "esc")
	assert.Equal(t, limitInside, m.limits.kind, "canceled")

	press(m, "p5")
	assert.Nil(t, m.limits)
}

func TestFailsAreCountedOnce(t *testing.T) {
	m, _ := newModel(t)
	m.limits = &limits{kind: limitBelow, high: 2, unit: voltDC}
	now := time.Now()
	for i, v := range []float64{1, 3, 3, 1, 3} {
		feed(m, now.Add(time.Duration(i)*time.Second), reading("V DC", v, voltDC))
	}
	blank := reading("V DC", 0, voltDC)
	blank.Main.Status = dmm.StatusBlank
	feed(m, now.Add(6*time.Second), blank)
	feed(m, now.Add(7*time.Second), reading("V DC", 3, voltDC))
	assert.Equal(t, 2, m.fails)
	press(m, "c")
	assert.Zero(t, m.fails)
	assert.NotNil(t, m.limits)
}

// The verdict stays in its column whatever the reading.
func TestVerdictDoesNotMove(t *testing.T) {
	m, _ := newModel(t)
	m.limits = &limits{kind: limitInside, low: 5000, high: 6000, unit: voltDC}
	for _, width := range []int{100, 80} {
		m.width = width
		columns := map[int]bool{}
		for _, v := range []dmm.Value{
			{Num: 0}, {Num: 1.111, Decimals: 3}, {Num: -1000.1, Decimals: 1}, {Num: -22.222, Decimals: 3}, {Status: dmm.StatusOver},
			{Num: -600, Decimals: 2, Unit: dmm.Unit{Prefix: "m", Base: "V", Coupling: "DC"}},
		} {
			if v.Unit.Base == "" {
				v.Unit = voltDC
			}

			r := reading("V DC", 0, voltDC)
			r.Main = v
			feed(m, time.Now(), r)
			rows := m.viewValue(r)
			bare := strings.Join(rows, "\n")
			require.True(t, m.addVerdict(rows))
			require.NotEqual(t, bare, strings.Join(rows, "\n"))
			for i, row := range rows {
				before := strings.Split(bare, "\n")[i]
				added := strings.TrimPrefix(row, before)
				if added != "" {
					blank := len(added) - len(strings.TrimLeft(added, " "))
					columns[lipgloss.Width(before)+blank] = true
				}
			}
		}
		assert.Len(t, columns, 1, "width %d: %v", width, columns)
	}
}

func TestLimitsFitAnySize(t *testing.T) {
	m, _ := newModel(t)
	feed(m, time.Now(), reading("V DC", 3, voltDC))
	m.setLimits(&limits{kind: limitOutside, low: 2, high: 4, unit: voltDC})
	for _, size := range [][2]int{{200, 60}, {100, 30}, {80, 24}, {60, 18}, {40, 12}, {20, 6}, {5, 3}} {
		m.width, m.height = size[0], size[1]
		for _, form := range []*limitForm{nil, newLimitForm(limitInside, voltDC, m.limits)} {
			m.form = form
			lines := strings.Split(m.View(), "\n")
			assert.Len(t, lines, size[1])
			for _, l := range lines {
				assert.LessOrEqual(t, lipgloss.Width(l), size[0])
			}
		}
	}

	m.form, m.width, m.height = nil, 60, 18
	assert.Contains(t, m.View(), "FAIL", "on the line below when there is no room beside")
	feed(m, time.Now(), reading("V AC", 3, dmm.Unit{Base: "V", Coupling: "AC"}))
	assert.Contains(t, m.View(), "Not compared")
}

func TestTypedNumbers(t *testing.T) {
	for text, v := range map[string]float64{
		"1": 1, "1k": 1e3, "-4.7k": -4.7e3, "2.2M": 2.2e6, "500m": 0.5, "22u": 22e-6, "0.1n": 1e-10, "0": 0,
	} {
		got, err := parseTyped(text)
		require.NoError(t, err, text)
		assert.InEpsilon(t, v+1, got+1, 1e-12, text)
		assert.Equal(t, text, typeable(got))
	}

	for _, text := range []string{"", "k", "1.2.3", "--1", "1kk"} {
		_, err := parseTyped(text)
		assert.Error(t, err, text)
	}
}
