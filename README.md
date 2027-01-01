# unitt

A terminal interface for UNI-T multimeters.

| System  | Cable                                        |
| ------- | -------------------------------------------- |
| Linux   | works                                        |
| macOS   | works                                        |
| Windows | not yet, only the simulated meters (`-demo`) |

| Meter                  | `-model`                     | Tested                                                                            |
| ---------------------- | ---------------------------- | --------------------------------------------------------------------------------- |
| UT181A                 | `ut181a` (default)           | on a real meter                                                                   |
| UT61B+, UT61D+, UT61E+ | `ut61b+`, `ut61d+`, `ut61e+` | **not on a real meter yet**, only against a simulator and packets others captured |

They connect over the USB cable with a CP2110 (older) or a CH9329 (UT-D09). The
UT61 models without the plus speak another protocol and do not work. The UT161B,
UT161D and UT161E speak the same one as their UT61 namesakes.

![Live reading of V DC with the graph and the session statistics](doc/live.png)

## What it does

- **Live**: the reading in large digits, a graph that scrolls back, and the minimum,
  average and maximum of the session.
- **Control** of the meter: mode, range, hold, relative and min/max.
- **CSV log** of the readings.
- **COMP**: PASS or FAIL by limits of your own, with every meter.
- **Rec** (UT181A): downloads the recordings of the meter, shows and saves them.
- **Warnings** the meter sends: high voltage, low battery, leads in the wrong jacks.

### COMP

Press `p`, choose what passes and type the limits. A plain number is in the base
unit, so `1` is 1 Ω and `4.7k` is 4.7 kΩ whatever the range is.

![Typing the limits of a COMP INNER comparison](doc/comp-form.png)

The verdict stands beside the reading, the line below counts how often it began to
fail. An overload always fails. The program compares by itself and ignores the COMP of
the meter, so both the limits and the result also go to the CSV log.

![A reading outside the limits with a large FAIL beside it](doc/comp.png)

### Rec

`tab` switches to the recordings in the memory of the UT181A. Choose one from the
list, and it is downloaded.

![The list of recordings in the meter](doc/rec-list.png)

The screen is the same as in Live. The arrows move the cursor over the samples, `+`
and `-` zoom, `s` saves the recording as CSV.

![A downloaded recording with the cursor on one of its samples](doc/rec.png)

### Wrong jacks

When the UT181A reports a lead error, the warning takes the place of the reading, as
on the meter. Nothing of it gets into the graph, the statistics or the log.

![The word LEAD in place of the digits and an explanation below](doc/lead-error.png)

### UT61+

The same interface for a meter that is asked for each reading. Here the UT61E+ shows
both parts of V AC+DC.

![UT61E+ in AC+DC mode, the AC part below the large digits](doc/ut61e.png)

The screenshots are of the simulated meters (`-demo`), except for the lead
error, which replays a packet from a real UT181A.

## Install

Homebrew, on macOS and Linux:

```sh
brew install --cask yousysadmin/apps/unitt
```

The install script, on macOS and Linux. It takes the release for your system, verifies
its checksum and puts the program in `~/.local/bin` (`-b DIR` picks another directory,
a trailing tag picks another version):

```sh
curl -sSfL https://raw.githubusercontent.com/YouSysAdmin/unitt/master/scripts/install.sh | sh
```

Or take the archive for your system from the
[releases](https://github.com/YouSysAdmin/unitt/releases): Linux and macOS, amd64 and
arm64. On Linux it also holds the udev rule that Setup needs.

## Setup

On Linux give your user access to the cable, then replug it. Homebrew and the install
script print these commands with the right path to the rule:

```sh
sudo install -m 644 udev/70-unitt.rules /etc/udev/rules.d/
sudo udevadm control --reload
```

macOS needs no driver. If it refuses access, allow your terminal in System Settings >
Privacy & Security > Input Monitoring and restart the terminal.

Then let the meter talk:

- UT181A: turn on SETUP > Communication. It resets every time the meter is turned off.
- UT61+: hold the USB/Hz key until the S icon shows.

## Use

No C compiler is needed, so the program for a Mac can be built on any system:

```sh
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o bin/unitt-darwin-arm64 ./cmd/unitt
```

```sh
go build -o bin/unitt ./cmd/unitt
bin/unitt                 # the interface
bin/unitt -model ut61e+   # another meter
bin/unitt -demo           # a simulated meter
bin/unitt -print -n 10    # ten readings as lines, -raw adds the packets
bin/unitt -download       # save all recordings and saved readings as CSV
bin/unitt -h              # all options
```

| Key             |                                                                       |
| --------------- | --------------------------------------------------------------------- |
| `m` `r` `a`     | mode, range, auto range                                               |
| `h` `x`         | hold, min/max                                                         |
| `e` `E`         | relative, end relative. On the UT181A `e` again takes a new reference |
| `p`             | COMP                                                                  |
| `l`             | start or stop the CSV log                                             |
| `c`             | clear the graph and the statistics                                    |
| `←` `→` `+` `-` | scroll and scale the graph                                            |
| `tab`           | Live or Rec                                                           |
| `t` `?` `q`     | theme, help, quit                                                     |

CSV files go to the current directory, or to the one given with `-dir`.
Downloading never deletes anything from the meter.

The keys also work on a Cyrillic layout. The program can only switch modes at the
current dial position. The UT61+ has no command for a certain mode or range, so its
menus press the SELECT, Hz/% and RANGE keys instead.

## Adding a multimeter

1. Write a package that implements `dmm.Protocol` (`internal/dmm/dmm.go`):
   commands, a stream decoder and the list of what can be controlled. Implement
   `dmm.Memory` too if the meter stores readings.
   `internal/ut181a` is the example of a meter that streams, `internal/ut61plus`
   of one that is asked for each reading.
2. Add it to `models` in `cmd/unitt/main.go`.
3. If it uses another cable chip, add that to `internal/hid`.

The interface, the session and the CSV log do not depend on the model.
