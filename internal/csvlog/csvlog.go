// Package csvlog writes measurements to a CSV file.
package csvlog

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"unitt/internal/dmm"
)

const (
	auxColumns = 3
	timeFormat = "2006-01-02T15:04:05.000Z07:00"
	nameFormat = "20060102-150405"
)

// Log is an open CSV file. Every row is flushed, so a crash loses nothing.
type Log struct {
	file     *os.File
	w        *csv.Writer
	interval time.Duration
	next     time.Time // when the next row is due
	rows     int
}

// Create opens a new file named after the model and the time in dir and writes the header.
// One row is written per interval.
func Create(dir, model string, interval time.Duration, now time.Time) (*Log, error) {
	path := filepath.Join(dir, strings.ToLower(model)+"-"+now.Format(nameFormat)+".csv")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // measurements are not secret
	if err != nil {
		return nil, fmt.Errorf("creating the log: %w", err)
	}

	l := &Log{file: file, w: csv.NewWriter(file), interval: interval}
	if err := l.write(append(header(), "comp", "comp_result")); err != nil {
		_ = file.Close()

		return nil, err
	}

	return l, nil
}

// Path is the name of the file.
func (l *Log) Path() string { return l.file.Name() }

// Rows is the number of measurements written.
func (l *Log) Rows() int { return l.rows }

// Comparison is how a reading did against the limits set in the program. Both
// are empty when there are none.
type Comparison struct {
	Limits  string
	Verdict string
}

// Add writes a measurement, unless the next row is not due yet or the meter has no reading. An overload is written as OL with no base value.
func (l *Log) Add(t time.Time, m *dmm.Reading, c Comparison) error {
	if m.Main.Blank() || t.Before(l.next) {
		return nil
	}

	if err := l.write(append(readingRow(t, m), c.Limits, c.Verdict)); err != nil {
		return err
	}

	// step from the due time, so that jitter in the readings does not add up
	l.next = l.next.Add(l.interval)
	if !l.next.After(t) {
		l.next = t.Add(l.interval)
	}

	l.rows++

	return nil
}

// Close closes the file.
func (l *Log) Close() error {
	if err := l.file.Close(); err != nil {
		return fmt.Errorf("closing the log: %w", err)
	}

	return nil
}

func (l *Log) write(row []string) error {
	_ = l.w.Write(row) // kept by the writer, Error returns it
	l.w.Flush()
	if err := l.w.Error(); err != nil {
		return fmt.Errorf("writing the log: %w", err)
	}

	return nil
}

// header names the columns of readingRow.
func header() []string {
	h := make([]string, 0, 8+3*auxColumns)
	h = append(h, "time", "mode", "range", "hold", "value", "unit", "base_value", "base_unit")
	for i := range auxColumns {
		n := "aux" + strconv.Itoa(i+1)
		h = append(h, n+"_name", n+"_value", n+"_unit")
	}

	return h
}

func readingRow(t time.Time, m *dmm.Reading) []string {
	row := make([]string, 0, 8+3*auxColumns)
	row = append(row, t.Format(timeFormat), m.Mode, m.Range, strconv.FormatBool(m.Hold))
	row = append(row, valueColumns(m.Main)...)
	for i := range auxColumns {
		if i < len(m.Aux) {
			row = append(row, m.Aux[i].Label, m.Aux[i].Value.Text(), m.Aux[i].Value.Unit.String())
		} else {
			row = append(row, "", "", "")
		}
	}

	return row
}

// valueColumns is the value as shown with its unit, then in the unprefixed unit.
func valueColumns(v dmm.Value) []string {
	base := ""
	if v.Valid() {
		base = strconv.FormatFloat(v.Base(), 'g', 7, 64)
	}

	return []string{v.Text(), v.Unit.String(), base, dmm.Unit{Base: v.Unit.Base, Coupling: v.Unit.Coupling}.String()}
}
