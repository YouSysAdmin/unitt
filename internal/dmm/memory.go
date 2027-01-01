package dmm

import (
	"context"
	"errors"
	"time"
)

// ErrRejected means that the meter refused a command.
var ErrRejected = errors.New("the meter rejected the command")

// Ask sends a command and returns the first packet match accepts. Live readings
// are not offered to match. A refusal is ErrRejected.
type Ask func(ctx context.Context, command []byte, match func(raw []byte) bool) ([]byte, error)

// Memory is implemented by a Protocol whose meter stores readings that can be
// downloaded. Nothing in it changes the memory.
type Memory interface {
	// Records lists the recordings.
	Records(ctx context.Context, ask Ask) ([]Record, error)
	// Samples downloads a recording. progress gets the number of samples so far.
	Samples(ctx context.Context, ask Ask, r Record, progress func(done int)) ([]Sample, error)
	// SavedCount is the number of single readings saved by hand.
	SavedCount(ctx context.Context, ask Ask) (int, error)
	// Saved downloads all of them.
	Saved(ctx context.Context, ask Ask, progress func(done int)) ([]SavedReading, error)
}

// Record describes a recording in the meter. Times are the meter's clock.
type Record struct {
	Index         int
	Name          string
	Start         time.Time
	Interval      time.Duration
	Duration      time.Duration
	Samples       int
	Max, Avg, Min Value
}

// Sample is one point of a recording.
type Sample struct {
	Time  time.Time
	Value Value
}

// SavedReading is a reading the user saved on the meter.
type SavedReading struct {
	Time    time.Time
	Reading *Reading
}
