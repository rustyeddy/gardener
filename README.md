# Garden Station 🌱

Garden Station is an automated watering system IoT project built with the Otto framework. It demonstrates clean device/messaging architecture with real-world sensors and actuators.

## Features

### 📊 **Sensors**
- **BME280**: Temperature, humidity, and pressure monitoring
- **VH400**: Soil moisture measurement with configurable wet/dry thresholds
- **GPIO Buttons**: Manual pump control override

### 🔧 **Actuators**  
- **Water Pump**: Automated watering based on soil moisture levels
- **LED Indicators**: Visual status indicators (white, blue, green, yellow, red)
- **OLED Display**: Real-time sensor data and system status

### 🌐 **Connectivity**
- **Web Interface**: Full-featured UI at http://localhost:8011
- **MQTT Integration**: Sensor data publishing and remote control
- **RESTful API**: JSON endpoints for integration

### 🧪 **Development Features**
- **Mock Mode**: Complete hardware simulation for testing
- **Local Messaging**: No external dependencies for development
- **Flexible MQTT**: Public broker support or custom broker configuration

## Quick Start

### Development Mode (No Hardware Required)
```bash
# Fully mocked hardware, no broker needed
go run . -mock

# Web interface: http://localhost:8011
```

In mock mode the soil sensor dries from 25% down to 10% and then jumps
back to 70%, so the pump can be seen cycling without any hardware.

### Hardware Deployment
```bash
# Connect real sensors and run against the broker host "otto"
./garden-station

# With a custom MQTT broker
./garden-station -mqtt-broker your.broker.com
```

## Command Line Options
- `-mock`: Use virtual GPIO and mock sensors (default false)
- `-mqtt-broker host`: Broker hostname; port 1883 is assumed (default `otto`)
- `-dry-threshold`, `-wet-threshold`: Soil moisture (%) at which the pump
  starts and stops (default 20 and 60)
- `-min-pump-on`, `-min-pump-off`: Shortest time the pump runs once
  started or stays off once stopped (default 10s each)
- `-max-pump-on`: Safety cutoff for continuous pumping; the pump is
  stopped after this long whatever the moisture (default 10m, `0` to disable)
- `-soil-window`: Number of soil readings averaged before a decision
  (default 3, `1` for no smoothing)

## How It Works

### Automated Watering Logic
1. **Monitor**: The VH400 sensor measures soil moisture every 10 seconds
2. **Smooth**: The last few readings are averaged, so one odd reading
   cannot trigger a change
3. **Evaluate**: The controller compares the average with the dry and
   wet thresholds
4. **Act**: It starts the pump when the soil is dry and stops it when wet,
   respecting the minimum on and off times and the maximum run time
5. **Display**: The OLED shows soil moisture and pump state
6. **Report**: Sensor data and the controller's status are published over
   MQTT

The physical on and off buttons, the web interface and remote MQTT
commands can all switch the pump. The controller adopts whatever state the
pump reports, so its safety cutoff also covers a pump started elsewhere.

## MQTT Topics

All topics are under `gardener`; state values are retained.

| Topic | Payload |
|---|---|
| `gardener/status` | `online` / `offline` for the whole station |
| `gardener/devices/soil/state` | Soil moisture, a JSON number |
| `gardener/devices/env/state` | `{"temperature": …, "humidity": …, "pressure": …}` |
| `gardener/devices/pump/state` | `true` / `false` |
| `gardener/devices/pump/set` | Publish `true` / `false` to switch the pump |
| `gardener/devices/on/state`, `…/off/state` | Physical button state |
| `gardener/devices/irrigation/state` | The controller's status (see below) |

The controller's status is published after every sample:

```json
{
  "moisture": 32.5,
  "moisture_raw": 31.0,
  "pump_on": false,
  "low_mark": 20,
  "high_mark": 60,
  "last_switch": "2026-05-01T12:10:00Z",
  "last_sample": "2026-05-01T12:20:00Z",
  "samples_in_window": 3,
  "window_size": 3
}
```

Every device also has `status`, `event` and `meta` topics; see the
[otto README](https://github.com/rustyeddy/otto#topic-scheme).

### Web Interface Features
- Real-time soil moisture display with pump status
- Environmental data (temperature, humidity, pressure)
- Manual pump control buttons
- Station information and network details

## Architecture

Built on the Otto framework:

- **Devices** (`gardener.go`): Sensors, pump, buttons and display come
  from the `devices` library, in mock or real form.
- **Wiring**: Every device is registered with an `otto` `messenger.Registry`
  and wired to its topics with `WireSource` and `WireDuplex`, so publishing,
  retained state and the station last-will are handled by the framework.
- **Controller** (`internal/irrigation`): The watering decision. It reads
  the soil and pump state the registry caches, commands the pump and
  publishes its status like any other device. It has no dependencies on
  hardware or MQTT, which is what lets its tests drive a clock.
- **Fallbacks**: Without a broker, or when the broker cannot be reached,
  gardener keeps running locally with a stand-in bus.


