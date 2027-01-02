package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"unitt/internal/dmm"
	"unitt/internal/meter"
)

const (
	axisWidth      = 12
	minGraphHeight = 3
	belowRows      = 3 // a blank line, the message and the keys
	indent         = "  "
)

func fg(c lipgloss.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

// View draws the screen.
func (m *Model) View() string {
	if m.width == 0 {
		return ""
	}

	lines := []string{m.viewHeader(), ""}
	space := max(m.height-len(lines)-belowRows, 0)
	if m.inMemory {
		lines = append(lines, m.viewMemory(space)...)
	} else {
		lines = append(lines, m.viewLive(space)...)
	}

	lines = lines[:min(len(lines), max(m.height-2, 1))]
	for len(lines) < m.height-2 {
		lines = append(lines, "")
	}

	lines = append(lines, m.viewMessage(), m.viewKeys())
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, m.width, "…")
	}

	screen := strings.Join(lines, "\n")
	box := m.popup
	if m.form != nil {
		box = m.form.popup()
	}

	if box != nil {
		screen = overlayCenter(screen, box.render(m.opts.Theme, m.width, m.height), m.width)
	}

	return screen
}

// viewLive draws the reading and the graph of the live mode.
func (m *Model) viewLive(height int) []string {
	lines := m.viewBody()
	if m.last == nil {
		return lines
	}

	end, right := m.lastAt, "now"
	window := windows[m.window]
	left := "-" + windowName(window)
	if !m.end.IsZero() {
		end, right = m.end, m.end.Format(time.TimeOnly)
		left = end.Add(-window).Format(time.TimeOnly)
	}

	g := graph{
		points: m.history, from: end.Add(-window), window: window, gap: maxGap,
		unit: m.last.Main.Unit, decimals: m.last.Main.Decimals, left: left, right: right,
	}

	return append(append(lines, ""), m.viewGraph(g, height-len(lines)-1)...)
}

func (m *Model) viewHeader() string {
	// the bar is the accent color in most themes, so only StatusFg is readable
	// on it. The state shows in the shape of the dot instead of its color.
	th := m.opts.Theme
	bar := lipgloss.NewStyle().Background(th.StatusBg).Foreground(th.StatusFg)
	state := "○ disconnected"
	switch m.state {
	case meter.Connected:
		state = "● connected"
	case meter.Waiting:
		state = "◌ waiting"
	case meter.Disconnected:
	}

	left := bar.Bold(true).Render(" "+m.opts.Protocol.Model()+" ") + bar.Render(" "+state+"   ")
	if m.hasMemory() {
		left += bar.Reverse(!m.inMemory).Render(" Live ") + bar.Reverse(m.inMemory).Render(" Rec ")
	}

	right := ""
	if m.log != nil {
		right = bar.Bold(true).Render(fmt.Sprintf("● CSV %d  ", m.log.Rows()))
	}

	right += bar.Render(m.cable + " ")
	gap := max(m.width-lipgloss.Width(left)-lipgloss.Width(right), 1)

	return left + bar.Render(strings.Repeat(" ", gap)) + right
}

func (m *Model) viewBody() []string {
	th := m.opts.Theme
	if m.last == nil || m.state != meter.Connected {
		lines := make([]string, 0, 3)
		for _, hint := range m.connectionHint() {
			lines = append(lines, indent+fg(th.Normal).Render(hint))
		}

		return lines
	}

	lines := []string{m.viewMode(m.last), ""}
	value := m.viewValue(m.last)
	verdictShown := m.addVerdict(value)
	lines = append(append(lines, value...), "")
	if m.limits != nil {
		lines = append(lines, m.viewLimits(verdictShown))
	}

	if m.last.LeadError {
		lines = append(lines, indent+fg(th.Bad).Bold(true).Render("LEAD ERROR")+
			fg(th.Normal).Render("  The leads are in the wrong jacks for "+m.last.Mode+". Nothing is measured."))
	}

	if aux := m.viewAux(m.last); aux != "" {
		lines = append(lines, aux)
	}

	if stats := m.viewStats(); stats != "" {
		lines = append(lines, stats)
	}

	return lines
}

