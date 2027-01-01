package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"unitt/internal/theme"
)

const (
	popupMaxWidth = 76
	popupChrome   = 2 // border rows
)

// menuItem is an entry of a popup. An item without pick is plain text.
type menuItem struct {
	label string
	pick  func(*Model) tea.Cmd
}

// popup is a list over the main view. Items that can be picked get a cursor and
// the shortcuts 1 to 9.
type popup struct {
	title  string
	items  []menuItem
	cursor int
}

// handleKey returns the picked item, nil for none, and whether to close.
func (p *popup) handleKey(key string) (picked *menuItem, closed bool) {
	switch key {
	case "esc", "q", "?":
		return nil, true
	case "up", "k":
		p.cursor = max(p.cursor-1, 0)
	case "down", "j":
		p.cursor = min(p.cursor+1, len(p.items)-1)
	case "enter":
		return &p.items[p.cursor], true
	default:
		if len(key) == 1 && key[0] >= '1' && int(key[0]-'1') < len(p.items) && p.items[key[0]-'1'].pick != nil {
			return &p.items[key[0]-'1'], true
		}
	}

	return nil, false
}

// render draws the popup box for a terminal of the given size.
func (p *popup) render(th theme.Theme, width, height int) string {
	inner := lipgloss.Width(p.title) + 4
	for _, it := range p.items {
		inner = max(inner, lipgloss.Width(it.label)+6)
	}

	inner = min(inner, popupMaxWidth, width-4)
	visible := max(min(len(p.items), height-popupChrome), 1)
	first := max(min(p.cursor-visible/2, len(p.items)-visible), 0)

	border := lipgloss.NewStyle().Foreground(th.Accent)
	title := ansi.Truncate(" "+p.title+" ", inner, "…")
	left := (inner - lipgloss.Width(title)) / 2
	rows := []string{border.Render("┌" + strings.Repeat("─", left) + title +
		strings.Repeat("─", inner-left-lipgloss.Width(title)) + "┐")}
	for i := first; i < first+visible; i++ {
		it := p.items[i]
		label := " " + it.label
		if it.pick != nil {
			key := "    "
			if i < 9 {
				key = " " + string(rune('1'+i)) + "  "
			}
			label = key + it.label
		}

		style := lipgloss.NewStyle().Foreground(th.Normal)
		if i == p.cursor && it.pick != nil {
			style = style.Foreground(th.SelectedFg).Background(th.SelectedBg)
		}

		label = ansi.Truncate(label, inner, "…")
		label += strings.Repeat(" ", inner-lipgloss.Width(label))
		rows = append(rows, border.Render("│")+style.Render(label)+border.Render("│"))
	}

	return strings.Join(append(rows, border.Render("└"+strings.Repeat("─", inner)+"┘")), "\n")
}

// overlayCenter draws fg over the middle of bg, keeping the styling of both.
func overlayCenter(bg, fg string, width int) string {
	bgLines, fgLines := strings.Split(bg, "\n"), strings.Split(fg, "\n")
	fgWidth := lipgloss.Width(fg)
	startY := max((len(bgLines)-len(fgLines))/2, 0)
	startX := max((width-fgWidth)/2, 0)
	for i, line := range fgLines {
		if startY+i >= len(bgLines) {
			break
		}

		under := bgLines[startY+i]
		under += strings.Repeat(" ", max(width-lipgloss.Width(under), 0))
		bgLines[startY+i] = ansi.Cut(under, 0, startX) + line + ansi.Cut(under, startX+fgWidth, width)
	}

	return strings.Join(bgLines, "\n")
}
