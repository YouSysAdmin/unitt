// Command unitt is a terminal interface for UNI-T multimeters.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/signal"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"unitt/internal/dmm"
	"unitt/internal/export"
	"unitt/internal/hid"
	"unitt/internal/meter"
	"unitt/internal/theme"
	"unitt/internal/tui"
	"unitt/internal/ut181a"
	"unitt/internal/ut61plus"
)

// model is a supported multimeter. A new one needs a dmm.Protocol and an entry
// in models.
type model struct {
	protocol dmm.Protocol
	sim      func() meter.Port // nil when there is no simulator
}

var models = map[string]model{
	"ut181a": {protocol: ut181a.Protocol{}, sim: func() meter.Port { return ut181a.NewSim() }},
	"ut61b+": {protocol: ut61plus.UT61B, sim: func() meter.Port { return ut61plus.UT61B.NewSim() }},
	"ut61d+": {protocol: ut61plus.UT61D, sim: func() meter.Port { return ut61plus.UT61D.NewSim() }},
	"ut61e+": {protocol: ut61plus.UT61E, sim: func() meter.Port { return ut61plus.UT61E.NewSim() }},
}

const defaultModel = "ut181a"

// revision is set by the release build.
var revision string

type options struct {
	version  bool
	model    string
	demo     bool
	device   string
	print    bool
	raw      bool
	count    int
	download bool
	theme    string
	dir      string
	interval time.Duration
}

func main() {
	var o options
	flag.StringVar(&o.model, "model", defaultModel, "multimeter: "+strings.Join(slices.Sorted(maps.Keys(models)), ", "))
	flag.BoolVar(&o.demo, "demo", false, "use a simulated meter")
	flag.StringVar(&o.device, "device", "", "cable to open, as the program shows it, such as /dev/hidraw2 (default: find it)")
	flag.BoolVar(&o.print, "print", false, "print measurements as lines instead of starting the interface")
	flag.BoolVar(&o.raw, "raw", false, "with -print, add the packet bytes")
	flag.IntVar(&o.count, "n", 0, "with -print, stop after this many measurements")
	flag.BoolVar(&o.download, "download", false, "save all recordings and saved readings of the meter as CSV, then exit")
	flag.StringVar(&o.theme, "theme", theme.Default, "color theme")
	flag.StringVar(&o.dir, "dir", ".", "directory for CSV files")
	flag.DurationVar(&o.interval, "interval", 500*time.Millisecond, "time between CSV rows")
	flag.BoolVar(&o.version, "version", false, "print the version")
	flag.Parse()

	if err := run(o); err != nil {
		fmt.Fprintln(os.Stderr, "unitt:", err)
		os.Exit(1)
	}
}

// version is the revision of a release build, otherwise what go install recorded.
func version(revision string, info *debug.BuildInfo) string {
	switch {
	case revision != "":
		return revision
	case info != nil && info.Main.Version != "":
		return info.Main.Version
	}

	return "unknown"
}

func run(o options) error {
	if o.version {
		info, _ := debug.ReadBuildInfo()
		fmt.Println("unitt", version(revision, info))

		return nil
	}

	mm, ok := models[strings.ToLower(o.model)]
	if !ok {
		return fmt.Errorf("unknown model %q", o.model)
	}

	if o.demo && mm.sim == nil {
		return fmt.Errorf("%s has no simulator", mm.protocol.Model())
	}

	th, err := theme.Load(o.theme)
	if err != nil {
		return err //nolint:wrapcheck // says it all
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)

	client := meter.New(mm.protocol, func() (meter.Port, error) {
		if o.demo {
			return mm.sim(), nil
		}

		return hid.Open(o.device)
	})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		client.Run(ctx)
	}()

	// let the session stop the stream before the program ends
	defer func() {
		cancel()
		select {
		case <-finished:
		case <-time.After(2 * time.Second):
		}
	}()

	if o.print {
		printEvents(client.Events(), o)

		return nil
	}

	if o.download {
		return download(ctx, client, mm.protocol, o.dir)
	}

	model := tui.New(ctx, client, tui.Options{Protocol: mm.protocol, Theme: th, LogDir: o.dir, LogInterval: o.interval})
	_, runErr := tea.NewProgram(model, tea.WithAltScreen(), tea.WithContext(ctx)).Run()
	if err := model.Close(); err != nil {
		return err //nolint:wrapcheck // names the log
	}

	if runErr != nil && ctx.Err() == nil {
		return fmt.Errorf("running the interface: %w", runErr)
	}

	return nil
}

// download saves everything in the meter's memory. Files from an earlier download
// are left alone.
func download(ctx context.Context, client *meter.Client, protocol dmm.Protocol, dir string) error {
	mem, ok := protocol.(dmm.Memory)
	if !ok {
		return fmt.Errorf("%s has no memory to download", protocol.Model())
	}

	if err := waitConnected(client.Events()); err != nil {
		return err
	}

	// keep the stream flowing, its readings are not needed
	go func() {
		for range client.Events() { // drained on purpose
		}
	}()

	records, err := mem.Records(ctx, client.Ask)
	if err != nil {
		return err //nolint:wrapcheck // says what failed
	}

	saved, err := mem.SavedCount(ctx, client.Ask)
	if err != nil {
		return err //nolint:wrapcheck // says what failed
	}

	fmt.Printf("%d recordings, %d saved readings\n", len(records), saved)
	e := export.Exporter{Memory: mem, Ask: client.Ask, Model: protocol.Model(), Dir: dir}
	report := func(path string, err error) error {
		var exists *fs.PathError
		if errors.Is(err, fs.ErrExist) && errors.As(err, &exists) {
			fmt.Println(exists.Path, "(already there)")

			return nil
		}

		if err == nil {
			fmt.Println(path)
		}

		return err
	}

	quiet := func(int) {}
	for _, r := range records {
		if err := report(e.Record(ctx, r, quiet)); err != nil {
			return err
		}
	}

	if saved == 0 {
		return nil
	}

	return report(e.Saved(ctx, quiet))
}

// waitConnected returns once the meter sends readings, or with the reason why it
// does not.
func waitConnected(events <-chan meter.Event) error {
	const patience = 10 * time.Second
	timeout := time.After(patience)
	reason := errors.New("the meter is silent")
	for {
		select {
		case e, ok := <-events:
			switch {
			case !ok:
				return context.Canceled
			case e.State == meter.Connected:
				return nil
			case e.Err != nil:
				reason = e.Err
			}
		case <-timeout:
			return reason
		}
	}
}

// printEvents writes measurements to stdout and connection changes to stderr.
func printEvents(events <-chan meter.Event, o options) {
	printed := 0
	for e := range events {
		if e.Reading == nil {
			if e.Err != nil {
				fmt.Fprintln(os.Stderr, "unitt:", e.Err)
			} else {
				fmt.Fprintln(os.Stderr, "unitt:", e.Cable+", waiting for the meter")
			}

			if e.Raw == nil {
				continue
			}
		}

		if e.Reading != nil {
			fields := make([]string, 0, 3+len(e.Reading.Aux))
			fields = append(fields, e.Time.Format("15:04:05.000"), e.Reading.Mode, e.Reading.Main.String())
			if e.Reading.LeadError {
				fields = append(fields, "LEAD ERROR")
			}

			for _, a := range e.Reading.Aux {
				fields = append(fields, a.Label+" "+a.Value.String())
			}

			fmt.Println(strings.Join(fields, "  "))
		}

		if o.raw {
			fmt.Printf("  % X\n", e.Raw)
		}

		printed++
		if printed == o.count {
			return
		}
	}
}
