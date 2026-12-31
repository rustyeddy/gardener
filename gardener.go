package main

import (
	"context"
	"fmt"
	"log/slog"
	"path"
	"sync"
	"time"

	"github.com/rustyeddy/devices"
	bme280dev "github.com/rustyeddy/devices/devices/bme280"
	"github.com/rustyeddy/devices/devices/button"
	"github.com/rustyeddy/devices/devices/relay"
	"github.com/rustyeddy/devices/devices/vh400"
	"github.com/rustyeddy/devices/display"
	"github.com/rustyeddy/devices/drivers"
	"github.com/rustyeddy/devices/mock"
	"github.com/rustyeddy/otto/messenger"
	"github.com/rustyeddy/otto/messenger/codec"
	mqttclient "github.com/rustyeddy/otto/messenger/mqtt"

	"github.com/rustyeddy/gardener/internal/irrigation"
)

var pinmap = map[string]int{
	"on":   17,
	"off":  27,
	"pump": 5,
}

// topicRoot is the first level of every topic gardener publishes.
const topicRoot = "gardener"

// topicPrefix returns the root of every MQTT topic this station publishes
// under: gardener/<station name>, so several stations can share a broker
// without publishing over each other.
func topicPrefix() string {
	return path.Join(topicRoot, config.StationName)
}

type Gardener struct {
	// mockSoil is the closed-loop soil model used in mock mode.
	mockSoil  soilSim
	soil      devices.Source[float64]
	env       devices.Source[bme280dev.Env]
	pump      *relay.Relay
	buttonOn  *button.Button
	buttonOff *button.Button
	display   *display.OLED

	// ctrl decides when the pump runs. It is a device too: the registry
	// publishes its status and starts it with everything else.
	ctrl *irrigation.Controller

	registry *messenger.Registry

	// sampleInterval is how often the mock sensors read.
	sampleInterval time.Duration
}

// Init creates the devices and wires them to MQTT. Pass a Paho client to
// use a broker, or nil to run locally without one.
func (g *Gardener) Init(ctx context.Context, mqttPaho *mqttclient.Paho) error {
	if g.sampleInterval <= 0 {
		g.sampleInterval = 10 * time.Second
	}
	g.mockSoil = soilSim{
		DryRate: config.SoilDryRate,
		WetRate: config.SoilWetRate,
		Jitter:  config.SoilJitter,
	}
	if err := g.buildDevices(); err != nil {
		return err
	}
	if config.DryThreshold >= config.WetThreshold {
		return fmt.Errorf("dry threshold %v must be below wet threshold %v", config.DryThreshold, config.WetThreshold)
	}

	if mqttPaho == nil {
		g.registry = g.wire(ctx, newLocalBus())
		return nil
	}

	// A last-will is only sent with the MQTT connect, so it is registered
	// before connecting.
	g.registry = g.wire(ctx, mqttPaho)
	g.registry.SetWill()
	mqttPaho.SetOnConnect(func() { g.registry.ResubscribeAll(ctx) })

	if err := mqttPaho.Connect(ctx); err != nil {
		slog.Warn("MQTT connect failed; running without a broker", "error", err)
		g.registry = g.wire(ctx, newLocalBus())
		return nil
	}
	g.registry.ResubscribeAll(ctx)
	return nil
}

func (g *Gardener) buildDevices() error {
	gpioFactory := newGPIOFactory(config.Mock)
	oledFactory := newOLEDFactory(config.Mock)

	if config.Mock {
		g.soil = mock.NewSensor(mock.SensorConfig[float64]{
			Name:        "soil",
			Interval:    g.sampleInterval,
			Initial:     config.SoilInitial,
			EmitInitial: true,
			// The mock soil is a closed loop: it dries while the pump is
			// off and wets while it is on, using the pump state the
			// registry has cached.
			Next: func(v float64) float64 {
				return g.mockSoil.step(v, g.pumpIsOn())
			},
		})
		g.env = mock.NewSensor(mock.SensorConfig[bme280dev.Env]{
			Name:        "env",
			Interval:    g.sampleInterval,
			Initial:     bme280dev.Env{Temperature: 22.0, Humidity: 55.0, Pressure: 101325.0},
			EmitInitial: true,
		})
	} else {
		g.soil = vh400.NewVH400(vh400.VH400Config{
			Name:        "soil",
			Factory:     drivers.PeriphADCFactory{},
			Bus:         "/dev/i2c-1",
			Addr:        0x48,
			Channel:     0,
			Interval:    g.sampleInterval,
			EmitInitial: true,
		})
		g.env = bme280dev.New(bme280dev.Config{
			Name:        "env",
			Bus:         "/dev/i2c-1",
			Addr:        0x76,
			Interval:    g.sampleInterval,
			EmitInitial: true,
		})
	}

	g.pump = relay.New(relay.RelayConfig{
		Name:    "pump",
		Factory: gpioFactory,
		Chip:    "gpiochip0",
		Offset:  pinmap["pump"],
		Initial: false,
	})
	g.buttonOn = button.NewButton(button.ButtonConfig{
		Name:     "on",
		Factory:  gpioFactory,
		Chip:     "gpiochip0",
		Offset:   pinmap["on"],
		Edge:     drivers.EdgeBoth,
		Bias:     drivers.BiasPullUp,
		Debounce: 50 * time.Millisecond,
	})
	g.buttonOff = button.NewButton(button.ButtonConfig{
		Name:     "off",
		Factory:  gpioFactory,
		Chip:     "gpiochip0",
		Offset:   pinmap["off"],
		Edge:     drivers.EdgeBoth,
		Bias:     drivers.BiasPullUp,
		Debounce: 50 * time.Millisecond,
	})
	g.display = display.NewOLED(display.OLEDConfig{
		Name:    "display",
		Factory: oledFactory,
		Bus:     "1",
		Addr:    0x27,
		Width:   128,
		Height:  64,
	})

	return nil
}

