// Package theme loads the color themes. The file format and the bundled themes
// are igit's, only the colors this program needs are read.
package theme

import (
	"embed"
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

//go:embed gallery/*
var gallery embed.FS

// Default is the name of the theme used when none is chosen.
const Default = "default"

// Theme is a color palette.
type Theme struct {
	Name                   string
	Accent, Border         lipgloss.Color
	Normal, Muted          lipgloss.Color
	SelectedFg, SelectedBg lipgloss.Color
	StatusFg, StatusBg     lipgloss.Color
	Good, Warn, Bad        lipgloss.Color
}

// Names lists the bundled themes.
func Names() []string {
	entries, err := gallery.ReadDir("gallery")
	if err != nil { // cannot happen, the files are in the binary
		return nil
	}

	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}

	return names
}

// Load returns a bundled theme.
func Load(name string) (Theme, error) {
	data, err := gallery.ReadFile("gallery/" + name)
	if err != nil {
		return Theme{}, fmt.Errorf("unknown theme %q, have %s", name, strings.Join(Names(), ", "))
	}

	colors := map[string]lipgloss.Color{}
	for line := range strings.Lines(string(data)) {
		key, value, ok := strings.Cut(line, "=")
		if ok && !strings.HasPrefix(line, "#") {
			colors[strings.TrimPrefix(strings.TrimSpace(key), "color-")] = lipgloss.Color(strings.TrimSpace(value))
		}
	}

	return Theme{
		Name:       name,
		Accent:     colors["accent"],
		Border:     colors["border"],
		Normal:     colors["normal"],
		Muted:      colors["muted"],
		SelectedFg: colors["selected-fg"],
		SelectedBg: colors["selected-bg"],
		StatusFg:   colors["status-fg"],
		StatusBg:   colors["status-bg"],
		Good:       colors["add-fg"],
		Warn:       colors["modify-fg"],
		Bad:        colors["remove-fg"],
	}, nil
}
