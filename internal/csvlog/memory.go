package csvlog

import (
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"unitt/internal/dmm"
)

// WriteRecord saves a downloaded recording. The file is named after the model,
// the recording and its start, an existing one is not overwritten.
func WriteRecord(dir, model string, r dmm.Record, samples []dmm.Sample) (string, error) {
	rows := make([][]string, 0, len(samples)+1)
	rows = append(rows, []string{"time", "value", "unit", "base_value", "base_unit"})
	for _, s := range samples {
		rows = append(rows, append([]string{s.Time.Format(timeFormat)}, valueColumns(s.Value)...))
	}

	return writeFile(dir, model, "rec-"+safeName(r.Name), r.Start, rows)
}

// WriteSaved saves the readings stored by hand. The file is named after the last
// one, so a download after saving more of them gets a new file.
func WriteSaved(dir, model string, saved []dmm.SavedReading) (string, error) {
	rows := make([][]string, 0, len(saved)+1)
	rows = append(rows, header())
	var last time.Time
	for _, s := range saved {
		rows = append(rows, readingRow(s.Time, s.Reading))
		last = s.Time
	}

	return writeFile(dir, model, "saved", last, rows)
}

func writeFile(dir, model, kind string, t time.Time, rows [][]string) (path string, err error) {
	path = filepath.Join(dir, strings.ToLower(model)+"-"+kind+"-"+t.Format(nameFormat)+".csv")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // measurements are not secret
	if err != nil {
		return "", fmt.Errorf("creating the file: %w", err)
	}

	// WriteAll flushes. A partial file would block the next try, so drop it.
	if err := errors.Join(csv.NewWriter(file).WriteAll(rows), file.Close()); err != nil {
		return "", errors.Join(fmt.Errorf("writing %s: %w", path, err), os.Remove(path))
	}

	return path, nil
}

// safeName keeps what is harmless in a file name. The name comes from the meter.
func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			return r
		}

		return '_'
	}, s)
}
