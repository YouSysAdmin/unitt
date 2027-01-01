package tui

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"unitt/internal/dmm"
)

// limitKind says which readings pass.
type limitKind int

const (
	limitInside limitKind = iota
	limitOutside
	limitBelow
	limitAbove
)

// limitNames are the names the UT181A uses for its own COMP.
var limitNames = []string{"INNER", "OUTER", "<Value", ">Value"}

var limitHelp = []string{"pass from low to high", "pass below low or above high", "pass below the value", "pass above the value"}

func (k limitKind) hasLow() bool  { return k != limitBelow }
func (k limitKind) hasHigh() bool { return k != limitAbove }

// limits is the pass/fail comparison. It is done here and not by the meter, so
// that it works the same with every model. Numbers are in the unprefixed unit.
type limits struct {
	kind      limitKind
	low, high float64
	unit      dmm.Unit // without a prefix
}

// verdict is the result of a comparison.
type verdict string

const (
	verdictNone verdict = ""
	verdictPass verdict = "PASS"
	verdictFail verdict = "FAIL"
)

func plainUnit(u dmm.Unit) dmm.Unit {
	u.Prefix = ""

	return u
}

// judge compares a reading. There is no verdict on a blank one or one in another
// unit. An overload always fails: the meter has not measured a value, and on a
// manual range it says nothing about a limit above that range.
func (l *limits) judge(v dmm.Value) verdict {
	if v.Blank() || plainUnit(v.Unit) != l.unit {
		return verdictNone
	}

	if v.Overload() {
		return verdictFail
	}

	// the digits on the display count, a float32 from the meter is a bit off
	shown, err := strconv.ParseFloat(v.Text(), 64)
	if err != nil {
		return verdictNone
	}

	x := shown * v.Unit.Factor()
	var pass bool
	low, high := compare(x, l.low), compare(x, l.high)
	switch l.kind {
	case limitInside:
		pass = low >= 0 && high <= 0
	case limitOutside:
		pass = low < 0 || high > 0
	case limitBelow:
		pass = high < 0
	case limitAbove:
		pass = low > 0
	}

	if pass {
		return verdictPass
	}

	return verdictFail
}

// compare is the order of a and b. Differences that only come from converting
// prefixes count as equal.
func compare(a, b float64) int {
	const epsilon = 1e-9
	switch {
	case math.Abs(a-b) <= epsilon*math.Abs(b):
		return 0
	case a < b:
		return -1
	}

	return 1
}

// String describes what passes, "1.0000 V to 3.0000 V DC".
func (l *limits) String() string {
	low, high := l.unit.FormatBase(l.low), l.unit.FormatBase(l.high)
	var s string
	switch l.kind {
	case limitInside:
		s = low + " to " + high
	case limitOutside:
		s = "below " + low + " or above " + high
	case limitBelow:
		s = "below " + high
	case limitAbove:
		s = "above " + low
	}

	return strings.TrimSpace(s + " " + l.unit.Coupling)
}

// compareReading updates the verdict and counts how often readings began to fail.
func (m *Model) compareReading(r *dmm.Reading) {
	m.verdict = verdictNone
	if m.limits == nil {
		return
	}

	m.verdict = m.limits.judge(r.Main)
	if m.verdict == verdictNone {
		return // a blank between two failing readings does not end the failure
	}

	failing := m.verdict == verdictFail
	if failing && !m.failing {
		m.fails++
	}

	m.failing = failing
}

func (m *Model) resetVerdict() { m.verdict, m.failing, m.fails = verdictNone, false, 0 }

func (m *Model) setLimits(l *limits) {
	m.limits = l
	m.resetVerdict()
	if m.last != nil {
		m.compareReading(m.last)
	}
}

