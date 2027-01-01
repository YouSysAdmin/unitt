package hid

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Binds every system function and asks for the devices, no cable needed.
func TestFindWithoutCable(t *testing.T) {
	require.NoError(t, load())
	for range 3 {
		_, err := find("usb-nowhere")
		require.ErrorIs(t, err, ErrNotFound)
	}
}
