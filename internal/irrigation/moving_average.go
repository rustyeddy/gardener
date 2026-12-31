package irrigation

// MovingAverage smooths a stream of readings over a fixed window.
// It is safe for use from a single goroutine.
type MovingAverage struct {
	window []float64
	size   int
	next   int // slot written next
	count  int
	sum    float64
}

// NewMovingAverage returns an average over the last size readings.
// A size below 1 is treated as 1.
func NewMovingAverage(size int) *MovingAverage {
	if size < 1 {
		size = 1
	}
	return &MovingAverage{
		window: make([]float64, size),
		size:   size,
	}
}

// Add records a reading and returns the current average and the
// number of readings it covers (fewer than the window size until full).
func (m *MovingAverage) Add(v float64) (avg float64, n int) {
	m.sum += v - m.window[m.next]
	m.window[m.next] = v
	m.next = (m.next + 1) % m.size
	if m.count < m.size {
		m.count++
	}
	return m.sum / float64(m.count), m.count
}