// openLimits shows the kinds of comparison.
func (m *Model) openLimits() {
	if m.last == nil {
		m.say("COMP needs a reading first, it sets the unit")

		return
	}

	p := &popup{title: "COMP"}
	for i, name := range limitNames {
		p.items = append(p.items, menuItem{label: name + "  " + limitHelp[i], pick: func(m *Model) tea.Cmd {
			m.form = newLimitForm(limitKind(i), m.last.Main.Unit, m.limits)

			return nil
		}})
	}

	if m.limits != nil {
		p.cursor = int(m.limits.kind)
		p.items = append(p.items, menuItem{label: "Off", pick: func(m *Model) tea.Cmd {
			m.setLimits(nil)

			return nil
		}})
	}

	m.popup = p
}

// limitField is a number being typed.
type limitField struct {
	label string
	text  string
	value *float64 // where it goes
}

// limitForm asks for the numbers of a comparison.
type limitForm struct {
	limits limits
	fields []limitField
	active int
	err    string
}

// newLimitForm starts with the numbers of old if they are in the same unit.
func newLimitForm(kind limitKind, unit dmm.Unit, old *limits) *limitForm {
	f := &limitForm{limits: limits{kind: kind, unit: plainUnit(unit)}}
	add := func(label string, value *float64, known bool, before float64) {
		field := limitField{label: label, value: value}
		if known {
			field.text = typeable(before)
		}

		f.fields = append(f.fields, field)
	}

	same := old != nil && old.unit == f.limits.unit
	if kind.hasLow() {
		add("Low", &f.limits.low, same && old.kind.hasLow(), lowOf(old))
	}

	if kind.hasHigh() {
		add("High", &f.limits.high, same && old.kind.hasHigh(), highOf(old))
	}

	return f
}

func lowOf(l *limits) float64 {
	if l == nil {
		return 0
	}

	return l.low
}

func highOf(l *limits) float64 {
	if l == nil {
		return 0
	}

	return l.high
}

// prefixes are the ones that can be typed, from the largest.
var prefixes = []struct {
	key  string
	unit dmm.Unit
}{
	{"M", dmm.Unit{Prefix: "M"}},
	{"k", dmm.Unit{Prefix: "k"}},
	{"", dmm.Unit{}},
	{"m", dmm.Unit{Prefix: "m"}},
	{"u", dmm.Unit{Prefix: "µ"}},
	{"n", dmm.Unit{Prefix: "n"}},
}

// typeable writes a number the way it would be typed, "4.7k".
func typeable(v float64) string {
	if v == 0 {
		return "0"
	}

	p := prefixes[len(prefixes)-1]
	for _, larger := range prefixes {
		if compare(math.Abs(v), larger.unit.Factor()) >= 0 {
			p = larger

			break
		}
	}

	const digits = 10 // hides the noise of the conversion
	rounded, _ := strconv.ParseFloat(strconv.FormatFloat(v/p.unit.Factor(), 'g', digits, 64), 64)

	return strconv.FormatFloat(rounded, 'f', -1, 64) + p.key
}

// parseTyped reads a typed number. Without a prefix it is in the plain unit, as
// the one on the display changes with the range.
func parseTyped(text string) (float64, error) {
	factor := 1.0
	for _, p := range prefixes {
		if number, ok := strings.CutSuffix(text, p.key); ok && p.key != "" {
			text, factor = number, p.unit.Factor()

			break
		}
	}

	v, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return 0, errors.New("not a number")
	}

	return v * factor, nil
}

// handleKey edits the form. done means to close it, with the limits to use or
// nil when it was canceled.
func (f *limitForm) handleKey(key string) (result *limits, done bool) {
	const (
		maxLen = 12
		typed  = "0123456789.-numkM"
	)
	field := &f.fields[f.active]
	f.err = ""
	switch key {
	case "esc":
		return nil, true
	case "tab", "down":
		f.active = (f.active + 1) % len(f.fields)
	case "shift+tab", "up":
		f.active = (f.active + len(f.fields) - 1) % len(f.fields)
	case "backspace":
		field.text = field.text[:max(len(field.text)-1, 0)] // only ASCII gets in
	case "ctrl+u":
		field.text = ""
	case "enter":
		if f.active < len(f.fields)-1 {
			f.active++

			return nil, false
		}

		return f.submit()
	default:
		if key == "," {
			key = "."
		}

		if len(key) == 1 && strings.Contains(typed, key) && len(field.text) < maxLen {
			field.text += key
		}
	}

	return nil, false
}

