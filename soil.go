package main

import "math/rand/v2"

// soilSim models soil moisture in mock mode as a closed loop: moisture
// falls while the pump is off and rises while it is on, so the
// irrigation controller drives a real dry/pump/wet cycle.
type soilSim struct {
	// DryRate and WetRate are the change in percent per sample.
	DryRate float64
	WetRate float64

	// Jitter is the size of the random noise added to each sample, in
	// percent. Readings stay within [0, 100].
	Jitter float64
}

// step returns the moisture after one sample.
func (s soilSim) step(moisture float64, pumpOn bool) float64 {
	delta := -s.DryRate
	if pumpOn {
		delta = s.WetRate
	}
	if s.Jitter > 0 {
		delta += (rand.Float64()*2 - 1) * s.Jitter
	}

	moisture += delta
	if moisture < 0 {
		return 0
	}
	if moisture > 100 {
		return 100
	}
	return moisture
}
