// Shows every station publishing under the gardener root topic, using
// wildcards so stations can come and go without the page changing.

const info = await fetch('/api/info').then((r) => r.json());
const root = info.root;
// Lets the page tell whether this script is running.
window.stationsStarted = true;

const host = `ws://${window.location.hostname}:8080`;
const client = mqtt.connect(host, {
    clientId: 'stations_' + Math.random().toString(16).substr(2, 8),
    reconnectPeriod: 1000,
});

const stations = new Map();

client.on('connect', () => {
    document.getElementById('connection').textContent = 'connected';
    document.getElementById('connection').className = 'badge text-bg-success';
    client.subscribe([
        `${root}/+/status`,
        `${root}/+/devices/soil/state`,
        `${root}/+/devices/pump/state`,
        `${root}/+/devices/irrigation/state`,
    ]);
});

client.on('offline', () => {
    document.getElementById('connection').textContent = 'disconnected';
    document.getElementById('connection').className = 'badge text-bg-danger';
});

client.on('error', (err) => {
    console.log('MQTT error:', err);
    const badge = document.getElementById('connection');
    badge.textContent = 'broker error';
    badge.className = 'badge text-bg-danger';
});

client.on('message', (topic, message) => {
    // <root>/<station>/<rest...>
    const parts = topic.split('/');
    const station = parts[1];
    const rest = parts.slice(2).join('/');
    const state = ensure(station);

    switch (rest) {
    case 'status':
        state.online = JSON.parse(message).status === 'online';
        break;
    case 'devices/soil/state':
        state.moisture = Number(message);
        break;
    case 'devices/pump/state':
        state.pumpOn = message.toString() === 'true';
        break;
    case 'devices/irrigation/state': {
        const status = JSON.parse(message);
        state.lowMark = status.low_mark;
        state.highMark = status.high_mark;
        break;
    }
    default:
        return;
    }
    render(station);
});

function ensure(name) {
    if (stations.has(name)) {
        return stations.get(name);
    }
    const state = { online: false, moisture: null, pumpOn: false, lowMark: null, highMark: null };
    stations.set(name, state);

    const card = document.createElement('div');
    card.className = 'col';
    card.id = 'station-' + name;
    card.innerHTML = `
      <div class="card" style="width: 18rem">
        <div class="card-header d-flex justify-content-between">
          <strong>${name}</strong>
          <span class="status badge text-bg-secondary">offline</span>
        </div>
        <div class="card-body">
          <p class="moisture display-6 text-center">–</p>
          <p class="text-center text-body-secondary">
            soil moisture <span class="marks"></span>
          </p>
          <p class="pump text-center"><span class="badge text-bg-secondary">pump</span></p>
        </div>
        <div class="card-footer d-flex gap-2">
          <button class="btn btn-sm btn-success flex-fill" data-on="true">Pump on</button>
          <button class="btn btn-sm btn-danger flex-fill" data-on="false">Pump off</button>
        </div>
      </div>`;
    card.querySelector('[data-on="true"]').onclick = () => setPump(name, true);
    card.querySelector('[data-on="false"]').onclick = () => setPump(name, false);

    // Keep the cards in name order as stations appear.
    const container = document.getElementById('stations');
    container.appendChild(card);
    for (const other of [...stations.keys()].sort()) {
        container.appendChild(document.getElementById('station-' + other));
    }
    return state;
}

function render(name) {
    const state = stations.get(name);
    const card = document.getElementById('station-' + name);

    const status = card.querySelector('.status');
    status.textContent = state.online ? 'online' : 'offline';
    status.className = 'status badge ' + (state.online ? 'text-bg-success' : 'text-bg-secondary');

    card.querySelector('.moisture').textContent =
        state.moisture === null ? '–' : state.moisture.toFixed(1) + '%';
    card.querySelector('.marks').textContent =
        state.lowMark === null ? '' : `(dry below ${state.lowMark}%, wet above ${state.highMark}%)`;

    const pump = card.querySelector('.pump .badge');
    pump.textContent = state.pumpOn ? 'pump on' : 'pump off';
    pump.className = 'badge ' + (state.pumpOn ? 'text-bg-success' : 'text-bg-secondary');
}

function setPump(name, on) {
    client.publish(`${root}/${name}/devices/pump/set`, JSON.stringify(on), { qos: 0, retain: false });
}
