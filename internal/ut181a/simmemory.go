package ut181a

import (
	"encoding/binary"
	"math"
	"time"
)

// The simulated memory: a short recording, one that takes several chunks, and
// two saved readings.
var simRecords = []struct {
	name    string
	samples int
}{{"SHORT", 3}, {"LONG", 600}}

const (
	simSaved     = 2
	simChunk     = 250
	simPrecision = 0x30
)

var simEpoch = time.Date(2027, 1, 1, 12, 0, 0, 0, time.Local)

func packTime(t time.Time) uint32 {
	//nolint:gosec // every field is in range
	return uint32(t.Year()-2000) | uint32(t.Month())<<6 | uint32(t.Day())<<10 |
		uint32(t.Hour())<<15 | uint32(t.Minute())<<20 | uint32(t.Second())<<26
}

func appendShort(p []byte, v float64) []byte {
	return append(binary.LittleEndian.AppendUint32(p, math.Float32bits(float32(v))), simPrecision)
}

// memoryReply answers the commands that read the memory, nil for any other one
// and for an index that does not exist.
func memoryReply(p []byte) []byte {
	le := binary.LittleEndian
	arg := 0
	if len(p) >= 3 {
		arg = int(le.Uint16(p[1:]))
	}

	switch p[0] {
	case cmdRecordCount:
		return []byte{typeCount, p[0], byte(len(simRecords)), 0} //nolint:gosec // two of them
	case cmdSavedCount:
		return []byte{typeCount, p[0], simSaved, 0}
	case cmdSaved:
		if arg < 1 || arg > simSaved {
			return nil
		}

		out := le.AppendUint32([]byte{typeSaved}, packTime(simEpoch.Add(time.Duration(arg)*time.Minute)))
		out = append(out, 0, 0, 0x11, 0x31, 2)

		return append(appendShort(out, float64(arg)), "VDC\x00\x00\x00\x00\x00"...)
	}

	if arg < 1 || arg > len(simRecords) {
		return nil
	}

	rec := simRecords[arg-1]
	switch p[0] {
	case cmdRecordInfo:
		out := append([]byte{typeRecordInfo}, rec.name...)
		out = append(out, make([]byte, recordNameLen-len(rec.name))...)
		out = append(out, "VDC\x00\x00\x00\x00\x00\x01\x00"...)
		n := uint32(rec.samples) //nolint:gosec // small
		out = le.AppendUint32(le.AppendUint32(out, n), n)
		out = appendShort(appendShort(appendShort(out, 13), 12), 11)

		return le.AppendUint32(out, packTime(simEpoch))
	case cmdRecordData:
		if len(p) < 7 {
			return nil
		}

		first := int(le.Uint32(p[3:])) - 1
		n := max(min(rec.samples-first, simChunk), 0)
		out := []byte{typeRecordData, byte(n)}
		for i := first; i < first+n; i++ {
			out = appendShort(out, 12+math.Sin(float64(i)/20))
			out = le.AppendUint32(out, packTime(simEpoch.Add(time.Duration(i)*time.Second)))
		}

		return out
	}

	return nil
}
