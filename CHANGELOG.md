# Changelog

All notable changes to this project will be documented in this file.

The format is based on "Keep a Changelog" and aims to make it easy for
contributors and users to follow meaningful changes over time.

Unreleased
----------

### Added
- **WAN and Dynamic DNS monitoring** (#3, backend): with `DDNS_HOSTNAME` set, the service polls every `WAN_MONITOR_INTERVAL` seconds (default 300, every minute while a synchronization is pending) the WAN address of a pfSense instance (`GET /api/v2/status/interfaces`, read-only), the public IPv4 address (api.ipify.org) and the A record of the hostname, asked directly at the authoritative name servers (or `DDNS_DNS_SERVER`). It detects public IP changes, tracks the synchronization of the record (`synchronized`, `pending`, `delayed` after `DDNS_SYNC_TIMEOUT`, `failed` when not verifiable) with its duration, and keeps the history in `data/wan-monitor.json` (new volume `/app/data`). Failed requests keep the last valid values and never complete a synchronization. `GET /api/wan/status`, `GET /api/wan/history` and the WebSocket event `wan_status_update`. Dashboard view and notifications follow.
- **Tasmota view of the web GUI**: `/tasmota` lists the Tasmota devices with device name, version, host name, IP address and uptime, the device count and the last update; the IP address links to the web UI of the device. The columns can be sorted (default: host name), the table updates live on `tasmota_devices_update`. No highlighting and no reboot detection, as decided for the port.
- **Tasmota device list of the Go service**: the Tasmota monitor of the Node.js implementation is ported without highlighting: devices from the MQTT discovery messages, listed while their `tele/<topic>/STATE` is at most `TASMOTA_TELEPERIOD` seconds old; `GET /api/tasmota/devices`, `/status`, `/device/{hostname}` and the WebSocket event `tasmota_devices_update` (throttled, the last change is no longer dropped).
- **pfSense view of the web GUI** (#5): `/pfsense` shows every configured firewall as in the React dashboard (status, temperature, CPU and memory usage, load average, CPU model, package updates with versions, a warning for stale package results, last successful checks) and updates live on every pfSense poll. Times include the time of day (the React card showed only the date).
- **Web GUI of the Go service** (#5, phase 2 of the Go migration): the service serves its own dashboard at `/`, rendered with templ and updated with htmx through the WebSocket, replacing the React frontend step by step. First view: Uptime Kuma (status cards, overview, last update and metrics time, MQTT and live connection state, a warning when the last poll failed). Light and dark theme (system setting or toggle), favicons and all assets embedded in the binary. The pfSense view follows.
- **WebSocket of the Go service** (#4): `GET /ws` replaces Socket.IO and sends JSON messages `{type, data}` with the events of the Node.js implementation (`metrics_update`, `metrics_history`, `pfsense_devices_update`, `mqtt_status`), the current state on connect, same-origin connections only; slow clients are disconnected. The React build is not embedded into the Go binary; the viewer is replaced in phase 2 (#5).
- **pfSense collector of the Go service** (#4): polls system metrics and package updates of every configured instance through the pfSense REST API, with independent status per check, the last package result kept on failure, no redirects, and redacted failure logs; `GET /api/pfsense/devices` with the snapshot of the Node.js implementation. TLS certificates are verified against the system trust store or `caCertPath`; verification is only skipped with `tlsInsecureSkipVerify` / `PFSENSE_TLS_INSECURE`. An unreadable CA file stops the start, as in Node.js.
- **Uptime Kuma poller of the Go service** (#4): polls `UPTIME_KUMA_URL` every `POLL_INTERVAL` seconds and publishes the counts per state to `MQTT_TOPIC` with the payload of the Node.js implementation; `GET /api/metrics` and `GET /api/metrics/history` as in Node.js. The metrics are parsed as Prometheus samples instead of by the last character of each line; a response without `monitor_status` samples (e.g. a login page) is reported as error instead of publishing zeros; results are kept for the dashboard also while MQTT is disconnected.
- **MQTT connection of the Go service** (#4): MQTT 5 via paho autopaho with the topics of the Node.js implementation: `Online` after every connect, `Offline` as last will and on shutdown, both retained. The payloads follow the Tasmota LWT convention; Node.js sent `offline` in lower case. Connects in the background with retry every 5 seconds and renews subscriptions after every reconnect; `GET /api/mqtt/status` as in Node.js; `/api/health` answers 503 while MQTT is not connected. `MQTT_BROKER` also accepts a URL (`mqtts://`, `ws://`).
- **Go service skeleton** (#4, phase 1 of the Go migration): `service/` holds the Go implementation of the backend, following the layout of phylax-syslog-service. It loads the existing configuration (`.env`, `config/pfsense.json`, `PFSENSE_INSTANCES` and the legacy `PFSENSE_*` variables) with strict validation, logs with slog, serves `GET /api/health` and shuts down gracefully. MQTT, the pollers, the REST API and the WebSocket follow; the Node.js implementation stays in production until then. Docker image `ghcr.io/noschvie/uptime-kuma-topstatus-service` (amd64, arm64, distroless). pfSense certificate verification can only be skipped explicitly (`tlsInsecureSkipVerify`, `PFSENSE_TLS_INSECURE`).
- **GitHub workflows from phylax-syslog-service**: *Test* (Go: `go mod tidy -diff`, gofmt, vet, `go test -race`, image build; Node.js: tests and frontend build), *Docker Build & Push* for both images, *Create Release* with date versions `vYYYY.MM.DD` (updates CHANGELOG.md, merges development into main, tags and starts the image builds), *Cleanup GHCR Images*, Dependabot for npm, Go modules, Docker base images and actions, and a pull request template.

### Changed
- **Docker image and Compose use the Go service** (#5): `ghcr.io/noschvie/uptime-kuma-topstatus` is now built from `service/` (linux/amd64 and linux/arm64, distroless) and also published as `uptime-kuma-topstatus-service`; `docker-compose.yml` builds `./service` and checks the health with the binary instead of curl. The volumes stay the same.
- *Docker Build & Push* replaces *Build and Push Uptime Kuma Topstatus*: images are also built for `feature/**` branches and pull requests (without push), release tags use the date version (`v2026.12.15` → `2026.12.15`), SHA tags are `sha-<sha>`.
- Show pfSense package update counts, affected versions, and the last successful check in the dashboard, including an explicit warning for stale results.
- Monitor installed pfSense packages and available updates via the read-only REST API, exposing versions, counts, and the last successful check through the device API and Socket.IO.
- Report package polling failures independently of system metrics while retaining the last successful result.
- Check npm production and development dependencies for known vulnerabilities on pushes, pull requests, and a weekly schedule.

### Removed
- **Node.js implementation** (#5): the Go service in `service/` replaces the Express backend, Socket.IO and the React/Vite frontend (`backend/`, `frontend/`, `tests/`, `package.json`, `vite.config.js`, the root `Dockerfile`, the npm workflow and Dependabot entry, `docs/STYLING-STRATEGY.md`). The Tasmota monitor is ported without highlighting (see *Added*). When switching over: the Last Will payloads are `Online` / `Offline` instead of lower case (adjust Home Assistant `payload_on` / `payload_off`), and a self-signed pfSense certificate needs `caCertPath` or `tlsInsecureSkipVerify` / `PFSENSE_TLS_INSECURE=true`.
- Leftovers of the former Flask implementation (#4): `USE_PRODUCTION_SERVER` and `FLASK_SECRET_KEY` (in `.env.example`, README and the unused Node.js config field), the unused template `frontend/templates/index.html` with `frontend/static/js/socket.io.min.js` and the `scripts/download-libs.*` scripts that downloaded it, and the outdated guides `docs/FAVICON-SETUP.md` and `docs/LOG-PERMISSION-FIX.md`. The README describes the Node.js project structure and npm commands instead of Python.

### Fixed
- MQTT: a subscription made by a message handler while the client was connecting (e.g. on a retained message) was only registered and reached the broker after the next reconnect.

Example entry
-------------
```markdown
### Fixed
- Prevent crash when X is missing on startup (PR #123)
```
