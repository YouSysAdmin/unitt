package hid

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

// The system frameworks are called without cgo, so that the program can be built
// for macOS anywhere. A ref is a pointer to an object of theirs, 0 for none.
type ref = uintptr

const (
	ioKitPath          = "/System/Library/Frameworks/IOKit.framework/IOKit"
	coreFoundationPath = "/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation"

	encodingUTF8    = 0x08000100 // kCFStringEncodingUTF8
	numberSInt32    = 3          // kCFNumberSInt32Type
	runLoopFinished = 1          // kCFRunLoopRunFinished, nothing left to wait for

	reportOutput  = 1 // kIOHIDReportTypeOutput
	reportFeature = 2 // kIOHIDReportTypeFeature

	ioSuccess         = 0
	ioNotPrivileged   = 0xE00002C1
	ioExclusiveAccess = 0xE00002C5
	ioNotPermitted    = 0xE00002E2

	// loopSlice is how often the run loop checks whether the device was closed.
	loopSlice = 0.1
)

// Functions and constants of CoreFoundation. CFIndex is int.
var (
	cfRelease            func(object ref)
	cfStringCreate       func(allocator ref, text string, encoding uint32) ref
	cfNumberCreate       func(allocator ref, kind int, value *int32) ref
	cfNumberGetValue     func(number ref, kind int, value *int32) bool
	cfDictionaryCreate   func(allocator ref, capacity int, keyCallbacks, valueCallbacks uintptr) ref
	cfDictionarySetValue func(dictionary, key, value ref)
	cfSetGetCount        func(set ref) int
	cfSetGetValues       func(set ref, values *ref)
	cfRunLoopGetCurrent  func() ref
	cfRunLoopRunInMode   func(mode ref, seconds float64, returnAfterSource bool) int32

	keyCallbacks   uintptr
	valueCallbacks uintptr
	defaultMode    ref
)

// Functions of IOKit.
var (
	managerCreate      func(allocator ref, options uint32) ref
	managerSetMatching func(manager, dictionary ref)
	managerCopyDevices func(manager ref) ref

	deviceGetService      func(device ref) uint32
	deviceCreate          func(allocator ref, service uint32) ref
	deviceGetProperty     func(device, key ref) ref
	deviceOpen            func(device ref, options uint32) uint32
	deviceClose           func(device ref, options uint32) uint32
	deviceSetReport       func(device ref, kind uint32, id int, report *byte, length int) uint32
	deviceOnReport        func(device ref, buffer *byte, length int, callback, context uintptr)
	deviceOnRemoval       func(device ref, callback, context uintptr)
	deviceSchedule        func(device, loop, mode ref)
	deviceUnschedule      func(device, loop, mode ref)
	onReportC, onRemovalC uintptr
)

// load binds the functions above, once.
var load = sync.OnceValue(func() error {
	cf, err := purego.Dlopen(coreFoundationPath, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return fmt.Errorf("loading CoreFoundation: %w", err)
	}

	io, err := purego.Dlopen(ioKitPath, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return fmt.Errorf("loading IOKit: %w", err)
	}

	for name, fn := range map[string]any{
		"CFRelease":                 &cfRelease,
		"CFStringCreateWithCString": &cfStringCreate,
		"CFNumberCreate":            &cfNumberCreate,
		"CFNumberGetValue":          &cfNumberGetValue,
		"CFDictionaryCreateMutable": &cfDictionaryCreate,
		"CFDictionarySetValue":      &cfDictionarySetValue,
		"CFSetGetCount":             &cfSetGetCount,
		"CFSetGetValues":            &cfSetGetValues,
		"CFRunLoopGetCurrent":       &cfRunLoopGetCurrent,
		"CFRunLoopRunInMode":        &cfRunLoopRunInMode,
	} {
		purego.RegisterLibFunc(fn, cf, name)
	}

	for name, fn := range map[string]any{
		"IOHIDManagerCreate":                     &managerCreate,
		"IOHIDManagerSetDeviceMatching":          &managerSetMatching,
		"IOHIDManagerCopyDevices":                &managerCopyDevices,
		"IOHIDDeviceGetService":                  &deviceGetService,
		"IOHIDDeviceCreate":                      &deviceCreate,
		"IOHIDDeviceGetProperty":                 &deviceGetProperty,
		"IOHIDDeviceOpen":                        &deviceOpen,
		"IOHIDDeviceClose":                       &deviceClose,
		"IOHIDDeviceSetReport":                   &deviceSetReport,
		"IOHIDDeviceRegisterInputReportCallback": &deviceOnReport,
		"IOHIDDeviceRegisterRemovalCallback":     &deviceOnRemoval,
		"IOHIDDeviceScheduleWithRunLoop":         &deviceSchedule,
		"IOHIDDeviceUnscheduleFromRunLoop":       &deviceUnschedule,
	} {
		purego.RegisterLibFunc(fn, io, name)
	}

	var mode uintptr
	for name, address := range map[string]*uintptr{
		"kCFTypeDictionaryKeyCallBacks":   &keyCallbacks,
		"kCFTypeDictionaryValueCallBacks": &valueCallbacks,
		"kCFRunLoopDefaultMode":           &mode,
	} {
		if *address, err = purego.Dlsym(cf, name); err != nil {
			return fmt.Errorf("loading CoreFoundation: %w", err)
		}
	}

	// the mode is a variable that holds a string, the other two are used by address
	defaultMode = **(**ref)(unsafe.Pointer(&mode)) //nolint:gosec // reads the variable
	onReportC, onRemovalC = purego.NewCallback(onReport), purego.NewCallback(onRemoval)

	return nil
})

