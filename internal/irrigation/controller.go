package irrigation

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/rustyeddy/devices"
)

// StateReader is the part of the messenger registry the controller reads
// device state from. *messenger.Registry satisfies it.
type StateReader interface {
	// StateAny returns the last value a device published on its state
	// topic, if any.
	StateAny(name string) (any, bool)
}

// stateAs returns the published state of name as T.
func stateAs[T any](r StateReader, name string) (T, bool) {
	v, ok := r.StateAny(name)
	if !ok {
		var zero T
		return zero, false
	}
	tv, ok := v.(T)
	return tv, ok
}

// Controller is the irrigation decision loop. It is a device: it reads
// the soil and pump state the registry has cached, commands the pump and
// publishes a Status for every sample on its own Out channel.
type Controller struct {
	*devices.Base

	cfg    Config
	states StateReader
	pump   devices.Sink[bool]
	out    chan Status
	obs    observers

	// lastOut is the status published for the most recent sample.
	lastOut Status

	// tick is the sample clock; tests replace it to advance time
	// deterministically. Each tick carries the time of the sample.
	tick <-chan time.Time

	pumpOn      bool
	lastSwitch  time.Time
	pumpOnSince time.Time
}

// New builds a controller named "irrigation" that reads moisture from
// cfg.SourceName and commands pump through its In channel.
func New(cfg Config, states StateReader, pump devices.Sink[bool]) (*Controller, error) {
	cfg = cfg.withDefaults()
	if cfg.LowMark >= cfg.HighMark {
		return nil, fmt.Errorf("irrigation: low mark %v must be below high mark %v", cfg.LowMark, cfg.HighMark)
	}
	if states == nil || pump == nil {
		return nil, fmt.Errorf("irrigation: states and pump are required")
	}
	base := devices.NewBase("irrigation", 16)
	return &Controller{
		Base:   &base,
		cfg:    cfg,
		states: states,
		pump:   pump,
		out:    make(chan Status, 1),
	}, nil
}

// Out returns the latest status after every sample. The channel is
// closed when Run returns.
func (c *Controller) Out() <-chan Status { return c.out }

// AddObserver registers an observer for the controller's decisions.
func (c *Controller) AddObserver(obs Observer) { c.obs.add(obs) }

// Run evaluates the soil on every SampleEvery until ctx is cancelled.
func (c *Controller) Run(ctx context.Context) error {
	c.Emit(devices.EventOpen, "run", nil, nil)
	defer func() {
		close(c.out)
		c.Emit(devices.EventClose, "stop", nil, nil)
		_ = c.Close()
	}()

	tick := c.tick
	if tick == nil {
		ticker := time.NewTicker(c.cfg.SampleEvery)
		defer ticker.Stop()
		tick = ticker.C
	}

	filter := NewMovingAverage(c.cfg.WindowSize)
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-tick:
			sampled, switched, stopped := c.step(ctx, now, filter)
			if stopped {
				return nil
			}
			if !sampled {
				continue
			}
			// Observers hear about a decision before it is published, so
			// anything that sees the status can rely on them having run.
			if switched {
				c.obs.pumpChange(ctx, c.lastOut)
			}
			c.obs.sample(ctx, c.lastOut)

			// Publish without blocking the loop if nobody is reading.
			select {
			case c.out <- c.lastOut:
			default:
			}
		}
	}
}

// step evaluates one sample. It reports whether a reading was available
// to sample, whether this sample switched the pump, and whether ctx was
// cancelled while commanding the pump.
func (c *Controller) step(ctx context.Context, now time.Time, filter *MovingAverage) (sampled, switched, stopped bool) {
	raw, ok := stateAs[float64](c.states, c.cfg.SourceName)
	if !ok {
		// No reading published yet; nothing to decide on.
		return false, false, false
	}
	avg, n := filter.Add(raw)

	// The pump can also be switched by a button or a remote command.
	// Adopt whatever the pump reports before deciding, so the safety
	// cutoff also covers a pump that was started elsewhere.
	if actual, ok := stateAs[bool](c.states, c.pump.Name()); ok && actual != c.pumpOn {
		slog.Info("pump switched by another command", "pump", strconv.FormatBool(actual))
		c.pumpOn = actual
		c.lastSwitch = now
		if actual {
			c.pumpOnSince = now
		}
	}

	sinceSwitch := now.Sub(c.lastSwitch)
	switch {
	case c.pumpOn && c.cfg.MaxOnTime > 0 && now.Sub(c.pumpOnSince) >= c.cfg.MaxOnTime:
		slog.Warn("pump reached its maximum run time; stopping", "max_on_time", c.cfg.MaxOnTime)
		switched = c.setPump(ctx, false, now)
	case !c.pumpOn && sinceSwitch >= c.cfg.MinOffTime && avg <= c.cfg.LowMark:
		slog.Info("soil is dry; starting pump", "moisture", avg, "low_mark", c.cfg.LowMark)
		switched = c.setPump(ctx, true, now)
	case c.pumpOn && sinceSwitch >= c.cfg.MinOnTime && avg >= c.cfg.HighMark:
		slog.Info("soil is wet; stopping pump", "moisture", avg, "high_mark", c.cfg.HighMark)
		switched = c.setPump(ctx, false, now)
	}
	if ctx.Err() != nil {
		return true, false, true
	}

	c.lastOut = Status{
		Moisture:        avg,
		MoistureRaw:     raw,
		PumpOn:          c.pumpOn,
		LowMark:         c.cfg.LowMark,
		HighMark:        c.cfg.HighMark,
		LastSwitch:      c.lastSwitch,
		PumpOnSince:     c.pumpOnSince,
		LastSample:      now,
		SamplesInWindow: n,
		WindowSize:      c.cfg.WindowSize,
	}
	return true, switched, false
}

// setPump commands the pump and records the switch if the command was
// delivered. It returns false if ctx was cancelled first.
func (c *Controller) setPump(ctx context.Context, on bool, now time.Time) bool {
	if ctx.Err() != nil {
		return false
	}
	select {
	case c.pump.In() <- on:
	case <-ctx.Done():
		return false
	}
	c.pumpOn = on
	c.lastSwitch = now
	if on {
		c.pumpOnSince = now
	}
	c.Emit(devices.EventInfo, "pump "+strconv.FormatBool(on), nil, map[string]string{"value": strconv.FormatBool(on)})
	return true
}
