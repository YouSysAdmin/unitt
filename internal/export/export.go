// Package export downloads the memory of a meter into CSV files.
package export

import (
	"context"
	"fmt"

	"unitt/internal/csvlog"
	"unitt/internal/dmm"
)

// Exporter writes the files of one meter to a directory.
type Exporter struct {
	Memory dmm.Memory
	Ask    dmm.Ask
	Model  string
	Dir    string
}

// Record downloads a recording and returns the path of its file. An existing
// file is left alone and reported as fs.ErrExist.
func (e Exporter) Record(ctx context.Context, r dmm.Record, progress func(done int)) (string, error) {
	samples, err := e.Memory.Samples(ctx, e.Ask, r, progress)
	if err != nil {
		return "", fmt.Errorf("downloading: %w", err)
	}

	path, err := csvlog.WriteRecord(e.Dir, e.Model, r, samples)
	if err != nil {
		return "", fmt.Errorf("saving %s: %w", r.Name, err)
	}

	return path, nil
}

// Saved downloads the saved readings and returns the path of their file.
func (e Exporter) Saved(ctx context.Context, progress func(done int)) (string, error) {
	saved, err := e.Memory.Saved(ctx, e.Ask, progress)
	if err != nil {
		return "", fmt.Errorf("downloading: %w", err)
	}

	path, err := csvlog.WriteSaved(e.Dir, e.Model, saved)
	if err != nil {
		return "", fmt.Errorf("saving the readings: %w", err)
	}

	return path, nil
}