func (m *Model) viewMode(r *dmm.Reading) string {
	th := m.opts.Theme
	out := indent + fg(th.Accent).Bold(true).Render(r.Mode)
	rang := r.Range
	if r.Auto {
		rang = strings.TrimSpace("AUTO " + rang)
	}

	if rang != "" {
		out += "  " + fg(th.Muted).Render(rang)
	}

	badge := func(text string, c lipgloss.Color) { out += "  " + fg(c).Bold(true).Render(text) }
	if r.Hold {
		badge("HOLD", th.Warn)
	}

	if r.MinMax {
		badge("MIN/MAX", th.Warn)
	}

	if r.Recording != nil {
		badge(fmt.Sprintf("REC %s, %s left, %d samples", clock(r.Recording.Elapsed), clock(r.Recording.Remaining), r.Recording.Samples), th.Bad)
	}

	if r.HighVolt {
		badge("⚡ HIGH VOLTAGE", th.Bad)
	}

	if r.LowBattery {
		badge("LOW BATTERY", th.Warn)
	}

	return out
}

// The unit and the sign stand left of the digits in columns of their own, so that
// the digits start at the same place whatever the meter shows.
const (
	unitWidth      = 15 // "MHz" in medium letters
	unitWidthSmall = len("mV AC+DC")
	signGlyph      = "████"
	signWidth      = len("    ") + 2
)

// viewValue draws the main value after its unit, large when it fits. Wrong jacks
// take the place of the value, as on the meter.
func (m *Model) viewValue(r *dmm.Reading) []string {
	th, v := m.opts.Theme, r.Main
	color := th.Normal
	if v.Overload() || r.LeadError {
		color = th.Bad
	}

	small := v.Text()
	digits, negative := small, false
	if !v.Blank() {
		digits, negative = strings.CutPrefix(digits, "-")
	}

	if r.LeadError {
		small, digits = "LEAD ERROR", "LEAD"
	}

	unit := unitColumn(v.Unit, r.Diode)
	drawn := 0
	for _, row := range unit {
		drawn = max(drawn, lipgloss.Width(row))
	}

	// a short unit stands at the right end of its column, close to the digits
	width := max(unitWidth, drawn)
	before := strings.Repeat(" ", width-drawn)

	rows := bigText(digits)
	if len(indent)+width+1+signWidth+lipgloss.Width(rows[0]) > m.width || m.height < 16 {
		name := fmt.Sprintf("%-*s", unitWidthSmall, v.Unit)

		return []string{indent + fg(th.Accent).Bold(true).Render(name) + "  " + fg(color).Bold(true).Render(small)}
	}

	for i := range rows {
		sign := ""
		if negative && i == digitRows/2 {
			sign = signGlyph
		}

		rows[i] = indent + fg(th.Accent).Bold(true).Render(before+fmt.Sprintf("%-*s", drawn+1, unit[i])) +
			fg(color).Render(fmt.Sprintf("%-*s", signWidth, sign)+rows[i])
	}

	return rows
}

// unitColumn draws a unit beside the digits: medium letters with the coupling in
// plain text centered below.
func unitColumn(u dmm.Unit, diode bool) []string {
	out := make([]string, digitRows)
	text := u.Prefix + u.Base
	if diode {
		text = diodeSymbol + text
	}

	letters, ok := unitText(text)
	if !ok {
		out[digitRows-1] = u.String()

		return out
	}

	if u.Coupling == "" {
		copy(out[digitRows-unitRows:], letters)

		return out
	}

	copy(out, letters)
	// letters with a coupling take an odd number of cells, so "DC" is spaced out
	// to three to stand exactly in the middle below them
	coupling := u.Coupling
	if len(coupling) == 2 {
		coupling = coupling[:1] + " " + coupling[1:]
	}

	pad := max(lipgloss.Width(letters[0])-len(coupling), 0) / 2
	out[digitRows-1] = strings.Repeat(" ", pad) + coupling

	return out
}

func (m *Model) viewAux(r *dmm.Reading) string {
	th := m.opts.Theme
	parts := make([]string, 0, len(r.Aux)+1)
	add := func(label, value, note string) {
		part := fg(th.Muted).Render(label+" ") + fg(th.Normal).Render(value)
		if note != "" {
			part += fg(th.Muted).Render(" " + note)
		}

		parts = append(parts, part)
	}

	for _, a := range r.Aux {
		note := ""
		if a.Timed {
			note = "@" + clock(a.Elapsed)
		}

		add(a.Label, a.Value.String(), note)
	}

	if bar := r.Fast; bar != nil {
		add("Fast", dmm.FormatNumber(bar.Num)+" "+bar.Unit.String(), "")
	}

	if len(parts) == 0 {
		return ""
	}

	return indent + strings.Join(parts, "   ")
}

