// The station page subscribes to this station's topics. It learns them
// from the server, which puts the station's name in the prefix.
async function topicPrefix() {
    const info = await fetch('/api/info').then((r) => r.json());
    return info.prefix;
}

const clientId = 'mqttjs_' + Math.random().toString(16).substr(2, 8);

// The broker's WebSocket listener; the browser cannot open raw MQTT.
const host = `ws://${window.location.hostname}:8080`;

const options = {
    keepalive: 60,
    clientId: clientId,
    protocolId: 'MQTT',
    protocolVersion: 4,
    clean: true,
    reconnectPeriod: 1000,
    connectTimeout: 30 * 1000,
}

const client = mqtt.connect(host, options);
client.on('error', (err) => {
    console.log('Connection error: ', err);
    client.end();
})

client.on('reconnect', () => {
    console.log('Reconnecting...');
})

// The station's topic prefix, resolved once the page has loaded.
let prefix = '';

client.on('connect', async () => {
    prefix = await topicPrefix();
    for (const device of ['env', 'soil', 'pump']) {
        client.subscribe(`${prefix}/devices/${device}/state`, (err) => {
            if (err) { console.log("subscribe error: ", err); }
        });
    }
})

client.on('message', (topic, message) => {
    console.log(topic, " => ", message.toString());

    // Topics are <prefix>/devices/<name>/state; the device name is the
    // part right after this station's prefix.
    const deviceName = topic.slice(prefix.length + 1).split('/')[1];

    switch (deviceName) {
    case "env": {
        const msg = JSON.parse(message);
        document.getElementById("temperature").innerHTML = msg.temperature;
        document.getElementById("pressure").innerHTML = msg.pressure;
        document.getElementById("humidity").innerHTML = msg.humidity;
        break;
    }
    case "soil":
        document.getElementById("soil").innerHTML = Number(message).toFixed(1);
        break;
    case "pump":
        document.getElementById("pump").innerHTML = message.toString() === 'true' ? 'on' : 'off';
        break;
    }
});

async function setPump(on) {
    const prefix = await topicPrefix();
    client.publish(`${prefix}/devices/pump/set`, JSON.stringify(on), { qos: 0, retain: false })
}

function On() { setPump(true) }
function Off() { setPump(false) }

document.getElementById("on").addEventListener('click', On);
document.getElementById("off").addEventListener('click', Off);
