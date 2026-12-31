package irrigation

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/rustyeddy/devices"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	t0      = time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	session = 10 * time.Minute
)

// fakeStates stands in for the messenger registry's state cache.
type fakeStates struct {
	mu    sync.Mutex
	state map[string]any
}

func (f *fakeStates) set(name string, v any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state == nil {
		f.state = map[string]any{}
	}
	f.state[name] = v
}

func (f *fakeStates) StateAny(name string) (any, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.state[name]
	return v, ok
}

// fakePump is a sink that records the commands it receives. Commands are
// applied by drain, which the harness calls between samples, so a test
// never depends on when a goroutine gets around to reading the channel.
type fakePump struct {
	in      chan bool
	applied func(on bool)

	mu     sync.Mutex
	pumped []bool
}

func newFakePump(applied func(on bool)) *fakePump {
	return &fakePump{
		in:      make(chan bool, 16),
		applied: applied,
	}
}

// drain records every command sent so far. Like the real relay, it
// reports each applied command back, which is how the pump's state
// reaches the registry cache.
func (p *fakePump) drain() {
	for {
		select {
		case v := <-p.in:
			p.mu.Lock()
			p.pumped = append(p.pumped, v)
			p.mu.Unlock()
			p.applied(v)
		default:
			return
		}
	}
}

func (p *fakePump) Name() string                 { return "pump" }
func (p *fakePump) In() chan<- bool              { return p.in }
func (p *fakePump) Events() <-chan devices.Event { return nil }
func (p *fakePump) Run(ctx context.Context) error {
	<-ctx.Done()
	return nil
}
func (p *fakePump) Close() error {
	close(p.in)
	return nil
}

func (p *fakePump) commands() []bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]bool(nil), p.pumped...)
}

// harness runs the controller on a tick channel the test advances, with
// a clock the test sets.
type harness struct {
	states *fakeStates
	pump   *fakePump
	ctrl   *Controller
	tick   chan time.Time
	now    time.Time
	cancel context.CancelFunc
	done   chan struct{}
}

func newHarness(t *testing.T, cfg Config) *harness {
	t.Helper()

	h := &harness{
		states: &fakeStates{},
		tick:   make(chan time.Time),
		now:    t0,
		done:   make(chan struct{}),
	}
	// The pump reports its state back, as the relay does through WireSource.
	h.pump = newFakePump(func(on bool) { h.states.set("pump", on) })
	h.states.set("pump", false)

	var err error
	h.ctrl, err = New(cfg, h.states, h.pump)
	require.NoError(t, err)
	h.ctrl.tick = h.tick

	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	go func() {
		defer close(h.done)
		_ = h.ctrl.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-h.done:
		case <-time.After(2 * time.Second):
			t.Error("controller did not stop after cancel")
		}
	})
	return h
}

// advance moves the clock, sets the soil reading and runs one sample. It
// returns the status the controller published for it.
func (h *harness) advance(t *testing.T, d time.Duration, moisture float64) Status {
	t.Helper()

	// Apply whatever the previous sample commanded, as the relay would,
	// so the pump state the next sample reads is up to date.
	h.pump.drain()

	h.now = h.now.Add(d)
	h.states.set("soil", moisture)
	h.tick <- h.now

	select {
	case st := <-h.ctrl.Out():
		return st
	case <-time.After(2 * time.Second):
		require.FailNow(t, "controller published no status")
		return Status{}
	}
}

// pumped returns the commands the pump has received so far, requiring
// exactly want of them.
func (h *harness) pumped(t *testing.T, want int) []bool {
	t.Helper()

	h.pump.drain()
	cmds := h.pump.commands()
	require.Len(t, cmds, want)
	return cmds
}

type recorder struct {
	mu      sync.Mutex
	samples []Status
	changes []bool
}

func (r *recorder) OnSample(_ context.Context, st Status) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.samples = append(r.samples, st)
}

func (r *recorder) OnPumpChange(_ context.Context, st Status) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.changes = append(r.changes, st.PumpOn)
}

func defaultConfig() Config {
	// The cutoff sits well beyond a few samples; the dedicated cutoff test
	// shortens it.
	return Config{LowMark: 20, HighMark: 60, MinOnTime: session, MinOffTime: session, MaxOnTime: 5 * session}
}

func TestControllerWaitsForFirstReading(t *testing.T) {
	h := newHarness(t, defaultConfig())

	h.now = h.now.Add(session)
	h.tick <- h.now

	select {
	case <-h.ctrl.Out():
		t.Fatal("status published before any soil reading")
	case <-time.After(50 * time.Millisecond):
	}

	st := h.advance(t, session, 50)
	assert.InDelta(t, 50, st.Moisture, 1e-9)
	assert.False(t, st.PumpOn)
	assert.Empty(t, h.pump.commands(), "pump stays off while soil is between the marks")
}

