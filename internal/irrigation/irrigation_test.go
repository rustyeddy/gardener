package irrigation

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewValidatesConfig(t *testing.T) {
	t.Parallel()

	states := &fakeStates{}
	pump := newFakePump(func(bool) {})

	_, err := New(Config{LowMark: 60, HighMark: 20}, states, pump)
	require.Error(t, err, "low mark must be below high mark")

	_, err = New(Config{LowMark: 20, HighMark: 60}, nil, pump)
	require.Error(t, err, "states are required")

	_, err = New(Config{LowMark: 20, HighMark: 60}, states, nil)
	require.Error(t, err, "pump is required")
}

func TestNewAppliesDefaults(t *testing.T) {
	t.Parallel()

	c, err := New(Config{LowMark: 20, HighMark: 60}, &fakeStates{}, newFakePump(func(bool) {}))
	require.NoError(t, err)

	assert.Equal(t, "soil", c.cfg.SourceName)
	assert.Equal(t, 10*time.Second, c.cfg.SampleEvery)
	assert.Equal(t, 1, c.cfg.WindowSize)
	assert.Equal(t, "irrigation", c.Name())
}

func TestMovingAverage(t *testing.T) {
	t.Parallel()

	m := NewMovingAverage(3)

	// Partial window averages only the readings seen so far.
	avg, n := m.Add(10)
	assert.Equal(t, float64(10), avg)
	assert.Equal(t, 1, n)

	avg, n = m.Add(20)
	assert.InDelta(t, 15, avg, 1e-9)
	assert.Equal(t, 2, n)

	avg, n = m.Add(30)
	assert.InDelta(t, 20, avg, 1e-9)
	assert.Equal(t, 3, n)

	// The oldest reading leaves the window.
	avg, n = m.Add(60)
	assert.InDelta(t, (20+30+60)/3.0, avg, 1e-9)
	assert.Equal(t, 3, n)

	// A full cycle later the average is only the latest three.
	for _, v := range []float64{0, 0, 0} {
		m.Add(v)
	}
	avg, n = m.Add(9)
	assert.InDelta(t, 3, avg, 1e-9)
	assert.Equal(t, 3, n)
}

func TestMovingAverageSizeBelowOne(t *testing.T) {
	t.Parallel()

	m := NewMovingAverage(0)
	avg, n := m.Add(4)
	avg, n = m.Add(8)
	assert.InDelta(t, 8, avg, 1e-9)
	assert.Equal(t, 1, n)
}
