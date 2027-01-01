//go:build !linux && !darwin

package hid

import (
	"fmt"
	"runtime"
)

// find has no implementation for this system yet.
func find(string) (*location, error) {
	return nil, fmt.Errorf("the USB cable is not supported on %s yet, only -demo works", runtime.GOOS)
}
