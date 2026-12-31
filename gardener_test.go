package main

import (
	"context"
	"testing"
	"time"

	bme280dev "github.com/rustyeddy/devices/devices/bme280"
	"github.com/rustyeddy/gardener/internal/irrigation"
	"github.com/rustyeddy/otto/messenger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockConfig runs gardener with fast mock sensors and no pump delays, so
// a test can watch a full dry/wet cycle.
func mockConfig(t *testing.T) {
	t.Helper()

	saved := config
	t.Cleanup(func() { config = saved })

	config = Config{
		StationName:  "gardener-test",
		Mock:         true,
		DryThreshold: 20,
		WetThreshold: 60,
		SoilWindow:   1,
		MinPumpOn:    0,
		MinPumpOff:   0,
		MaxPumpOn:    0,

		SoilInitial: 25,
		SoilDryRate: 0.5,
		SoilWetRate: 1,
	}
}

// irrigationStatus returns the controller status cached by the registry.
func irrigationStatus(t *testing.T, reg *messenger.Registry) (irrigation.Status, bool) {
	t.Helper()
	return messenger.StateAs[irrigation.Status](reg, "irrigation")
}

func TestGardenerRunsAndCyclesPumpWithoutBroker(t *testing.T) {
	mockConfig(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)

	g := &Gardener{sampleInterval: 5 * time.Millisecond}
	require.NoError(t, g.Init(ctx, nil))

	done := make(chan error, 1)
	go func() { done <- g.registry.Run(ctx) }()

	// The mock soil is a closed loop: it dries while the pump is off and
	// wets while it is on. Starting at 25% it must dry to the 20% mark,
	// the pump must come on, wet it to the 60% mark, and go off again.
	var whenStarted, whenStopped irrigation.Status
	require.Eventually(t, func() bool {
		st, ok := irrigationStatus(t, g.registry)
		if !ok {
			return false
		}
		if st.PumpOn && !whenStarted.PumpOn {
			whenStarted = st
		}
		if whenStarted.PumpOn && !st.PumpOn {
			whenStopped = st
			return true
		}
		return false
	}, 4*time.Second, 5*time.Millisecond, "pump did not complete a dry/wet cycle")

	// The pump starts at the dry mark and stops at the wet mark: the
	// soil, not a script, decides.
	assert.LessOrEqual(t, whenStarted.Moisture, 20.0)
	assert.GreaterOrEqual(t, whenStopped.Moisture, 60.0)

	// Each station publishes under its own name.
	assert.Equal(t, "gardener/gardener-test/devices/soil/state", g.registry.Topics.State("soil"))
	assert.Equal(t, "gardener/gardener-test/status", g.registry.Topics.StationStatus())

	// Every wired device publishes its state.
	soil, ok := messenger.StateAs[float64](g.registry, "soil")
	require.True(t, ok, "soil state is cached")
	assert.Greater(t, soil, 0.0)

	_, ok = messenger.StateAs[bme280dev.Env](g.registry, "env")
	assert.True(t, ok, "environment state is cached")

	_, ok = messenger.StateAs[bool](g.registry, "pump")
	assert.True(t, ok, "pump state is cached")

	cancel()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		require.Fail(t, "registry did not stop after cancel")
	}
}

func TestInitRejectsInvertedThresholds(t *testing.T) {
	mockConfig(t)
	config.DryThreshold = 60
	config.WetThreshold = 20

	g := &Gardener{}
	err := g.Init(context.Background(), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "must be below")
}