func (f *limitForm) submit() (*limits, bool) {
	for i, field := range f.fields {
		v, err := parseTyped(field.text)
		if err != nil {
			f.active, f.err = i, field.label+": "+err.Error()

			return nil, false
		}

		*field.value = v
	}

	l := f.limits
	if len(f.fields) == 2 && l.low > l.high {
		l.low, l.high = l.high, l.low
	}

	return &l, true
}

// popup is the form as a box.
func (f *limitForm) popup() *popup {
	p := &popup{title: "COMP " + limitNames[f.limits.kind]}
	for i, field := range f.fields {
		mark, caret := "  ", " "
		if i == f.active {
			mark, caret = "› ", "▏"
		}

		p.items = append(p.items, menuItem{label: fmt.Sprintf("%s%-5s %12s%s%s", mark, field.label, field.text, caret, f.limits.unit)})
	}

	base := f.limits.unit.Base
	note := fmt.Sprintf("1 is 1 %s, 1k is 1 k%s, also n u m M", base, base)
	if f.err != "" {
		note = f.err
	}

	p.items = append(p.items, menuItem{}, menuItem{label: note}, menuItem{label: "enter next or done, tab other field, esc cancel"})

	return p
}

// The verdict has a column of its own, right of the widest reading, so
// that it stays in place whatever the meter shows.
var verdictColumn = len(indent) + unitWidth + 1 + signWidth + lipgloss.Width(bigText("0000.0")[0]) + 4

// addVerdict puts the verdict beside a large value, large too if there is room.
// It reports false when it does not fit at all.
func (m *Model) addVerdict(rows []string) bool {
	if m.verdict == verdictNone || len(rows) < digitRows {
		return false
	}

	column := verdictColumn
	for _, row := range rows {
		column = max(column, lipgloss.Width(row)+2)
	}

	style := m.verdictStyle()
	drawn := bigText(string(m.verdict))
	if column+lipgloss.Width(drawn[0]) > m.width {
		drawn = slices.Repeat([]string{""}, digitRows)
		drawn[digitRows/2] = " " + string(m.verdict) + " "
		style = style.Reverse(true)
	}

	if column+lipgloss.Width(drawn[digitRows/2]) > m.width {
		return false
	}

	for i, text := range drawn {
		if text != "" {
			rows[i] += strings.Repeat(" ", column-lipgloss.Width(rows[i])) + style.Render(text)
		}
	}

	return true
}

func (m *Model) verdictStyle() lipgloss.Style {
	if m.verdict == verdictPass {
		return fg(m.opts.Theme.Good).Bold(true)
	}

	return fg(m.opts.Theme.Bad).Bold(true)
}

// viewLimits is the line under the value. It carries the verdict when that had no
// room beside the value.
func (m *Model) viewLimits(verdictShown bool) string {
	th := m.opts.Theme
	out := indent
	if m.verdict != verdictNone && !verdictShown {
		out += m.verdictStyle().Reverse(true).Render(" "+string(m.verdict)+" ") + "  "
	}

	if m.verdict == verdictNone && !m.last.Main.Blank() && plainUnit(m.last.Main.Unit) != m.limits.unit {
		out += fg(th.Warn).Render("Not compared, other unit") + "   "
	}

	out += fg(th.Muted).Render("COMP "+limitNames[m.limits.kind]+"  pass ") + fg(th.Normal).Render(m.limits.String())

	return out + fg(th.Muted).Render("   failed ") + fg(th.Normal).Render(strconv.Itoa(m.fails)+"×")
}
