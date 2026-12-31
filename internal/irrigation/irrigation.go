// Package irrigation implements the watering decision: it turns the pump
// on when the soil dries below a low mark and off once it is wet above a
// high mark, with minimum on and off times, a maximum run time and a
// moving average over recent readings.
package irrigation

import "time"

// Config tunes the controller. Moisture marks are in the unit the soil
// sensor publishes (percent for gardener).
type Config struct {
	LowMark  float64 // pump turns on at or below this moisture
	HighMark float64 // pump turns off at or above this moisture

	// SourceName is the device whose published state holds the moisture
	// reading. Defaults to "soil".
	SourceName string

	SampleEvery time.Duration // how often to evaluate; defaults to 10s

	// MinOnTime and MinOffTime stop the pump from short-cycling.
	MinOnTime  time.Duration
	MinOffTime time.Duration

	// MaxOnTime is a safety cutoff: the pump is turned off after running
	// this long, whatever the moisture is. Zero disables the cutoff.
	MaxOnTime time.Duration

	// WindowSize is the number of readings averaged before a decision.
	// Defaults to 1 (no smoothing).
	WindowSize int
}

func (c Config) withDefaults() Config {
	if c.SourceName == "" {
		c.SourceName = "soil"
	}
	if c.SampleEvery <= 0 {
		c.SampleEvery = 10 * time.Second
	}
	if c.WindowSize < 1 {
		c.WindowSize = 1
	}
	return c
}

// Status is the controller's latest decision. It is published as JSON
// on the controller device's state topic.
type Status struct {
	// Moisture is the smoothed reading; Raw is the latest reading.
	Moisture    float64 `json:"moisture"`
	MoistureRaw float64 `json:"moisture_raw"`

	PumpOn   bool    `json:"pump_on"`
	LowMark  float64 `json:"low_mark"`
	HighMark float64 `json:"high_mark"`

	LastSwitch  time.Time `json:"last_switch"`
	PumpOnSince time.Time `json:"pump_on_since"`
	LastSample  time.Time `json:"last_sample"`

	SamplesInWindow int `json:"samples_in_window"`
	WindowSize      int `json:"window_size"`
}