// find returns the cable at path, or the first supported one.
func find(path string) (*location, error) {
	if err := load(); err != nil {
		return nil, err
	}

	for _, c := range chips {
		if l := findChip(c, path); l != nil {
			return l, nil
		}
	}

	return nil, notFound(path)
}

// findChip asks only for the devices of this chip. Looking at keyboards would make
// macOS ask the user for a permission.
func findChip(c chip, path string) *location {
	matching := cfDictionaryCreate(0, 0, keyCallbacks, valueCallbacks)
	defer cfRelease(matching)
	for name, id := range map[string]uint32{"VendorID": c.vendor, "ProductID": c.product} {
		v := int32(id) //nolint:gosec // 16 bits
		key, value := cfStringCreate(0, name, encodingUTF8), cfNumberCreate(0, numberSInt32, &v)
		cfDictionarySetValue(matching, key, value)
		cfRelease(key)
		cfRelease(value)
	}

	manager := managerCreate(0, 0)
	if manager == 0 {
		return nil
	}
	defer cfRelease(manager)

	managerSetMatching(manager, matching)
	set := managerCopyDevices(manager)
	if set == 0 {
		return nil
	}
	defer cfRelease(set)

	n := cfSetGetCount(set)
	if n == 0 {
		return nil
	}

	found := make([]ref, n)
	cfSetGetValues(set, &found[0])
	for _, d := range found {
		at := usbLocation(d)
		if path != "" && path != at {
			continue
		}

		// d goes away with the manager, so make an object of our own
		own := deviceCreate(0, deviceGetService(d))
		if own == 0 {
			continue
		}

		return &location{chip: c, path: at, open: func() (device, error) { return openIOKit(own) }}
	}

	return nil
}

// usbLocation names the USB port a device is on, "usb-01100000".
func usbLocation(d ref) string {
	key := cfStringCreate(0, "LocationID", encodingUTF8)
	defer cfRelease(key)
	var id int32
	if number := deviceGetProperty(d, key); number != 0 {
		cfNumberGetValue(number, numberSInt32, &id)
	}

	return fmt.Sprintf("usb-%08x", uint32(id)) //nolint:gosec // the bits are the ID
}

// ioKit is an open device. Its callbacks run on a thread of its own, in run.
type ioKit struct {
	id      uintptr // what the callbacks get
	buffer  [maxReport]byte
	reports chan []byte
	gone    chan struct{} // closed when the device is unplugged
	done    chan struct{} // closed by Close
	ended   chan struct{} // closed when the thread has let go of the device
	unplug  func()
	stop    func()

	mu     sync.Mutex // held while ref is in use outside the thread
	ref    ref
	closed bool
}

// The callbacks get a number and not a Go pointer, which C must not keep.
var (
	openDevices sync.Map // id to *ioKit
	lastID      atomic.Uintptr
)

