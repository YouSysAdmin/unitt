package ut61plus

// mode is the meter's mode byte.
type mode byte

const (
	modeVAC         mode = 0x00
	modeMVAC        mode = 0x01
	modeVDC         mode = 0x02
	modeMVDC        mode = 0x03
	modeFrequency   mode = 0x04
	modeDuty        mode = 0x05
	modeResistance  mode = 0x06
	modeContinuity  mode = 0x07
	modeDiode       mode = 0x08
	modeCapacitance mode = 0x09
	modeCelsius     mode = 0x0A
	modeFahrenheit  mode = 0x0B
	modeUADC        mode = 0x0C
	modeUAAC        mode = 0x0D
	modeMADC        mode = 0x0E
	modeMAAC        mode = 0x0F
	modeADC         mode = 0x10
	modeAAC         mode = 0x11
	modeHFE         mode = 0x12
	modeNCV         mode = 0x14
	modeLoZ         mode = 0x15
	modeLowPass     mode = 0x18
	modeACDC        mode = 0x19
)

// function describes what the meter does in a mode. The no fields mark keys it
// acknowledges there without any effect.
type function struct {
	name     string
	base     string
	coupling string

	noHold, noRel, noMinMax, noRange bool
}

var functions = map[mode]function{
	modeVAC:         {name: "V AC", base: "V", coupling: "AC"},
	modeMVAC:        {name: "mV AC", base: "V", coupling: "AC"},
	modeVDC:         {name: "V DC", base: "V", coupling: "DC"},
	modeMVDC:        {name: "mV DC", base: "V", coupling: "DC"},
	modeFrequency:   {name: "Frequency", base: "Hz", noRel: true, noMinMax: true, noRange: true},
	modeDuty:        {name: "Duty cycle", base: "%", noRel: true, noMinMax: true},
	modeResistance:  {name: "Resistance", base: "Ω"},
	modeContinuity:  {name: "Continuity", base: "Ω", noRel: true, noMinMax: true},
	modeDiode:       {name: "Diode", base: "V", noRel: true, noMinMax: true},
	modeCapacitance: {name: "Capacitance", base: "F", noMinMax: true, noRange: true},
	modeCelsius:     {name: "Temperature °C", base: "°C", noRel: true},
	modeFahrenheit:  {name: "Temperature °F", base: "°F", noRel: true},
	modeUADC:        {name: "µA DC", base: "A", coupling: "DC"},
	modeUAAC:        {name: "µA AC", base: "A", coupling: "AC"},
	modeMADC:        {name: "mA DC", base: "A", coupling: "DC"},
	modeMAAC:        {name: "mA AC", base: "A", coupling: "AC"},
	modeADC:         {name: "A DC", base: "A", coupling: "DC"},
	modeAAC:         {name: "A AC", base: "A", coupling: "AC"},
	modeHFE:         {name: "hFE"},
	modeNCV:         {name: "NCV", noHold: true, noRel: true, noMinMax: true},
	modeLoZ:         {name: "V AC LoZ", base: "V", coupling: "AC", noRel: true},
	modeLowPass:     {name: "V AC Low pass", base: "V", coupling: "AC"},
	modeACDC:        {name: "V AC+DC", base: "V", coupling: "DC", noRel: true},
}

// ladder names the ranges of each mode, indexed by the meter's range number. The
// prefix of the unit follows from the name. A name without a number is a unit
// whose full scale is fixed or not known.
type ladder map[mode][]string

var (
	volts6k  = []string{"6 V", "60 V", "600 V", "1000 V"}
	volts22k = []string{"2.2 V", "22 V", "220 V", "1000 V"}
	celsius  = []string{"300 °C", "1000 °C"}
	fahr     = []string{"572 °F", "1832 °F"}
)

// counts6k is the ladder of the UT61B+ and UT61D+, except for the ampere ranges.
func counts6k(amps ...string) ladder {
	return ladder{
		modeVAC: volts6k, modeVDC: volts6k,
		modeMVAC: {"60 mV", "600 mV"}, modeMVDC: {"60 mV", "600 mV"},
		modeFrequency:   {"99.99 Hz", "999.9 Hz", "9.999 kHz", "99.99 kHz", "999.9 kHz", "9.999 MHz"},
		modeDuty:        {"%"},
		modeResistance:  {"600 Ω", "6 kΩ", "60 kΩ", "600 kΩ", "6 MΩ", "60 MΩ"},
		modeContinuity:  {"Ω"},
		modeDiode:       {"V"},
		modeCapacitance: {"60 nF", "600 nF", "6 µF", "60 µF", "600 µF", "6 mF", "60 mF"},
		modeCelsius:     celsius, modeFahrenheit: fahr,
		modeUADC: {"600 µA", "6000 µA"}, modeUAAC: {"600 µA", "6000 µA"},
		modeMADC: {"60 mA", "600 mA"}, modeMAAC: {"60 mA", "600 mA"},
		modeADC: amps, modeAAC: amps,
		modeNCV: {""},
		modeLoZ: {"600 V", "1000 V"},
	}
}

// counts22k is the ladder of the UT61E+. Its manual gives one ampere range, which
// the meter numbers 1.
func counts22k() ladder {
	amps := []string{"A", "20 A"}

	return ladder{
		modeVAC: volts22k, modeVDC: volts22k, modeLowPass: volts22k, modeACDC: volts22k,
		modeMVAC: {"220 mV"}, modeMVDC: {"220 mV"},
		modeFrequency:   {"22 Hz", "220 Hz", "2.2 kHz", "22 kHz", "220 kHz", "2.2 MHz", "22 MHz", "220 MHz"},
		modeDuty:        {"%"},
		modeResistance:  {"220 Ω", "2.2 kΩ", "22 kΩ", "220 kΩ", "2.2 MΩ", "22 MΩ", "220 MΩ"},
		modeContinuity:  {"Ω"},
		modeDiode:       {"V"},
		modeCapacitance: {"22 nF", "220 nF", "2.2 µF", "22 µF", "220 µF", "2.2 mF", "22 mF", "220 mF"},
		modeUADC:        {"220 µA", "2200 µA"}, modeUAAC: {"220 µA", "2200 µA"},
		modeMADC: {"22 mA", "220 mA"}, modeMAAC: {"22 mA", "220 mA"},
		modeADC: amps, modeAAC: amps,
		modeHFE: {""},
		modeNCV: {""},
	}
}
