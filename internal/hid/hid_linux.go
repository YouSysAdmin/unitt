package hid

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

// hidraw is a device of the hidraw driver.
type hidraw struct{ *os.File }

func openHidraw(path string) (device, error) {
	// O_NONBLOCK puts the file on the runtime poller, so Close ends a Read
	file, err := os.OpenFile(path, os.O_RDWR|syscall.O_NONBLOCK, 0) //nolint:gosec // a device we found
	if err != nil {
		return nil, err //nolint:wrapcheck // Open says what failed
	}

	return hidraw{file}, nil
}

// SetFeature issues the HIDIOCSFEATURE ioctl.
func (h hidraw) SetFeature(report []byte) error {
	conn, err := h.SyscallConn()
	if err != nil {
		return fmt.Errorf("feature report: %w", err)
	}

	const readWrite, hidType, setFeature = 3, 'H', 0x06
	req := uintptr(readWrite<<30 | len(report)<<16 | hidType<<8 | setFeature)
	var errno syscall.Errno
	err = conn.Control(func(fd uintptr) {
		_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(unsafe.Pointer(&report[0]))) //nolint:gosec // ioctl argument
	})
	if err != nil {
		return fmt.Errorf("feature report: %w", err)
	}

	if errno != 0 {
		return fmt.Errorf("feature report: %w", errno)
	}

	return nil
}

// find returns the cable at path, or the first supported one.
func find(path string) (*location, error) {
	entries, err := filepath.Glob("/sys/class/hidraw/*")
	if err != nil {
		return nil, fmt.Errorf("listing HID devices: %w", err)
	}

	for _, entry := range entries {
		dev := "/dev/" + filepath.Base(entry)
		if path != "" && path != dev {
			continue
		}

		vendor, product, ok := readID(filepath.Join(entry, "device", "uevent"))
		if !ok {
			continue
		}

		for _, c := range chips {
			if c.vendor == vendor && c.product == product {
				return &location{chip: c, path: dev, open: func() (device, error) { return openHidraw(dev) }}, nil
			}
		}
	}

	return nil, notFound(path)
}

func readID(uevent string) (vendor, product uint32, ok bool) {
	f, err := os.Open(uevent) //nolint:gosec // a sysfs path we listed
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if id, found := strings.CutPrefix(sc.Text(), "HID_ID="); found {
			return parseID(id)
		}
	}

	return 0, 0, false
}

// parseID reads "0003:000010C4:0000EA80": bus, vendor, product.
func parseID(id string) (vendor, product uint32, ok bool) {
	parts := strings.Split(id, ":")
	if len(parts) != 3 {
		return 0, 0, false
	}

	v, err1 := strconv.ParseUint(parts[1], 16, 32)
	p, err2 := strconv.ParseUint(parts[2], 16, 32)

	return uint32(v), uint32(p), err1 == nil && err2 == nil
}
