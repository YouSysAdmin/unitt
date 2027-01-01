package tui

import "strings"

const digitRows = 5

// glyphs are drawn three pixels wide, a pixel is two cells. The dot is narrower.
var glyphs = map[rune][digitRows]string{
	'0': {"###", "# #", "# #", "# #", "###"},
	'1': {" # ", "## ", " # ", " # ", "###"},
	'2': {"###", "  #", "###", "#  ", "###"},
	'3': {"###", "  #", "###", "  #", "###"},
	'4': {"# #", "# #", "###", "  #", "  #"},
	'5': {"###", "#  ", "###", "  #", "###"},
	'6': {"###", "#  ", "###", "# #", "###"},
	'7': {"###", "  #", "  #", "  #", "  #"},
	'8': {"###", "# #", "###", "# #", "###"},
	'9': {"###", "# #", "###", "  #", "###"},
	'-': {"   ", "   ", "###", "   ", "   "},
	'.': {" ", " ", " ", " ", "#"},
	'O': {"###", "# #", "# #", "# #", "###"},
	'P': {"###", "# #", "###", "#  ", "#  "},
	'A': {"###", "# #", "###", "# #", "# #"},
	'S': {"###", "#  ", "###", "  #", "###"},
	'F': {"###", "#  ", "###", "#  ", "#  "},
	'I': {"###", " # ", " # ", " # ", "###"},
	'E': {"###", "#  ", "###", "#  ", "###"},
	'D': {"## ", "# #", "# #", "# #", "## "},
	'L': {"#  ", "#  ", "#  ", "#  ", "###"},
}

// bigText renders a reading or a word in large digits.
func bigText(s string) []string {
	rows := make([]string, digitRows)
	for i := range rows {
		parts := make([]string, 0, len(s))
		for _, r := range s {
			glyph := glyphs[r][i]
			parts = append(parts, strings.NewReplacer("#", "██", " ", "  ").Replace(glyph))
		}
		rows[i] = strings.Join(parts, "  ")
	}

	return rows
}
