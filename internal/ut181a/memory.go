package ut181a

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"unitt/internal/dmm"
)

const (
	typeSaved      = 0x03
	typeRecordInfo = 0x04
	typeRecordData = 0x05
	typeCount      = 0x72

	cmdSaved       = 0x07
	cmdSavedCount  = 0x08
	cmdRecordInfo  = 0x0C
	cmdRecordData  = 0x0D
	cmdRecordCount = 0x0E

	recordNameLen = 11
	sampleLen     = 9
	// savedHeader is the packet type and the timestamp before a saved reading.
	savedHeader = 5
)

var (
	_ dmm.Memory = Protocol{}

	errBadReply = errors.New("the meter sent a malformed reply")
	errBusy     = errors.New("the meter does not open its memory now, a running recording has to be stopped first")
)

func isType(t byte) func([]byte) bool { return func(raw []byte) bool { return raw[0] == t } }

// index builds a command with a 1-based index argument.
func index(cmd byte, i int) []byte {
	return binary.LittleEndian.AppendUint16([]byte{cmd}, uint16(i)) //nolint:gosec // counts come as 16 bits
}

// count asks for the number of stored items.
func count(ctx context.Context, ask dmm.Ask, cmd byte) (int, error) {
	raw, err := ask(ctx, encode([]byte{cmd}), func(raw []byte) bool { return len(raw) >= 4 && raw[0] == typeCount && raw[1] == cmd })
	if errors.Is(err, dmm.ErrRejected) {
		return 0, errBusy
	}

	if err != nil {
		return 0, err
	}

	return int(binary.LittleEndian.Uint16(raw[2:])), nil
}

// Records lists the recordings.
func (Protocol) Records(ctx context.Context, ask dmm.Ask) ([]dmm.Record, error) {
	n, err := count(ctx, ask, cmdRecordCount)
	if err != nil {
		return nil, fmt.Errorf("counting recordings: %w", err)
	}

	records := make([]dmm.Record, 0, n)
	for i := 1; i <= n; i++ {
		raw, err := ask(ctx, encode(index(cmdRecordInfo, i)), isType(typeRecordInfo))
		if err != nil {
			return nil, fmt.Errorf("reading recording %d: %w", i, err)
		}

		rec, err := parseRecord(raw)
		if err != nil {
			return nil, fmt.Errorf("reading recording %d: %w", i, err)
		}

		rec.Index = i
		records = append(records, rec)
	}

	return records, nil
}

// Samples downloads a recording in the chunks the meter offers.
func (Protocol) Samples(ctx context.Context, ask dmm.Ask, r dmm.Record, progress func(int)) ([]dmm.Sample, error) {
	var samples []dmm.Sample
	for len(samples) < r.Samples {
		cmd := binary.LittleEndian.AppendUint32(index(cmdRecordData, r.Index), uint32(len(samples)+1)) //nolint:gosec // far below 32 bits
		raw, err := ask(ctx, encode(cmd), isType(typeRecordData))
		if err != nil {
			return nil, fmt.Errorf("reading samples of %s: %w", r.Name, err)
		}

		chunk, err := parseSamples(raw, r.Avg.Unit)
		if err != nil {
			return nil, fmt.Errorf("reading samples of %s: %w", r.Name, err)
		}

		if len(chunk) == 0 {
			return nil, fmt.Errorf("%s ended after %d of %d samples", r.Name, len(samples), r.Samples)
		}

		samples = append(samples, chunk...)
		progress(len(samples))
	}

	return samples, nil
}

// SavedCount counts the saved readings.
func (Protocol) SavedCount(ctx context.Context, ask dmm.Ask) (int, error) {
	n, err := count(ctx, ask, cmdSavedCount)
	if err != nil {
		return 0, fmt.Errorf("counting saved readings: %w", err)
	}

	return n, nil
}

// Saved downloads the saved readings.
func (p Protocol) Saved(ctx context.Context, ask dmm.Ask, progress func(int)) ([]dmm.SavedReading, error) {
	n, err := p.SavedCount(ctx, ask)
	if err != nil {
		return nil, err
	}

	saved := make([]dmm.SavedReading, 0, n)
	for i := 1; i <= n; i++ {
		raw, err := ask(ctx, encode(index(cmdSaved, i)), isType(typeSaved))
		if err != nil {
			return nil, fmt.Errorf("reading saved reading %d: %w", i, err)
		}

		if len(raw) <= savedHeader {
			return nil, fmt.Errorf("reading saved reading %d: %w", i, errBadReply)
		}

		// what follows the timestamp is a measurement packet without its type
		reading, err := parseMeasurement(raw[savedHeader-1:])
		if err != nil {
			return nil, fmt.Errorf("reading saved reading %d: %w", i, err)
		}

		saved = append(saved, dmm.SavedReading{Time: parseTime(binary.LittleEndian.Uint32(raw[1:])), Reading: reading})
		progress(i)
	}

	return saved, nil
}

func parseRecord(raw []byte) (dmm.Record, error) {
	r := &reader{b: raw[1:]}
	name, _, _ := bytes.Cut(r.take(recordNameLen), []byte{0})
	unit := r.unit()
	rec := dmm.Record{
		Name:     printable(name),
		Interval: time.Duration(binary.LittleEndian.Uint16(r.take(2))) * time.Second,
		Duration: r.seconds(),
		Samples:  int(r.uint32()),
		Max:      r.short(),
		Avg:      r.short(),
		Min:      r.short(),
		Start:    parseTime(r.uint32()),
	}
	rec.Max.Unit, rec.Avg.Unit, rec.Min.Unit = unit, unit, unit

	return rec, r.err
}

func parseSamples(raw []byte, unit dmm.Unit) ([]dmm.Sample, error) {
	if len(raw) < 2 || len(raw) < 2+int(raw[1])*sampleLen {
		return nil, errBadReply
	}

	r := &reader{b: raw[2:]}
	samples := make([]dmm.Sample, raw[1])
	for i := range samples {
		samples[i].Value = r.short()
		samples[i].Value.Unit = unit
		samples[i].Time = parseTime(r.uint32())
	}

	return samples, r.err
}

// printable drops everything but printable ASCII, the meter allows nothing else.
func printable(b []byte) string {
	out := make([]byte, 0, len(b))
	for _, c := range b {
		if c >= 0x20 && c < 0x7F {
			out = append(out, c)
		}
	}

	return string(out)
}

// parseTime unpacks a timestamp: six bits of year since 2000, four of month, five
// of day, five of hour, six of minute, six of second, from the lowest bit up. The
// meter knows no time zone, so it is taken as local time.
func parseTime(v uint32) time.Time {
	bits := func(shift, width uint32) int { return int(v >> shift & (1<<width - 1)) }

	return time.Date(2000+bits(0, 6), time.Month(bits(6, 4)), bits(10, 5), bits(15, 5), bits(20, 6), bits(26, 6), 0, time.Local)
}