// openIOKit opens a device object and takes it over.
func openIOKit(object ref) (device, error) {
	d := &ioKit{
		ref: object,
		id:  lastID.Add(1), reports: make(chan []byte, 256),
		gone: make(chan struct{}), done: make(chan struct{}), ended: make(chan struct{}),
	}
	d.unplug = sync.OnceFunc(func() { close(d.gone) })
	d.stop = sync.OnceFunc(func() { close(d.done) })
	opened := make(chan error)
	go d.run(opened)
	if err := <-opened; err != nil {
		return nil, err
	}

	return d, nil
}

// run opens the device and serves its callbacks until Close or an unplug.
func (d *ioKit) run(opened chan<- error) {
	// a run loop belongs to its thread
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(d.ended)
	defer d.release()

	if status := deviceOpen(d.ref, 0); status != ioSuccess {
		opened <- ioError(status)

		return
	}

	openDevices.Store(d.id, d)
	defer openDevices.Delete(d.id)

	// IOKit keeps the address of the buffer
	var pin runtime.Pinner
	pin.Pin(&d.buffer[0])
	defer pin.Unpin()

	loop := cfRunLoopGetCurrent()
	deviceOnReport(d.ref, &d.buffer[0], len(d.buffer), onReportC, d.id)
	deviceOnRemoval(d.ref, onRemovalC, d.id)
	deviceSchedule(d.ref, loop, defaultMode)
	opened <- nil

	for d.running() {
		if cfRunLoopRunInMode(defaultMode, loopSlice, false) == runLoopFinished {
			d.unplug()
		}
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	deviceUnschedule(d.ref, loop, defaultMode)
	deviceOnReport(d.ref, &d.buffer[0], len(d.buffer), 0, 0)
	deviceOnRemoval(d.ref, 0, 0)
	deviceClose(d.ref, 0)
}

func (d *ioKit) running() bool {
	select {
	case <-d.done:
		return false
	case <-d.gone:
		return false
	default:
		return true
	}
}

// release drops the device, no call may use it afterwards.
func (d *ioKit) release() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	cfRelease(d.ref)
}

// onReport is an IOHIDReportCallback. The report is in the buffer of the device.
func onReport(context uintptr, result uint32, _ ref, _, _ uint32, _ uintptr, length int) {
	v, ok := openDevices.Load(context)
	if !ok || result != ioSuccess {
		return
	}

	d, _ := v.(*ioKit)
	report := append([]byte(nil), d.buffer[:min(max(length, 0), len(d.buffer))]...)
	select {
	case d.reports <- report:
	case <-d.done:
	}
}

// onRemoval is an IOHIDCallback.
func onRemoval(context uintptr, _ uint32, _ ref) {
	if v, ok := openDevices.Load(context); ok {
		d, _ := v.(*ioKit)
		d.unplug()
	}
}

// Read returns the next input report.
func (d *ioKit) Read(b []byte) (int, error) {
	select {
	case report := <-d.reports:
		return copy(b, report), nil
	case <-d.done:
		return 0, os.ErrClosed
	case <-d.gone:
		return 0, errors.New("the cable was unplugged")
	}
}

// Write sends an output report.
func (d *ioKit) Write(report []byte) (int, error) {
	if err := d.send(reportOutput, report); err != nil {
		return 0, err
	}

	return len(report), nil
}

// SetFeature sends a feature report.
func (d *ioKit) SetFeature(report []byte) error {
	if err := d.send(reportFeature, report); err != nil {
		return fmt.Errorf("feature report: %w", err)
	}

	return nil
}

func (d *ioKit) send(kind uint32, report []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return os.ErrClosed
	}

	id := int(report[0])
	if id == 0 {
		report = report[1:] // an unnumbered report goes without the zero
	}

	if status := deviceSetReport(d.ref, kind, id, &report[0], len(report)); status != ioSuccess {
		return ioError(status)
	}

	return nil
}

// Close closes the device and waits until nothing uses it.
func (d *ioKit) Close() error {
	d.stop()
	<-d.ended

	return nil
}

// ioError describes a failed call.
func ioError(status uint32) error {
	switch status {
	case ioNotPermitted, ioNotPrivileged:
		return fmt.Errorf("macOS refused it: %w", fs.ErrPermission)
	case ioExclusiveAccess:
		return errors.New("another program is using it")
	}

	return fmt.Errorf("IOKit error 0x%08X", status)
}
