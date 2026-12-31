target	= garden-station

all: test garden-station

garden-station:
	go build -v

run:
	go run -v .

run-mock:
	go run -v . -mock

strip:
	go build -ldflags="-s -w" -v -o "${target}_strip" .

pi:
	env GOOS=linux GOARCH=arm GOARM=7 go build -ldflags="-s -w" -v -o "${target}_pi" .

zero:
	env GOOS=linux GOARCH=arm GOARM=6 go build -ldflags="-s -w" -v -o "${target}-zero"

serve:
	go run -v . -mock -mqtt-broker none

# Simulation: four stations against the MQTT broker on this machine.
# Each station is its own process, as it would be on real hardware. The
# stations differ in how fast their soil dries and how wet they start, so
# they do not cycle together. Logs go to tmp/simulate/*.log.
SIM_DIR    = tmp
SIM_LOGS   = tmp/simulate
SIM_BIN    = tmp/garden-station
SIM_BROKER = 127.0.0.1
SIM_SPEED  = 20
# name:drying rate (percent per sample with the pump off)
STATIONS   = bed-1:0.2 bed-2:0.4 bed-3:0.6 bed-4:0.8

simulate:
	@mkdir -p $(SIM_LOGS)
	@rm -f $(SIM_LOGS)/*.log
	go build -o $(SIM_BIN) . || exit 1
	@n=0; for st in $(STATIONS); do \
		n=$$((n+1)); \
		nohup $(SIM_BIN) -mock -station-name $${st%%:*} -http-addr :$$((8010+$$n)) \
			-mqtt-broker $(SIM_BROKER) -speed $(SIM_SPEED) \
			-soil-initial $$((5 + 20*$$n)) -soil-dry-rate $${st##*:} \
			-log-output stdout > $(SIM_LOGS)/$${st%%:*}.log 2>&1 & \
		echo "started $${st%%:*} on :$$((8010+$$n)) (log $(SIM_LOGS)/$${st%%:*}.log)"; \
	done
	@echo "Dashboard: http://localhost:8011/stations.html"
	@echo "Stop with: make simulate-stop"

simulate-stop:
	@-pkill -f '$(SIM_BIN) -mock -station-name' && echo "stopped" || echo "no simulated stations running"

test:
	go test ./...

test-v:
	go test -v ./...

$(SUBDIRS):
	$(MAKE) -C $@

.PHONY: all test build simulate simulate-stop $(SUBDIRS)