// wire registers every device with a fresh registry over mqtt and wires
// each one to its MQTT topics. The wiring goroutines stop with ctx.
func (g *Gardener) wire(ctx context.Context, mqtt messenger.MQTT) *messenger.Registry {
	reg := messenger.NewRegistry(mqtt, messenger.TopicScheme{Prefix: topicPrefix()})
	reg.CommandTimeout = 2 * time.Second

	// The controller reads the soil and pump state the registry caches,
	// so it is created once the registry exists.
	ctrl, err := irrigation.New(irrigation.Config{
		LowMark:     config.DryThreshold,
		HighMark:    config.WetThreshold,
		SourceName:  g.soil.Name(),
		SampleEvery: g.sampleInterval,
		MinOnTime:   config.MinPumpOn,
		MinOffTime:  config.MinPumpOff,
		MaxOnTime:   config.MaxPumpOn,
		WindowSize:  config.SoilWindow,
	}, reg, g.pump)
	if err != nil {
		// Validated in buildDevices; a failure here is a programming error.
		slog.Error("irrigation controller setup failed", "error", err)
		return nil
	}
	g.ctrl = ctrl
	g.ctrl.AddObserver(displayObserver{display: g.display})

	for _, d := range []devices.Device{g.soil, g.env, g.pump, g.buttonOn, g.buttonOff, g.display, g.ctrl} {
		reg.Add(d)
	}

	// Soil and environment publish their readings; the pump also accepts
	// commands on its set topic; the controller publishes its status.
	messenger.WireSource(ctx, reg, g.soil, codec.JSON[float64]{})
	messenger.WireSource(ctx, reg, g.env, codec.JSON[bme280dev.Env]{})
	messenger.WireDuplex(ctx, reg, g.pump, codec.JSON[bool]{})
	messenger.WireSource(ctx, reg, g.buttonOn, codec.JSON[bool]{})
	messenger.WireSource(ctx, reg, g.buttonOff, codec.JSON[bool]{})
	messenger.WireSource(ctx, reg, g.ctrl, codec.JSON[irrigation.Status]{})
	return reg
}

// Run serves the web UI, starts every device through the registry and
// blocks until ctx is cancelled or a device fails.
func (g *Gardener) Run(ctx context.Context) error {
	g.InitApp()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		g.watchButtons(ctx)
	}()

	err := g.registry.Run(ctx)
	wg.Wait()
	return err
}

// watchButtons forwards physical button presses to the pump. With a
// pull-up the line reads low (false) while the button is pressed.
func (g *Gardener) watchButtons(ctx context.Context) {
	for {
		select {
		case state, ok := <-g.buttonOn.Out():
			if !ok {
				return
			}
			if !state {
				slog.Info("on button pressed; starting pump")
				g.commandPump(ctx, true)
			}
		case state, ok := <-g.buttonOff.Out():
			if !ok {
				return
			}
			if !state {
				slog.Info("off button pressed; stopping pump")
				g.commandPump(ctx, false)
			}
		case <-ctx.Done():
			return
		}
	}
}

// pumpIsOn reports the pump state the registry has cached. Before the
// registry exists, or before the pump has reported, the pump is off.
func (g *Gardener) pumpIsOn() bool {
	if g.registry == nil {
		return false
	}
	on, _ := messenger.StateAs[bool](g.registry, "pump")
	return on
}

func (g *Gardener) commandPump(ctx context.Context, on bool) {
	select {
	case g.pump.In() <- on:
	case <-ctx.Done():
	}
}

// displayObserver shows the soil moisture and pump state on the OLED.
type displayObserver struct {
	display *display.OLED
}

func (d displayObserver) OnSample(_ context.Context, st irrigation.Status) {
	pump := "off"
	if st.PumpOn {
		pump = "on"
	}
	d.show(fmt.Sprintf("soil: %.1f%%", st.Moisture), "pump: "+pump)
}

func (d displayObserver) OnPumpChange(ctx context.Context, st irrigation.Status) {
	d.OnSample(ctx, st)
}

// show clears the display and writes up to two lines. Commands are
// best-effort: the display's command channel is small and the controller
// must not wait on it.
func (d displayObserver) show(lines ...string) {
	if d.display == nil {
		return
	}
	in := d.display.In()
	draw := func(cmd display.OLEDCommand) {
		select {
		case in <- cmd:
		default:
		}
	}
	draw(display.OLEDCommand{Type: display.CmdClear})
	for i, text := range lines {
		if i > 1 {
			break
		}
		draw(display.OLEDCommand{Type: display.CmdText, X: 0, Y: 10 + 20*i, Text: text})
	}
	draw(display.OLEDCommand{Type: display.CmdFlush})
}
