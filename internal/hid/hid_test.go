package hid

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReports(t *testing.T) {
	assert.Equal(t, []byte{2, 0xAB, 0xCD}, chips[0].pack([]byte{0xAB, 0xCD}))

	out := chips[1].pack([]byte{0xAB, 0xCD})
	assert.Len(t, out, 65)
	assert.Equal(t, []byte{0, 2, 0xAB, 0xCD, 0}, out[:5])

	assert.Equal(t, []byte{0xAB}, unpack([]byte{1, 0xAB, 0}))
	assert.Equal(t, []byte{0xAB}, unpack([]byte{63, 0xAB}))
	assert.Empty(t, unpack(nil))
}

// fakeDevice returns what was written.
type fakeDevice struct{ written [][]byte }

func (f *fakeDevice) Read(b []byte) (int, error) { return copy(b, f.written[0]), nil }
func (f *fakeDevice) Write(b []byte) (int, error) {
	f.written = append(f.written, b)
	return len(b), nil
}
func (f *fakeDevice) SetFeature([]byte) error { return nil }
func (f *fakeDevice) Close() error            { return nil }

func TestPortSplitsIntoReports(t *testing.T) {
	dev := &fakeDevice{}
	p := &Port{dev: dev, chip: chips[0]}
	data := make([]byte, 100)
	data[0] = 7
	n, err := p.Write(data)
	require.NoError(t, err)
	assert.Equal(t, 100, n)
	require.Len(t, dev.written, 2)
	assert.Equal(t, []int{64, 38}, []int{len(dev.written[0]), len(dev.written[1])})

	got := make([]byte, 100)
	n, err = p.Read(got)
	require.NoError(t, err)
	assert.Equal(t, data[:63], got[:n])
}
