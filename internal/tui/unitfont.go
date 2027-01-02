package tui

import "strings"

const (
	unitRows = 4 // the last one is for what hangs below the line
	// diodeSymbol stands for the diode sign in unitText.
	diodeSymbol = "▷"
)

// unitGlyphs are six pixels high, or eight with what hangs below the line. Two
// pixels share a cell, one above the other, which makes them about half the size
// of the digits.
var unitGlyphs = map[rune][]string{
	'V': {"#   #", "#   #", "#   #", " # # ", " # # ", "  #  "},
	'A': {"  #  ", " # # ", "#   #", "#####", "#   #", "#   #"},
	'Ω': {" ### ", "#   #", "#   #", "#   #", " # # ", "## ##"},
	'F': {"####", "#   ", "### ", "#   ", "#   ", "#   "},
	'S': {" ###", "#   ", " ## ", "   #", "   #", "### "},
	'H': {"#  #", "#  #", "####", "#  #", "#  #", "#  #"},
	'z': {"    ", "    ", "####", "  # ", " #  ", "####"},
	's': {"    ", "    ", " ###", "##  ", "  ##", "### "},
	'd': {"   #", "   #", " ###", "#  #", "#  #", " ###"},
	'B': {"### ", "#  #", "### ", "#  #", "#  #", "### "},
	'C': {" ## ", "#  #", "#   ", "#   ", "#  #", " ## "},
	'°': {" # ", "# #", " # ", "   ", "   ", "   "},
	'%': {"##  #", "## # ", "  #  ", " #   ", " # ##", "#  ##"},
	'M': {"#   #", "## ##", "# # #", "#   #", "#   #", "#   #"},
	'k': {"#   ", "#   ", "# # ", "##  ", "# # ", "#  #"},
	'm': {"     ", "     ", "#### ", "# # #", "# # #", "# # #"},
	'µ': {"     ", "     ", "#   #", "#   #", "#   #", "#####", "#    ", "#    "},
	'▷': {"  #   #  ", "  ##  #  ", "  ### #  ", "#########", "  ### #  ", "  ##  #  ", "  #   #  "},
	'n': {"    ", "    ", "### ", "#  #", "#  #", "#  #"},
}

// unitText draws a unit in medium letters, false when it has one without a glyph.
func unitText(s string) ([]string, bool) {
	rows := make([]string, unitRows)
	for i := range rows {
		letters := make([]string, 0, len(s))
		for _, r := range s {
			glyph, ok := unitGlyphs[r]
			if !ok {
				return nil, false
			}

			line := func(n int) string {
				if n < len(glyph) {
					return glyph[n]
				}

				return strings.Repeat(" ", len(glyph[0]))
			}
			letters = append(letters, halfBlocks(line(2*i), line(2*i+1)))
		}

		rows[i] = strings.Join(letters, " ")
	}

	return rows, true
}

// halfBlocks joins two lines of pixels into one of cells.
func halfBlocks(upper, lower string) string {
	var b strings.Builder
	for i := range len(upper) {
		switch {
		case upper[i] == '#' && lower[i] == '#':
			b.WriteRune('█')
		case upper[i] == '#':
			b.WriteRune('▀')
		case lower[i] == '#':
			b.WriteRune('▄')
		default:
			b.WriteByte(' ')
		}
	}

	return b.String()
}
