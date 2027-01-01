package export

import (
	"context"
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"unitt/internal/meter"
	"unitt/internal/ut181a"
)

// TestDownload runs the whole path against the simulator, with the live stream on.
func TestDownload(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	c := meter.New(ut181a.Protocol{}, func() (meter.Port, error) { return ut181a.NewSim(), nil })
	go c.Run(ctx)
	for e := range c.Events() {
		if e.State == meter.Connected {
			break
		}
	}
	go func() {
		for range c.Events() { // drained on purpose
		}
	}()

	p := ut181a.Protocol{}
	records, err := p.Records(ctx, c.Ask)
	require.NoError(t, err)
	require.Len(t, records, 2)
	e := Exporter{Memory: p, Ask: c.Ask, Model: p.Model(), Dir: t.TempDir()}

	var steps []int
	path, err := e.Record(ctx, records[1], func(n int) { steps = append(steps, n) })
	require.NoError(t, err)
	assert.Equal(t, []int{250, 500, 600}, steps)
	lines := read(t, path)
	require.Len(t, lines, 601)
	assert.Contains(t, lines[1], "2027-01-01T12:00:00.000")
	assert.Contains(t, lines[600], "2027-01-01T12:09:59.000")

	_, err = e.Record(ctx, records[1], func(int) {})
	require.ErrorIs(t, err, fs.ErrExist)

	path, err = e.Saved(ctx, func(int) {})
	require.NoError(t, err)
	lines = read(t, path)
	require.Len(t, lines, 3)
	assert.Contains(t, lines[2], ",V DC,60 V,false,2.000,V DC,2,V DC,")
}

func read(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // the file just written
	require.NoError(t, err)

	return strings.Split(strings.TrimSpace(string(data)), "\n")
}