func TestControllerHysteresis(t *testing.T) {
	h := newHarness(t, defaultConfig())

	st := h.advance(t, 0, 10)
	assert.True(t, st.PumpOn, "dry soil starts the pump")
	assert.Equal(t, []bool{true}, h.pumped(t, 1))

	// Above the low mark but below the high mark: keep running.
	st = h.advance(t, session, 30)
	assert.True(t, st.PumpOn, "pump keeps running until the soil is wet")

	st = h.advance(t, session, 70)
	assert.False(t, st.PumpOn, "wet soil stops the pump")
	assert.Equal(t, []bool{true, false}, h.pumped(t, 2))
}

func TestControllerHonoursMinimumTimes(t *testing.T) {
	h := newHarness(t, defaultConfig())

	// Wet soil, but the pump was only just switched on.
	h.states.set("pump", true)
	st := h.advance(t, 0, 70)
	assert.True(t, st.PumpOn, "pump that was started elsewhere is adopted")

	st = h.advance(t, session-time.Second, 90)
	assert.True(t, st.PumpOn, "wet soil does not stop the pump before min on time")
	assert.Empty(t, h.pump.commands())

	st = h.advance(t, time.Second, 90)
	assert.False(t, st.PumpOn, "wet soil stops the pump after min on time")

	// Dry soil, but the pump was only just switched off.
	st = h.advance(t, session-time.Second, 5)
	assert.False(t, st.PumpOn, "dry soil does not start the pump before min off time")

	st = h.advance(t, time.Second, 5)
	assert.True(t, st.PumpOn, "dry soil starts the pump after min off time")
	assert.Equal(t, []bool{false, true}, h.pumped(t, 2))
}

func TestControllerMaxOnTimeCutoff(t *testing.T) {
	cfg := defaultConfig()
	cfg.MaxOnTime = session
	h := newHarness(t, cfg)

	// The pump was started elsewhere and the soil stays bone dry: only
	// the safety cutoff stops it.
	h.states.set("pump", true)
	st := h.advance(t, 0, 0)
	assert.True(t, st.PumpOn)

	st = h.advance(t, session-time.Second, 0)
	assert.True(t, st.PumpOn, "pump keeps running up to max on time")

	st = h.advance(t, time.Second, 0)
	assert.False(t, st.PumpOn, "max on time stops the pump")
	assert.Equal(t, []bool{false}, h.pumped(t, 1))
}

func TestControllerAdoptsExternalSwitch(t *testing.T) {
	h := newHarness(t, defaultConfig())

	h.states.set("pump", true)
	st := h.advance(t, 0, 50)
	assert.True(t, st.PumpOn, "a pump switched by a button or remote command is adopted")

	h.states.set("pump", false)
	st = h.advance(t, session, 50)
	assert.False(t, st.PumpOn)
	assert.Empty(t, h.pump.commands(), "adopting a switch does not command the pump")
}

func TestControllerSmoothsReadings(t *testing.T) {
	cfg := defaultConfig()
	cfg.WindowSize = 3
	h := newHarness(t, cfg)

	// One dry reading among wet ones must not start the pump.
	h.advance(t, 0, 80)
	h.advance(t, session, 80)
	st := h.advance(t, session, 5)
	assert.InDelta(t, (80+80+5)/3.0, st.Moisture, 1e-9)
	assert.InDelta(t, 5, st.MoistureRaw, 1e-9)
	assert.Equal(t, 3, st.SamplesInWindow)
	assert.False(t, st.PumpOn, "a single dry reading is averaged away")

	for range 3 {
		st = h.advance(t, session, 5)
	}
	assert.True(t, st.PumpOn, "sustained dry readings start the pump")
}

func TestControllerNotifiesObservers(t *testing.T) {
	h := newHarness(t, defaultConfig())
	rec := &recorder{}
	h.ctrl.AddObserver(rec)

	h.advance(t, 0, 5)
	h.advance(t, session, 5)
	st := h.advance(t, session, 90)

	assert.Equal(t, []bool{true, false}, rec.changes)
	require.Len(t, rec.samples, 3)
	assert.Equal(t, st, rec.samples[2])
}

func TestControllerEmitsDeviceEventOnSwitch(t *testing.T) {
	h := newHarness(t, defaultConfig())
	h.advance(t, 0, 5)

	var kinds []devices.EventKind
	for len(h.ctrl.Events()) > 0 {
		evt := <-h.ctrl.Events()
		kinds = append(kinds, evt.Kind)
	}
	assert.Contains(t, kinds, devices.EventInfo, "a pump switch emits a device event")
}

func TestControllerClosesOutOnStop(t *testing.T) {
	h := newHarness(t, defaultConfig())
	out := h.ctrl.Out()

	h.cancel()
	select {
	case <-h.done:
	case <-time.After(2 * time.Second):
		require.Fail(t, "Run did not return after cancel")
	}

	_, ok := <-out
	assert.False(t, ok, "Out is closed when Run returns")
}

func TestControllerDoesNotCommandAfterCancel(t *testing.T) {
	h := newHarness(t, defaultConfig())
	h.states.set("soil", 1.0)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	sampled, switched, stopped := h.ctrl.step(ctx, t0, NewMovingAverage(1))
	assert.True(t, sampled)
	assert.True(t, stopped)
	assert.False(t, switched)
	assert.Empty(t, h.pump.commands(), "no command is sent once ctx is cancelled")
}
