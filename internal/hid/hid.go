// Package hid opens the USB cable of a multimeter. The supported cables are HID
// devices that carry a 9600 8N1 UART: UNI-T's older one on a Silicon Labs CP2110,
// the UT-D09 on a WCH CH9329. Several models share them, so the cable does not
// tell which meter is behind it.
//
// Each system has its own file with a device type and a find function.
package hid

import (
	"errors"
	"fmt"
	"io"
	"slices"
)

// ErrNotFound means that no supported cable is plugged in.
var ErrNotFound = errors.New("no supported USB cable found")

const (
	// maxChunk is how many UART bytes fit in one HID report.
	maxChunk = 63
	// maxReport is the longest report with its ID.
	maxReport = maxChunk + 2
)

type chip struct {
	name            string
	vendor, product uint32
	// setup holds the feature reports that turn the UART on.
	setup [][]byte
	// numbered is true when the first byte of a report is its ID. The CP2110
	// uses the ID as the byte count, the CH9329 has the count in an unnumbered
	// report, which is written behind a zero.
	numbered bool
}

var chips = []chip{
	{
		name: "CP2110", vendor: 0x10C4, product: 0xEA80, numbered: true,
		setup: [][]byte{
			{0x41, 0x01}, // UART on
			{0x50, 0x00, 0x00, 0x25, 0x80, 0x00, 0x00, 0x03, 0x00}, // 9600 baud, 8N1, no flow control
			{0x43, 0x02}, // purge the receive FIFO
		},
	},
	{name: "CH9329", vendor: 0x1A86, product: 0xE429},
}

// device is an open HID device. Read returns one input report, with its ID only if
// the reports are numbered. Write and SetFeature take a report behind its ID, 0 for
// an unnumbered one. Close ends a Read.
type device interface {
	io.ReadWriteCloser
	SetFeature(report []byte) error
}

// location is a cable that was found and is not open yet.
type location struct {
	chip chip
	path string // what -device takes
	open func() (device, error)
}

// Port is an open cable. Read returns raw UART bytes, Close unblocks it.
type Port struct {
	dev  device
	chip chip
	path string
}

var _ io.ReadWriteCloser = (*Port)(nil)

// Open opens the cable at path, or the first supported one when path is empty.
func Open(path string) (*Port, error) {
	found, err := find(path)
	if err != nil {
		return nil, err
	}

	dev, err := found.open()
	if err != nil {
		return nil, fmt.Errorf("opening the cable: %w", err)
	}

	for _, report := range found.chip.setup {
		if err := dev.SetFeature(report); err != nil {
			_ = dev.Close()

			return nil, fmt.Errorf("setting up the %s: %w", found.chip.name, err)
		}
	}

	return &Port{dev: dev, chip: found.chip, path: found.path}, nil
}

// notFound is the error of a find without a result.
func notFound(path string) error {
	if path != "" {
		return fmt.Errorf("%w at %s", ErrNotFound, path)
	}

	return ErrNotFound
}

// Name describes the cable, "CP2110 /dev/hidraw2".
func (p *Port) Name() string { return p.chip.name + " " + p.path }

// Read reads the UART bytes of one report.
func (p *Port) Read(b []byte) (int, error) {
	var raw [maxReport]byte
	n, err := p.dev.Read(raw[:])
	if err != nil {
		return 0, fmt.Errorf("reading the cable: %w", err)
	}

	return copy(b, unpack(raw[:n])), nil
}

// Write sends b, split into reports.
func (p *Port) Write(b []byte) (int, error) {
	sent := 0
	for chunk := range slices.Chunk(b, maxChunk) {
		if _, err := p.dev.Write(p.chip.pack(chunk)); err != nil {
			return sent, fmt.Errorf("writing to the cable: %w", err)
		}

		sent += len(chunk)
	}

	return sent, nil
}

// Close closes the cable.
func (p *Port) Close() error { return p.dev.Close() } //nolint:wrapcheck // nothing to add

// pack builds the output report for up to maxChunk bytes.
func (c chip) pack(data []byte) []byte {
	if c.numbered {
		return append([]byte{byte(len(data))}, data...) //nolint:gosec // at most maxChunk
	}

	out := make([]byte, maxReport)
	out[1] = byte(len(data)) //nolint:gosec // at most maxChunk
	copy(out[2:], data)

	return out
}

// unpack returns the UART bytes of an input report: a count, then the data.
func unpack(report []byte) []byte {
	if len(report) == 0 {
		return nil
	}

	return report[1:min(1+int(report[0]), len(report))]
}
