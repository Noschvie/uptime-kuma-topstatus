# Uptime Kuma Topstatus – Go service

Go implementation of the Uptime Kuma Topstatus backend, phase 1 of the Go
migration ([#4](https://github.com/Noschvie/uptime-kuma-topstatus/issues/4)).
It follows the layout of
[phylax-syslog-service](https://github.com/Noschvie/phylax-syslog-service)
(`cmd/`, `internal/`, slog logging, distroless image).

The Node.js implementation in `backend/` and `frontend/` stays in production
until this service reaches feature parity; both can run side by side on
different `WEB_PORT`s.

## Status

| Part | State |
|---|---|
| Configuration (`.env`, `config/pfsense.json`, legacy `PFSENSE_*`) | done |
| Logging (slog, optional rotating `SERVICE_LOG_FILE`) | done |
| HTTP server, `GET /api/health`, graceful shutdown | done |
| MQTT, Uptime Kuma poller, Tasmota monitor, pfSense collector | open |
| REST API, WebSocket, embedded React build | open |

## Layout

```
service/
├── cmd/uptime-kuma-topstatus/   main: start, signals, `version`, `healthcheck`
└── internal/
    ├── config/                  environment, .env, pfSense instances
    ├── health/                  report of GET /api/health
    ├── httpapi/                 HTTP routes
    └── logging/                 slog logger
```

## Development

```bash
cd service
go test -race ./...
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

Invalid values stop the start with an error naming the variable (Node.js
fell back to `NaN` or `false`). Booleans accept only `true` and `false`.

### pfSense TLS

The Node.js implementation disabled certificate verification whenever no CA
certificate was configured. The Go service verifies against the system trust
store, or against `caCertPath` / `PFSENSE_CA_CERT_PATH`. Verification is only
skipped when enabled explicitly, per instance with
`"tlsInsecureSkipVerify": true` in `config/pfsense.json` or for all instances
with `PFSENSE_TLS_INSECURE=true`.

## Docker image

`ghcr.io/noschvie/uptime-kuma-topstatus-service` (linux/amd64, linux/arm64),
built from `service/Dockerfile`: distroless, no shell, runs as UID 1000. The
paths `/app/logs` and `/app/config/pfsense.json` are the same as in the
Node.js image. The Docker health check runs
`/uptime-kuma-topstatus healthcheck`.
