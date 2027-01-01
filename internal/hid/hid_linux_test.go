package hid

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseID(t *testing.T) {
	v, p, ok := parseID("0003:000010C4:0000EA80")
	assert.True(t, ok)
	assert.Equal(t, []uint32{0x10C4, 0xEA80}, []uint32{v, p})
	_, _, ok = parseID("junk")
	assert.False(t, ok)
}
