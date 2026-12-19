# Uptime Kuma Topstatus

A Go service that polls the metrics of [Uptime Kuma](https://github.com/louislam/uptime-kuma), counts the monitors per state and publishes the result to MQTT and on a web dashboard with live updates. Optionally it monitors several pfSense firewalls.

The service replaced the former Node.js implementation (Express, Socket.IO, React) in [#4](https://github.com/Noschvie/uptime-kuma-topstatus/issues/4) and [#5](https://github.com/Noschvie/uptime-kuma-topstatus/issues/5). Details on configuration, API, WebSocket and development: [service/README.md](service/README.md).

## 📋 Features

- ✅ Polls the Uptime Kuma `/metrics` endpoint (interval configurable)
- 📊 Counts UP, DOWN, PENDING and MAINTENANCE
- 🔄 Publishes the counts to MQTT (MQTT 5), with Last Will (`Online` / `Offline`, retained)
- 🌐 Web dashboard rendered by the service (templ + htmx) in the look of the TasmoFleet design system, live updates via WebSocket, light / dark / auto theme, sized for the iPad
- 🛡️ Optional pfSense monitoring of several firewalls, including package updates ([pfSense monitoring](docs/PFSENSE-MONITOR.md))
- 🏠 Optional read-only monitoring of Loxone Miniservers per site, with a 24-hour history ([Loxone monitoring](docs/LOXONE-MONITOR.md))
- 🔌 List of the Tasmota devices that report to the same broker (name, version, host name, IP address, uptime)
- 🌍 Optional WAN and Dynamic DNS monitoring: public IP changes, DNS synchronization with its duration and history, notifications via MQTT ([WAN / DDNS monitoring](#-wan--ddns-monitoring))
- 🐳 One static binary in a distroless image (amd64, arm64), non-root, healthcheck without curl
- 📝 Structured logging (JSON or text), optional rotating log file
- 🚀 Graceful shutdown

## 🚀 Quick Start

```bash
cp .env.example .env        # adjust MQTT and Uptime Kuma settings
docker compose up -d uptime-topstatus
```

The dashboard is then available at `http://<host>:5000`.

`docker-compose.yml` builds the image from `service/`. Instead of building, the published image can be used:

```yaml
  uptime-topstatus:
    image: ghcr.io/noschvie/uptime-kuma-topstatus:latest   # or :development, :2026.12.15
```

Images are published for `main` (`latest`), `development`, release versions (`2026.12.15`) and commits (`sha-…`).

## ⚙️ Configuration

The settings are read from the environment or a `.env` file; see [`.env.example`](.env.example).

| Variable | Description | Required | Default |
|---|---|---|---|
| `MQTT_BROKER` | MQTT broker host name or URL (`mqtt://`, `mqtts://`, `ws://`, `wss://`) | ✅ | – |
| `MQTT_PORT` | MQTT broker port | | `1883` |
| `MQTT_USERNAME` / `MQTT_PASSWORD` | MQTT credentials | ✅ | – |
| `MQTT_KEEPALIVE` | MQTT keepalive in seconds | | `60` |
| `MQTT_TOPIC` | Topic of the metrics | ✅ | – |
| `MQTT_LWT_TOPIC` | Topic of the Last Will | | `neunzehn/UptimeKumaTopstatus/status` |
| `UPTIME_KUMA_URL` | Uptime Kuma metrics URL | ✅ | – |
| `UPTIME_KUMA_USERNAME` / `UPTIME_KUMA_PASSWORD` | Uptime Kuma credentials | ✅ | – |
| `POLL_INTERVAL` | Polling interval in seconds | | `30` |
| `WEB_PORT` | Port of the web GUI and API | | `5000` |
| `LOG_FORMAT` / `LOG_LEVEL` | `json` or `text` / `debug`, `info`, `warn`, `error` | | `json` / `info` |
| `TZ` | Time zone of the times shown in the dashboard | | UTC |
| `PFSENSE_CONFIG_FILE` | pfSense instances, see [pfSense monitoring](docs/PFSENSE-MONITOR.md) | | – |
| `LOXONE_CONFIG_FILE` | Loxone sites and Miniservers, see [Loxone monitoring](docs/LOXONE-MONITOR.md) | | – |
| `TASMOTA_TELEPERIOD` | Seconds a Tasmota device stays listed after its last `STATE` message | | `600` |
| `DDNS_HOSTNAME` | Host name to monitor; enables the WAN / DDNS monitoring, see [below](#-wan--ddns-monitoring) | | – |
| `WAN_MONITOR_INTERVAL` | WAN polling interval in seconds (60 while a synchronization is pending) | | `300` |
| `WAN_MQTT_TOPIC` | Base topic of the WAN events (`/event`) and status (`/status`) | | `neunzehn/UptimeKumaTopstatus/wan` |

All variables, including the pfSense, WAN and log file settings: [service/README.md](service/README.md#configuration).

## 📊 MQTT Output

Every poll publishes to `MQTT_TOPIC`:

```json
{
  "Timestamp": "14:30:45",
  "UP": 42,
  "DOWN": 2,
  "MAINTENANCE": 1,
  "PENDING": 0
}
```

The Last Will topic (`MQTT_LWT_TOPIC`) carries `Online` while the service is connected and `Offline` after it stopped or lost the connection (retained, as Tasmota does). The Node.js implementation sent `online` / `offline` in lower case.

## 🌍 WAN / DDNS Monitoring

Enabled when `DDNS_HOSTNAME` is set. Every `WAN_MONITOR_INTERVAL` seconds the service reads, read-only, the public IPv4 address (`WAN_PUBLIC_IP_URL`, default api.ipify.org), the A record of the host name (asked directly at the authoritative name servers, or `DDNS_DNS_SERVER`) and optionally the WAN address of a pfSense instance (`WAN_PFSENSE_INSTANCE`, `PFSENSE_WAN_INTERFACE`). It detects public IP changes and tracks how long the DNS record needs to follow (`synchronized`, `pending`, `delayed` after `DDNS_SYNC_TIMEOUT`, `failed`).

- The history is kept in `data/wan-monitor.json`; mount `/app/data` as a volume (`WAN_STATE_FILE`, `WAN_HISTORY_MAX`).
- Every event (`public_ip_changed`, `sync_completed`, `sync_delayed`, `source_unavailable`, ...) is published as JSON to `<WAN_MQTT_TOPIC>/event` (QoS 1), the status retained to `<WAN_MQTT_TOPIC>/status`. Notifications are sent by Home Assistant or another automation.
- View: `/wan`; API: `GET /api/wan/status`, `GET /api/wan/history`.

The variables are described in [`.env.example`](.env.example).

## 🏠 Home Assistant Integration

`state_topic` is the `MQTT_TOPIC` of the service (`neunzehn/UptimeKumaTopstatus/metrics` in `.env.example`); the examples below assume it.

```yaml
# configuration.yaml
mqtt:
  sensor:
    - name: "Uptime Kuma - Services UP"
      state_topic: "neunzehn/UptimeKumaTopstatus/metrics"
      value_template: "{{ value_json.UP }}"
      unit_of_measurement: "services"
      icon: mdi:check-circle

    - name: "Uptime Kuma - Services DOWN"
      state_topic: "neunzehn/UptimeKumaTopstatus/metrics"
      value_template: "{{ value_json.DOWN }}"
      unit_of_measurement: "services"
      icon: mdi:alert-circle

    - name: "Uptime Kuma - Services Maintenance"
      state_topic: "neunzehn/UptimeKumaTopstatus/metrics"
      value_template: "{{ value_json.MAINTENANCE }}"
      unit_of_measurement: "services"
      icon: mdi:wrench

    - name: "Uptime Kuma - Services Pending"
      state_topic: "neunzehn/UptimeKumaTopstatus/metrics"
      value_template: "{{ value_json.PENDING }}"
      unit_of_measurement: "services"
      icon: mdi:clock-outline

  binary_sensor:
    - name: "Uptime Kuma Topstatus Online"
      state_topic: "neunzehn/UptimeKumaTopstatus/status"
      payload_on: "Online"
      payload_off: "Offline"
      device_class: connectivity
```

## 🌐 Web GUI and API

| Path | Content |
|---|---|
| `/` | Uptime Kuma dashboard |
| `/pfsense` | pfSense dashboard |
| `/loxone`, `/loxone/{site}` | Loxone site overview and dashboard per site (only when Miniservers are configured) |
| `/tasmota` | Tasmota devices (sortable table, the IP address links to the web UI of the device) |
| `/wan` | WAN / DDNS view (requires `DDNS_HOSTNAME`) |
| `GET /api/health` | 200 when started and connected to MQTT, else 503 |
| `GET /api/metrics`, `GET /api/metrics/history` | last result, last 100 results |
| `GET /api/mqtt/status` | MQTT connection state |
| `GET /api/pfsense/devices` | state of every pfSense instance |
| `GET /api/loxone/sites`, `GET /api/loxone/miniservers/{id}/history` | Loxone sites with their Miniservers, 24-hour history of one Miniserver |
| `GET /api/tasmota/devices`, `/api/tasmota/status`, `/api/tasmota/device/{hostname}` | Tasmota devices seen within the teleperiod, connection state, one device |
| `GET /api/wan/status`, `GET /api/wan/history` | WAN / DDNS state, synchronization history (`?limit=`) |
| `GET /ws` | WebSocket with live events (`metrics_update`, `metrics_history`, `mqtt_status`, `pfsense_devices_update`, `tasmota_devices_update`, `wan_status_update`, `loxone_sites_update`); replaces Socket.IO |

### Reverse Proxy (Nginx)

The WebSocket only accepts connections from the same origin, so the proxy has to pass on the `Host` header.

```nginx
server {
    listen 80;
    server_name status.example.com;

    location / {
        proxy_pass http://localhost:5000;
        proxy_http_version 1.1;

        # WebSocket support
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_read_timeout 1d;
    }
}
```

### Reverse Proxy (Traefik)

```yaml
labels:
  - "traefik.enable=true"
  - "traefik.http.routers.topstatus.rule=Host(`status.example.com`)"
  - "traefik.http.services.topstatus.loadbalancer.server.port=5000"
```

## 🛠 Troubleshooting

```bash
# Logs
docker logs -f uptime-topstatus

# Health and MQTT state
curl http://localhost:5000/api/health
curl http://localhost:5000/api/mqtt/status

# Last Uptime Kuma result
curl http://localhost:5000/api/metrics
```

The dashboard shows the state of the live connection and of MQTT in the status bar at the bottom, and a warning when the last Uptime Kuma poll failed. Its design follows TasmoFleet; see [docs/design/tasmofleet-reference.md](docs/design/tasmofleet-reference.md) for the reference version and the deviations.

## 🧪 Development

```bash
cd service
go test -race ./...
go run ./cmd/uptime-kuma-topstatus
```

See [service/README.md](service/README.md#development).

## 🤝 Contributing

Pull requests are welcome! For larger changes, please open an issue first.

## 🔄 Changelog

See [CHANGELOG.md](CHANGELOG.md) for notable changes.

---

## License

[GNU Affero General Public License v3.0 or later](LICENSE) (`AGPL-3.0-or-later`).
