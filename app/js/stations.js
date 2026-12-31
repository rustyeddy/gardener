// Shows every station publishing under the gardener root topic, using
// wildcards so stations can come and go without the page changing.
//
// Each station's card charts its soil moisture over the last few minutes,
// with the pump's running periods shaded and the dry and wet marks drawn
// as dashed lines. The history lives in this page: it starts when the page
// loads and is cleared on reload.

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
        state.history.push({ t: Date.now(), v: state.moisture });
        break;
    case 'devices/pump/state': {
        const pumpOn = message.toString() === 'true';
        if (pumpOn && !state.pumpOn) {
            state.pumpSince = Date.now();
        } else if (!pumpOn && state.pumpOn) {
            state.pumpPeriods.push({ from: state.pumpSince, to: Date.now() });
            state.pumpSince = null;
        }
        state.pumpOn = pumpOn;
        break;
    }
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
    const state = {
        online: false, moisture: null, pumpOn: false, lowMark: null, highMark: null,
        // Soil samples and the periods the pump was on, for the chart.
        history: [], pumpPeriods: [], pumpSince: null,
    };
    stations.set(name, state);

    const card = document.createElement('div');
    card.className = 'col';
    card.id = 'station-' + name;
    card.innerHTML = `
      <div class="card" style="width: 22rem">
        <div class="card-header d-flex justify-content-between">
          <strong>${name}</strong>
          <span class="status badge text-bg-secondary">offline</span>
        </div>
        <div class="card-body">
          <p class="moisture display-6 text-center">–</p>
          <p class="text-center text-body-secondary">
            soil moisture <span class="marks"></span>
          </p>
          <canvas class="history w-100" width="320" height="96" aria-label="soil moisture history"></canvas>
          <p class="text-center text-body-secondary small mb-0">last ${HISTORY_SECONDS / 60} minutes</p>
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

    drawHistory(state, card.querySelector('.history'));
}

// ---- Moisture history ----

// How far back the chart reaches. Samples are kept only for this long.
const HISTORY_SECONDS = 180;

function drawHistory(state, canvas) {
    const now = Date.now();
    const cutoff = now - HISTORY_SECONDS * 1000;
    while (state.history.length && state.history[0].t < cutoff) {
        state.history.shift();
    }
    state.pumpPeriods = state.pumpPeriods.filter((p) => p.to >= cutoff);

    // Draw at the display's resolution.
    const ratio = window.devicePixelRatio || 1;
    const w = canvas.clientWidth || canvas.width;
    const h = canvas.clientHeight || canvas.height;
    if (canvas.width !== w * ratio || canvas.height !== h * ratio) {
        canvas.width = w * ratio;
        canvas.height = h * ratio;
    }
    const ctx = canvas.getContext('2d');
    ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
    ctx.clearRect(0, 0, w, h);

    const x = (t) => w - ((now - t) / (HISTORY_SECONDS * 1000)) * w;
    const y = (v) => h - (v / 100) * h;

    // Where the pump ran.
    ctx.fillStyle = 'rgba(25, 135, 84, 0.12)';
    const periods = state.pumpOn
        ? [...state.pumpPeriods, { from: state.pumpSince, to: now }]
        : state.pumpPeriods;
    for (const p of periods) {
        ctx.fillRect(x(p.from), 0, Math.max(1, x(p.to) - x(p.from)), h);
    }

    // The dry and wet marks.
    ctx.strokeStyle = '#6c757d';
    ctx.setLineDash([4, 4]);
    ctx.lineWidth = 1;
    for (const mark of [state.lowMark, state.highMark]) {
        if (mark === null) continue;
        ctx.beginPath();
        ctx.moveTo(0, y(mark));
        ctx.lineTo(w, y(mark));
        ctx.stroke();
    }
    ctx.setLineDash([]);

    // The moisture line.
    if (state.history.length >= 2) {
        ctx.strokeStyle = '#0d6efd';
        ctx.lineWidth = 1.5;
        ctx.beginPath();
        state.history.forEach((s, i) => (i ? ctx.lineTo(x(s.t), y(s.v)) : ctx.moveTo(x(s.t), y(s.v))));
        ctx.stroke();
    } else {
        ctx.fillStyle = '#6c757d';
        ctx.font = '12px sans-serif';
        ctx.fillText('waiting for readings…', 8, h / 2);
    }
}

function setPump(name, on) {
    client.publish(`${root}/${name}/devices/pump/set`, JSON.stringify(on), { qos: 0, retain: false });
}
