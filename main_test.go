package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSpeedUpScalesSamplesAndPumpTimers(t *testing.T) {
	saved := config
	t.Cleanup(func() { config = saved })

	config = Config{
		Speed:      20,
		MinPumpOn:  10 * time.Second,
		MinPumpOff: 30 * time.Second,
		MaxPumpOn:  10 * time.Minute,
	}

	interval := speedUp(10 * time.Second)
	assert.Equal(t, 500*time.Millisecond, interval)
	assert.Equal(t, 500*time.Millisecond, config.MinPumpOn)
	assert.Equal(t, 1500*time.Millisecond, config.MinPumpOff)
	assert.Equal(t, 30*time.Second, config.MaxPumpOn)
}

func TestSpeedUpLeavesTimeAloneAtOrBelowOne(t *testing.T) {
	for _, speed := range []float64{1, 0.5} {
		saved := config
		config = Config{Speed: speed, MinPumpOn: time.Minute}

		interval := speedUp(10 * time.Second)

		assert.Equal(t, 10*time.Second, interval)
		assert.Equal(t, time.Minute, config.MinPumpOn)
		config = saved
	}
}

func TestTopicPrefixIncludesStationName(t *testing.T) {
	saved := config
	t.Cleanup(func() { config = saved })

	config.StationName = "bed-2"
	require.Equal(t, "gardener/bed-2", topicPrefix())
}
