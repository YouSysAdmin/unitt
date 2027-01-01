package tui

import (
	"math"
	"strings"
	"time"
)

// maxHistory is the longest graph window, older samples are dropped.
const maxHistory = time.Hour

var windows = []time.Duration{30 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, maxHistory}

// sample is one reading in the unprefixed unit. ok is false where the line
// breaks: an overload or a blank value.
type sample struct {
	t  time.Time
	v  float64
	ok bool
}

// maxGap is the longest silence the live line is drawn across.
const maxGap = 2 * time.Second

// brailleDots maps a dot at [row][column] of a cell to its bit.
var brailleDots = [4][2]rune{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}

// visibleRange returns the extremes of the samples in a window. ok is false when
// there are none.
func visibleRange(samples []sample, from, to time.Time) (lo, hi float64, ok bool) {
	lo, hi = math.Inf(1), math.Inf(-1)
	for _, s := range samples {
		if s.ok && !s.t.Before(from) && !s.t.After(to) {
			lo, hi, ok = min(lo, s.v), max(hi, s.v), true
		}
	}

	return lo, hi, ok
}

// plot draws the samples between from and from+window as height lines of width
// braille cells, lo at the bottom and hi at the top. The line breaks where
// samples are more than gap apart.
func plot(samples []sample, from time.Time, window, gap time.Duration, lo, hi float64, width, height int) []string {
	cells := make([][]rune, height)
	for i := range cells {
		cells[i] = make([]rune, width)
	}

	cols, rows := width*2, height*4
	set := func(x, y int) { cells[y/4][x/2] |= brailleDots[y%4][x%2] }
	toY := func(v float64) int {
		return min(max(int(math.Round((hi-v)/(hi-lo)*float64(rows-1))), 0), rows-1)
	}

	var prev sample
	prevX, prevY := 0, 0
	for _, s := range samples {
		if s.t.Before(from) {
			continue
		}

		if s.t.After(from.Add(window)) {
			break
		}

		if !s.ok {
			prev = s

			continue
		}

		x := min(int(float64(s.t.Sub(from))/float64(window)*float64(cols)), cols-1)
		y := toY(s.v)
		if prev.ok && s.t.Sub(prev.t) <= gap {
			line(prevX, prevY, x, y, set)
		} else {
			set(x, y)
		}

		prev, prevX, prevY = s, x, y
	}

	out := make([]string, height)
	for i, row := range cells {
		var b strings.Builder
		for _, c := range row {
			if c == 0 {
				b.WriteByte(' ')
			} else {
				b.WriteRune(0x2800 + c)
			}
		}
		out[i] = b.String()
	}

	return out
}

// line sets the dots from (x0, y0) to (x1, y1), x0 <= x1.
func line(x0, y0, x1, y1 int, set func(x, y int)) {
	steps := max(x1-x0, max(y1-y0, y0-y1), 1)
	for i := range steps + 1 {
		f := float64(i) / float64(steps)
		set(x0+int(math.Round(f*float64(x1-x0))), y0+int(math.Round(f*float64(y1-y0))))
	}
}
