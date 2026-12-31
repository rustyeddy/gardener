package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSoilSimDriesWhenPumpOff(t *testing.T) {
	sim := soilSim{DryRate: 0.5, WetRate: 1}
	m := sim.step(50, false)
	assert.InDelta(t, 49.5, m, 1e-9)
	m = sim.step(m, false)
	assert.InDelta(t, 49.0, m, 1e-9)
}

func TestSoilSimWetsWhenPumpOn(t *testing.T) {
	sim := soilSim{DryRate: 0.5, WetRate: 2}
	m := sim.step(30, true)
	assert.InDelta(t, 32, m, 1e-9)
}

func TestSoilSimClampsToPercentRange(t *testing.T) {
	sim := soilSim{DryRate: 10, WetRate: 10}
	assert.InDelta(t, 0, sim.step(5, false), 1e-9, "drying cannot go below 0%%")
	assert.InDelta(t, 100, sim.step(95, true), 1e-9, "watering cannot go above 100%%")
}

func TestSoilSimJitterStaysBounded(t *testing.T) {
	sim := soilSim{DryRate: 0, WetRate: 0, Jitter: 1}
	for range 100 {
		m := sim.step(50, false)
		assert.GreaterOrEqual(t, m, 49.0)
		assert.LessOrEqual(t, m, 51.0)
	}
}
