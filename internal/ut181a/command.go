package ut181a

import "encoding/binary"

// Packet types the meter sends, the first payload byte.
const (
	typeReply       = 0x01
	typeMeasurement = 0x02
)

// Command codes, the first payload byte of a frame sent to the meter.
const (
	cmdSetMode   = 0x01
	cmdSetRange  = 0x02
	cmdSetMinMax = 0x04
	cmdMonitor   = 0x05
	cmdHold      = 0x12
)

// holdKey is the code of the HOLD button, the argument of cmdHold.
const holdKey = 0x5A

// setMode selects a measurement mode. The meter only moves within the function
// family its dial is on.
func setMode(m mode) []byte {
	return binary.LittleEndian.AppendUint16([]byte{cmdSetMode}, uint16(m))
}

// setRange selects a range, 1-based. 0 is auto.
func setRange(r byte) []byte { return []byte{cmdSetRange, r} }

// setMinMax turns the meter's MIN/MAX mode on or off.
func setMinMax(on bool) []byte { return []byte{cmdSetMinMax, flag(on)} }

// monitor starts or stops the measurement stream.
func monitor(on bool) []byte { return []byte{cmdMonitor, flag(on)} }

// toggleHold presses the HOLD button.
func toggleHold() []byte { return []byte{cmdHold, holdKey} }

// parseReply reads a command reply. ok tells whether the meter accepted the
// command, valid whether the payload is a reply at all.
func parseReply(payload []byte) (ok, valid bool) {
	if len(payload) < 3 || payload[0] != typeReply {
		return false, false
	}

	switch string(payload[1:3]) {
	case "OK":
		return true, true
	case "ER":
		return false, true
	}

	return false, false
}

func flag(on bool) byte {
	if on {
		return 1
	}

	return 0
}
