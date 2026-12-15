# Uptime Kuma Topstatus – Go service

Go implementation of Uptime Kuma Topstatus: the backend (phase 1 of the Go
migration, [#4](https://github.com/Noschvie/uptime-kuma-topstatus/issues/4))
and the web GUI (phase 2,
[#5](https://github.com/Noschvie/uptime-kuma-topstatus/issues/5)).
It follows the layout of
[phylax-syslog-service](https://github.com/Noschvie/phylax-syslog-service)
(`cmd/`, `internal/`, slog logging, distroless image).

It replaced the former Node.js implementation (Express, Socket.IO, React).
The notes below on differences to Node.js are meant for the switch-over.

## Status

| Part | State |
|---|---|
| Configuration (`.env`, `config/pfsense.json`, legacy `PFSENSE_*`) | done |
| Logging (slog, optional rotating `SERVICE_LOG_FILE`) | done |
| HTTP server, `GET /api/health`, graceful shutdown | done |
| MQTT connection, `GET /api/mqtt/status` | done |
| Uptime Kuma poller, `GET /api/metrics`, `GET /api/metrics/history` | done |
| pfSense collector, `GET /api/pfsense/devices` | done |
| Tasmota device list, `GET /api/tasmota/*` | done |
| Viewer: Tasmota view | done |
| WebSocket `GET /ws` (replaces Socket.IO) | done |
| Embedded React build | dropped, replaced by the viewer of phase 2 ([#5](https://github.com/Noschvie/uptime-kuma-topstatus/issues/5)) |
| Viewer (templ + htmx): layout, theme, Uptime Kuma view | done |
| Viewer: pfSense view | done |
| Remove React, Vite and the Node.js backend | done |
| WAN and DDNS monitoring: backend, `GET /api/wan/*` ([#3](https://github.com/Noschvie/uptime-kuma-topstatus/issues/3)) | done |
| WAN and DDNS monitoring: view `/wan` | done |
| WAN and DDNS monitoring: notifications (MQTT events) | done |

## Layout

```
service/
├── cmd/uptime-kuma-topstatus/   main: start, signals, `version`, `healthcheck`
└── internal/
    ├── config/                  environment, .env, pfSense instances
    ├── health/                  report of GET /api/health
    ├── httpapi/                 HTTP routes
    ├── logging/                 slog logger
    ├── mqtt/                    broker connection (paho autopaho, MQTT 5)
    ├── pfsense/                 pfSense REST API collector
    ├── uptimekuma/              poller of the Uptime Kuma /metrics endpoint
    ├── viewer/                  web GUI: templ components, static/ (embedded)
    ├── wan/                     WAN and Dynamic DNS monitoring
    └── ws/                      WebSocket hub of GET /ws
```

## Development

```bash
cd service
go test -race ./...
go tool templ generate                  # after changing a .templ file
go run ./cmd/uptime-kuma-topstatus      # reads .env from the working directory
go run ./cmd/uptime-kuma-topstatus version
```

## Configuration

The variable names and defaults are those of the Node.js implementation (see
`.env.example` in the repository root). Differences:

| Variable | Default | Note |
|---|---|---|
| `LOG_FORMAT` | `json` | `json` or `text` |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `SERVICE_LOG_FILE` | – | e.g. `/app/logs/service.log`; rotated and compressed (`SERVICE_LOG_MAX_SIZE` MB, `SERVICE_LOG_MAX_BACKUPS`, `SERVICE_LOG_MAX_AGE` days) |
| `WEB_HOST` | `0.0.0.0` | new |
| `MQTT_LWT_TOPIC` | `neunzehn/UptimeKumaTopstatus/status` | was fixed in Node.js |
| `MQTT_CLIENT_ID` | `uptime-kuma-topstatus-<ms>` | was fixed in Node.js |
| `PFSENSE_TLS_INSECURE` | `false` | see below |

`MQTT_BROKER` may also be a URL (`mqtt://`, `mqtts://`, `ws://`, `wss://`);
a plain host name uses `MQTT_PORT` as before.

Invalid values stop the start with an error naming the variable (Node.js
fell back to `NaN` or `false`). Booleans accept only `true` and `false`.

### pfSense TLS

The Node.js implementation disabled certificate verification whenever no CA
certificate was configured. The Go service verifies against the system trust
store, or against `caCertPath` / `PFSENSE_CA_CERT_PATH`. Verification is only
skipped when enabled explicitly, per instance with
`"tlsInsecureSkipVerify": true` in `config/pfsense.json` or for all instances
with `PFSENSE_TLS_INSECURE=true`.

## MQTT

The connection uses MQTT 5 (paho autopaho, as smart-irrigation-service), so
the broker must support MQTT 5 (Mosquitto 1.6 or newer, EMQX). Topics and
payloads follow the Tasmota LWT convention (`Online`/`Offline`):

| Topic | Payload | When |
|---|---|---|
| `MQTT_LWT_TOPIC` | `Online` (QoS 1, retained) | after every connect |
| `MQTT_LWT_TOPIC` | `Offline` (QoS 1, retained) | on shutdown, and as last will |

The Node.js implementation sent `offline` in lower case; consumers that
compare the payload case-sensitively need `Offline` now.

The service starts also while the broker is unreachable and retries every
5 seconds; subscriptions are renewed after every reconnect. Until the
connection is up, `GET /api/health` answers 503 with `"mqtt": "not_ready"`
(the Node.js implementation answered 200 once the MQTT client existed, even
while it was disconnected).

## Uptime Kuma

Every `POLL_INTERVAL` seconds (after the end of the previous poll) the
service fetches `UPTIME_KUMA_URL` with basic auth, counts the
`monitor_status` samples per state and publishes to `MQTT_TOPIC` (QoS 0):

```json
{"Timestamp":"10:11:12","UP":42,"DOWN":1,"MAINTENANCE":0,"PENDING":0}
```

`Timestamp` is the local time (`TZ`). The last 100 results are kept for the
dashboard. Differences to the Node.js implementation:

- Each line is parsed as a Prometheus sample (labels with quoted values,
  optional timestamp) instead of reading its last character. Values other
  than 0–3 are ignored with a warning.
- A response without any `monitor_status` sample (e.g. a login page) or
  with an HTTP status other than 200 is an error; nothing is published.
  Node.js published zeros for such a page.
- The result is kept for the dashboard also while MQTT is disconnected;
  only the MQTT message is skipped. Node.js dropped the result then.
- The first poll waits up to 10 seconds for the broker.

## pfSense

Each enabled instance of `config/pfsense.json` is polled every
`pollIntervalSeconds` (after the end of the previous poll) through the
pfSense REST API package: `GET /api/v2/status/system` for the metrics and
`GET /api/v2/system/packages` for installed packages and updates, both with
the `X-API-Key` header, in parallel and with their own status. A failing
package check keeps its last result (marked stale in the dashboard). Redirects
are not followed. Failures are logged with the request and response, the API
key and sensitive fields redacted.

`GET /api/pfsense/devices` returns the snapshots with the field names of the
Node.js implementation.

## Tasmota

The service lists the Tasmota devices that report to the same broker, as
the Tasmota monitor of the Node.js implementation did. It subscribes to the
retained discovery messages `tasmota/discovery/+/config` (topic, host name,
IP address, device name, version) and, for every device, to its telemetry
topic `tele/<topic>/STATE` (built from the device's full topic and prefix).
A device is listed while its last `STATE` message is at most
`TASMOTA_TELEPERIOD` seconds old (default 600), sorted by host name. A
deleted (empty) discovery message removes the device.

| Path | Content |
|---|---|
| `GET /api/tasmota/devices` | `{"success", "count", "devices", "timestamp"}`; each device with `hostname`, `ipaddress`, `devicename`, `version`, `uptime`, `uptimeSec`, `lastSeen` (Unix time), `topic` |
| `GET /api/tasmota/status` | `{"success", "connected", "deviceCount", "mqtt"}` |
| `GET /api/tasmota/device/{hostname}` | `{"success", "device"}`, 404 if not listed |

Changes are sent as WebSocket event `tasmota_devices_update`, at most once
per `TASMOTA_BROADCAST_THROTTLE_MS` (default 2000); unlike Node.js, the last
change within the interval is sent at its end instead of being dropped.
Not ported: `GET /api/tasmota/metrics` (internal counters) and the
highlighting (`TASMOTA_HIGHLIGHT*`, `TASMOTA_LOW_UPTIME_COLOR`,
`TASMOTA_LINE_OPTION`; still accepted, without effect).

## WAN and Dynamic DNS

Read-only monitoring of the public IPv4 address and the Dynamic DNS record
([#3](https://github.com/Noschvie/uptime-kuma-topstatus/issues/3)), for a
firewall behind an upstream NAT router whose private WAN address does not
change when the public one does. Enabled when `DDNS_HOSTNAME` is set. It
never triggers a DDNS update or changes the firewall.

| Variable | Default | |
|---|---|---|
| `DDNS_HOSTNAME` | – | fully qualified hostname, e.g. `myhome.duckdns.org` |
| `WAN_PFSENSE_INSTANCE` | – | ID in `config/pfsense.json`; its WAN address is shown (no effect on the sync state) |
| `PFSENSE_WAN_INTERFACE` | `wan` | internal name, description or hardware interface |
| `WAN_MONITOR_INTERVAL` | `300` | seconds; every 60 s while a synchronization is pending |
| `DDNS_SYNC_TIMEOUT` | `900` | seconds until a pending synchronization counts as delayed |
| `WAN_PUBLIC_IP_URL` | `https://api.ipify.org` | answers with the address as plain text; asked over IPv4 only |
| `DDNS_DNS_SERVER` | – | `host` or `host:port`; empty means the authoritative name servers of the zone |
| `WAN_STATE_FILE` | `data/wan-monitor.json` | history, relative to the working directory (`/app`) |
| `WAN_HISTORY_MAX` | `500` | stored sync records and events, each |
| `WAN_MQTT_TOPIC` | `neunzehn/UptimeKumaTopstatus/wan` | base topic of the MQTT messages (see below) |

Every poll asks the three sources in parallel: the pfSense WAN address
(`GET /api/v2/status/interfaces` of the configured instance), the public
address and the A record. The record is asked directly at the authoritative
name servers (found via the NS records of the parent zones, cached for an
hour), so the measured time is that of the provider and not of a resolver
cache.

A changed public address opens a *sync record* (detection time, previous and
new address). It is completed when the record shows the new address, with
the duration from the detection; the detection itself is up to one interval
late. A mismatch without an observed change (e.g. at the first start) opens a
record too. A failed request keeps the last valid value, marks the source
`unavailable` and sets the state to `failed`: a pending record is neither
completed nor reported as delayed until both values are verified again.

| `sync` | Meaning |
|---|---|
| `synchronized` | the record contains the public address |
| `pending` | mismatch for less than `DDNS_SYNC_TIMEOUT` |
| `delayed` | mismatch for longer (the record gets `delayed: true`) |
| `failed` | public address or record could not be read in this poll |
| `unknown` | not polled yet |

Events (`public_ip_changed`, `wan_ip_changed`, `dns_ip_changed`,
`sync_completed`, `sync_delayed`, `source_unavailable`, `source_recovered`)
are reported once per transition. Records and events are stored in
`WAN_STATE_FILE` after every poll (atomically) and loaded at the start; an
unreadable file is moved to `*.corrupt`. In Docker the file lies in the
volume `/app/data`.

| Path | Content |
|---|---|
| `GET /api/wan/status` | `{"success", "status"}`: `sync`, `syncMessage`, `syncSince`, `pfsenseWan`, `publicIp`, `dns` (each `status`, `ip`, `lastSuccess`, `lastError`, `lastChange`), `current`, `lastChange`, `lastSync` |
| `GET /api/wan/history?limit=n` | `{"success", "syncRecords", "events"}`, newest first; default 100, `0` = all |

Notifications go through MQTT (there is no Apprise integration): every event
is published once as JSON to `<WAN_MQTT_TOPIC>/event` (QoS 1, not retained),
with `hostname`, `id`, `time`, `type`, `source`, `message` and, where they
apply, `previousIp`, `newIp`, `recordId`, `durationSeconds`. Events raised
while the broker is unreachable are queued (at most 100) and sent after the
reconnect. After every poll the status is published retained to
`<WAN_MQTT_TOPIC>/status`: `hostname`, `sync`, `syncMessage`, `syncSince`,
`checkedAt`, `publicIp`, `dnsIp`, `pfsenseWanIp`, `lastChange`, `lastSync`,
`lastSyncDurationSeconds`.

A Home Assistant automation that notifies on a public IP change and on a
delayed synchronization:

```yaml
trigger:
  - platform: mqtt
    topic: neunzehn/UptimeKumaTopstatus/wan/event
condition:
  - condition: template
    value_template: "{{ trigger.payload_json.type in ['public_ip_changed', 'sync_completed', 'sync_delayed', 'source_unavailable'] }}"
action:
  - service: notify.notify
    data:
      title: "WAN / DDNS"
      message: "{{ trigger.payload_json.message }}"
```

## WebSocket

`GET /ws` replaces the Socket.IO connection of the Node.js implementation.
Every message is a JSON object `{"type": "...", "data": ...}`:

| `type` | `data` | Sent |
|---|---|---|
| `metrics_update` | as `GET /api/metrics` | on connect and after every poll |
| `metrics_history` | as `GET /api/metrics/history` | on connect |
| `pfsense_devices_update` | `{"devices": [...], "timestamp": "..."}` | on connect and after every pfSense poll |
| `tasmota_devices_update` | as `GET /api/tasmota/devices`, without `success` | on connect and after changes (throttled) |
| `mqtt_status` | as `GET /api/mqtt/status` | on connect and on every status change |
| `wan_status_update` | `status` of `GET /api/wan/status` | on connect and after every WAN poll, if enabled |

The event names are those of the Socket.IO events. Messages from the client
are ignored. Only same-origin connections are accepted. A client that cannot
keep up is disconnected and has to reconnect. The web GUI (see below) uses
this endpoint.

## Web GUI

The web GUI is part of the binary (package `viewer`, phase 2 of the
migration, [#5](https://github.com/Noschvie/uptime-kuma-topstatus/issues/5)).
Pages are rendered with [templ](https://templ.guide) on the server;
[htmx](https://htmx.org) reloads the parts of a page that changed.

| Path | Content |
|---|---|
| `GET /` | Uptime Kuma view |
| `GET /pfsense` | pfSense view |
| `GET /tasmota` | Tasmota view; `?sort=name\|version\|hostname\|ip\|uptime&dir=asc\|desc` |
| `GET /wan` | WAN / DDNS view: sync state, the three addresses, last change and synchronization, the last 20 sync records and events |
| `GET /ui/uptime`, `GET /ui/pfsense`, `GET /ui/tasmota`, `GET /ui/wan`, `GET /ui/mqtt` | fragments reloaded by htmx |
| `GET /static/…` | CSS, JavaScript (htmx, `viewer.js`), favicons; embedded |

`static/viewer.js` connects to `GET /ws`, shows the connection state and
turns every message into the DOM event `tks:<type>` on `<body>`; a fragment
reloads itself on its event, e.g. `hx-trigger="tks:metrics_update from:body"`.
After a reconnect the service sends the current state, so the page is up to
date again. The theme follows the system setting; the button in the header
switches between light and dark and stores the choice in the browser.

Times are shown in the time zone of the service (`TZ`). Static files are
linked with a content hash (`?h=…`) and cached by the browser until they
change.

Generated code (`*_templ.go`) is committed; CI checks that it matches the
`.templ` files. htmx is vendored as `static/htmx.min.js` (version 2.0.11,
BSD Zero-Clause License).

## Docker image

`ghcr.io/noschvie/uptime-kuma-topstatus` (linux/amd64, linux/arm64), also
published as `ghcr.io/noschvie/uptime-kuma-topstatus-service`, built from
`service/Dockerfile`: distroless, no shell, runs as UID 1000. The paths
`/app/logs` and `/app/config/pfsense.json` are the same as in the former
Node.js image, so the volumes of `docker-compose.yml` keep working.
`/app/data` holds the WAN and DDNS history; mount a volume there (owned by UID
1000) to keep it across container updates. The Docker health check runs
`/uptime-kuma-topstatus healthcheck`.