func (m *Model) viewStats() string {
	s := m.stats
	if s.count == 0 {
		return ""
	}

	th, u := m.opts.Theme, m.last.Main.Unit
	part := func(label string, v float64) string {
		return fg(th.Muted).Render(label+" ") + fg(th.Normal).Render(u.FormatBase(v))
	}

	return indent + strings.Join([]string{
		fg(th.Muted).Render("Session " + clock(m.lastAt.Sub(s.since))),
		part("min", s.min), part("avg", s.sum/float64(s.count)), part("max", s.max),
	}, "   ")
}

// graph says what viewGraph draws.
type graph struct {
	points      []sample
	from        time.Time
	window, gap time.Duration
	unit        dmm.Unit
	decimals    int       // digits the meter shows, limits the vertical zoom
	cursor      time.Time // marked with a vertical line, zero for none
	left, right string    // labels of the time axis
}

// viewGraph draws g in height lines, the last one is the time axis. It draws
// nothing when there is no room or no data.
func (m *Model) viewGraph(g graph, height int) []string {
	th, u := m.opts.Theme, g.unit
	width := m.width - axisWidth - 2
	lo, hi, ok := visibleRange(g.points, g.from, g.from.Add(g.window))
	if width < 24 || height < minGraphHeight || !ok {
		return nil
	}

	// a steady reading must not blow its last digit up to the full height
	digit := math.Pow10(-g.decimals) * u.Factor()
	if pad := (20*digit - (hi - lo)) / 2; pad > 0 {
		lo, hi = lo-pad, hi+pad
	}

	rows := plot(g.points, g.from, g.window, g.gap, lo, hi, width, height-1)
	for i, row := range rows {
		label := ""
		switch i {
		case 0:
			label = u.FormatBase(hi)
		case len(rows) - 1:
			label = u.FormatBase(lo)
		case len(rows) / 2:
			if len(rows) > 4 {
				label = u.FormatBase(hi - (hi-lo)*float64(i)/float64(len(rows)-1))
			}
		}

		rows[i] = fg(th.Muted).Render(fmt.Sprintf("%*s ", axisWidth, label)) + fg(th.Border).Render("│") + m.viewRow(row, g)
	}

	axis := "└" + g.left + strings.Repeat("─", max(width-len(g.left)-len(g.right), 0)) + g.right

	return append(rows, strings.Repeat(" ", axisWidth+1)+fg(th.Border).Render(axis))
}

// viewRow colors a line of the graph and marks the cursor on it.
func (m *Model) viewRow(row string, g graph) string {
	line := fg(m.opts.Theme.Accent)
	if g.cursor.IsZero() {
		return line.Render(row)
	}

	cells := []rune(row)
	x := min(int(float64(g.cursor.Sub(g.from))/float64(g.window)*float64(len(cells))), len(cells)-1)
	mark := string(cells[x])
	if mark == " " {
		mark = "┃"
	}

	return line.Render(string(cells[:x])) + fg(m.opts.Theme.Warn).Bold(true).Render(mark) + line.Render(string(cells[x+1:]))
}

func (m *Model) viewMessage() string {
	color := m.opts.Theme.Muted
	if m.task != nil {
		return indent + fg(color).Render(m.task.String()+", esc to stop")
	}

	if m.failed {
		color = m.opts.Theme.Bad
	}

	return indent + fg(color).Render(m.message)
}

// viewKeys draws the key legend. A hint that does not fit is left out whole.
func (m *Model) viewKeys() string {
	hints := []string{
		"[tab] rec", "[m] mode", "[r] range", "[h] hold", "[e] rel", "[x] min/max", "[p] comp", "[l] csv", "[c] clear", "[←/→] scroll",
		"[+/-] time", "[?] help", "[q] quit",
	}
	if !m.hasMemory() {
		hints = hints[1:]
	}
	if m.inMemory {
		hints = []string{"[tab] live", "[enter] choose", "[←/→] cursor", "[+/-] zoom", "[s] save", "[u] update", "[?] help", "[q] quit"}
	}

	out := " "
	for _, hint := range hints {
		if lipgloss.Width(out)+lipgloss.Width(hint)+2 > m.width {
			break
		}

		out += " " + hint + " "
	}

	return fg(m.opts.Theme.Muted).Render(out)
}

// clock formats a duration as 05:07 or 1:05:07.
func clock(d time.Duration) string {
	s := int(d.Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}

	return fmt.Sprintf("%02d:%02d", s/60, s%60)
}

func windowName(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}

	return fmt.Sprintf("%dm", int(d.Minutes()))
}
