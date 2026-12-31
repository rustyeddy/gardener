package main

import (
	"context"
	"flag"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/rustyeddy/otto/logging"
	mqttclient "github.com/rustyeddy/otto/messenger/mqtt"
)

// Config holds runtime configuration for the gardener.
type Config struct {
	StationName  string
	Mock         bool
	DryThreshold float64
	WetThreshold float64

	// Pump protection and reading smoothing, see internal/irrigation.
	MinPumpOn  time.Duration
	MinPumpOff time.Duration
	MaxPumpOn  time.Duration
	SoilWindow int

	// Mock soil model. Rates are the change in percent per sample.
	SoilInitial float64
	SoilDryRate float64
	SoilWetRate float64
	SoilJitter  float64

	// HTTPAddr is where the station's web pages are served.
	HTTPAddr string

	// Speed scales time in the simulation; see speedUp.
	Speed float64

	Log      logging.Config
	Broker   string
	Username string
}

var config Config

func init() {
	flag.BoolVar(&config.Mock, "mock", false, "mock GPIO and sensors (no hardware required)")
	flag.StringVar(&config.Broker, "mqtt-broker", "otto", "MQTT broker hostname")
	flag.StringVar(&config.Username, "mqtt-username", "", "MQTT username")
	flag.StringVar(&config.StationName, "station-name", "gardener", "station name")
	flag.Float64Var(&config.DryThreshold, "dry-threshold", 20.0, "soil moisture dry threshold (%)")
	flag.Float64Var(&config.WetThreshold, "wet-threshold", 60.0, "soil moisture wet threshold (%)")
	flag.DurationVar(&config.MinPumpOn, "min-pump-on", 10*time.Second, "shortest time the pump runs once started")
	flag.DurationVar(&config.MinPumpOff, "min-pump-off", 10*time.Second, "shortest time the pump stays off once stopped")
	flag.DurationVar(&config.MaxPumpOn, "max-pump-on", 10*time.Minute, "safety cutoff for continuous pumping (0 disables)")
	flag.IntVar(&config.SoilWindow, "soil-window", 3, "soil readings averaged before a decision (1 disables smoothing)")
	flag.Float64Var(&config.SoilInitial, "soil-initial", 25.0, "mock mode: starting soil moisture (%)")
	flag.Float64Var(&config.SoilDryRate, "soil-dry-rate", 0.5, "mock mode: moisture lost per sample while the pump is off (%)")
	flag.Float64Var(&config.SoilWetRate, "soil-wet-rate", 1.0, "mock mode: moisture gained per sample while the pump is on (%)")
	flag.Float64Var(&config.SoilJitter, "soil-jitter", 0.2, "mock mode: random noise added to each soil sample (%)")
	flag.StringVar(&config.HTTPAddr, "http-addr", ":8011", "HTTP listen address for the web pages")
	flag.Float64Var(&config.Speed, "speed", 1, "time multiplier: samples and pump timers run this many times faster")
	flag.StringVar(&config.Log.Level, "log-level", "info", "log level: debug, info, warn, error")
	flag.StringVar(&config.Log.Output, "log-output", "file", "log output: stdout, stderr, file")
	flag.StringVar(&config.Log.Format, "log-format", "text", "log format: text, json")
	flag.StringVar(&config.Log.FilePath, "log-file", "gardener.log", "log file path (when log-output=file)")
	config.Log.Output = "file"
	config.Log.Format = "text"
}

// speedUp scales the sampling interval and the pump timers by Speed, so a
// simulation can run a full cycle in seconds instead of minutes.
func speedUp(sampleInterval time.Duration) time.Duration {
	if config.Speed <= 1 {
		return sampleInterval
	}
	config.MinPumpOn = time.Duration(float64(config.MinPumpOn) / config.Speed)
	config.MinPumpOff = time.Duration(float64(config.MinPumpOff) / config.Speed)
	config.MaxPumpOn = time.Duration(float64(config.MaxPumpOn) / config.Speed)
	return time.Duration(float64(sampleInterval) / config.Speed)
}

func main() {
	flag.Parse()

	if _, err := logging.NewService(config.Log); err != nil {
		log.Fatalf("Failed to initialize logger: %v", err)
	}

	slog.Info("starting gardener",
		"station", config.StationName,
		"mock", config.Mock,
		"broker", config.Broker,
		"log_level", config.Log.Level,
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// MQTT password from environment to avoid CLI process-list exposure.
	password := os.Getenv("MQTT_PASSWORD")

	// A broker is used whenever one is named, in mock mode too: that is
	// how simulated stations report to a dashboard.
	var mqttPaho *mqttclient.Paho
	if config.Broker != "" && config.Broker != "none" {
		mqttPaho = mqttclient.New(mqttclient.MQTTConfig{
			Broker:   "tcp://" + config.Broker + ":1883",
			ClientID: config.StationName,
			Username: config.Username,
			Password: password,
		})
	}

	gardener := &Gardener{sampleInterval: speedUp(10 * time.Second)}
	if err := gardener.Init(ctx, mqttPaho); err != nil {
		log.Fatalf("gardener init failed: %v", err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := gardener.Run(ctx); err != nil {
			slog.Error("gardener stopped with error", "error", err)
		}
	}()

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	select {
	case sig := <-signals:
		slog.Info("received signal, shutting down", "signal", sig)
		cancel()
		<-done
	case <-done:
	}
	slog.Info("gardener stopped")
}
