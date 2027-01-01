package csvlog

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"unitt/internal/dmm"
)

func TestLogKeepsPace(t *testing.T) {
	now := time.Now()
	l, err := Create(t.TempDir(), "x", 500*time.Millisecond, now)
	require.NoError(t, err)
	m := &dmm.Reading{Main: dmm.Value{Num: 1}}
	for i := range 101 { // ten seconds of readings that jitter by a millisecond
		require.NoError(t, l.Add(now.Add(time.Duration(i*100-i%2)*time.Millisecond), m, Comparison{}))
	}

	assert.InDelta(t, 20, l.Rows(), 1)
	require.NoError(t, l.Close())
}

func TestLog(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	l, err := Create(t.TempDir(), "UT181A", time.Second, now)
	require.NoError(t, err)

	m := &dmm.Reading{Mode: "Resistance", Range: "6 kΩ"}
	m.Main = dmm.Value{Num: 4.7, Decimals: 3, Unit: dmm.Unit{Prefix: "k", Base: "Ω"}}
	require.NoError(t, l.Add(now, m, Comparison{Limits: "above 1 kΩ", Verdict: "PASS"}))
	require.NoError(t, l.Add(now.Add(time.Millisecond), m, Comparison{})) // too soon
	m.Main.Status = dmm.StatusOver
	require.NoError(t, l.Add(now.Add(time.Second), m, Comparison{}))
	m.Main.Status = dmm.StatusBlank
	require.NoError(t, l.Add(now.Add(2*time.Second), m, Comparison{})) // blank
	assert.Equal(t, 2, l.Rows())
	require.NoError(t, l.Close())

	data, err := os.ReadFile(l.Path())
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	require.Len(t, lines, 3)
	assert.True(t, strings.HasPrefix(lines[1], "2027-01-01T12:00:00.000Z,Resistance,6 kΩ,false,4.700,kΩ,4700,Ω,"), lines[1])
	assert.True(t, strings.HasSuffix(lines[0], ",comp,comp_result"), lines[0])
	assert.True(t, strings.HasSuffix(lines[1], ",above 1 kΩ,PASS"), lines[1])
	assert.Contains(t, lines[2], ",OL,kΩ,,Ω,")
}
