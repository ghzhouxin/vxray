# VXRay Documentation

## Architecture

- Single binary deployment (`go:embed`) serving both `/api/**` and the embedded Vue 3 web UI
- Data directory: `~/.vxray` (override with `VXRAY_HOME`)
- Frontend state follows `view -> store -> api` (Pinia stores)
- `server/pkg` remains stateless; business state lives in `server/internal/service`
- Subscription parsing remains protocol-specific; common helpers only cover shared skeletons

---

## Configuration

User settings (speedtest options, website targets, geo source, routing mode, active node) are persisted in SQLite (`~/.vxray/data/vxray.db`) and managed via the Web UI or `/api/settings`.

System paths and ports are configured via environment variables:

| Variable | Default | Description |
| --- | --- | --- |
| `VXRAY_HOME` | `~/.vxray` | Data directory |
| `VXRAY_SERVER_PORT` | `11888` | HTTP API & Web UI port |
| `VXRAY_XRAY_BINARY` | `xray` | Xray binary path |
| `VXRAY_XRAY_API_PORT` | `18890` | Xray gRPC HandlerService port |

---

## Directory Structure

```
~/.vxray/
├── data/
│   └── vxray.db            # SQLite database (settings, subscriptions, nodes, logs)
├── geo/
│   ├── geoip.dat
│   └── geosite.dat
├── logs/
│   └── server.log          # Backend server log
└── xray/
    ├── config.json         # User Xray config (never mutated by runtime)
    ├── runtime-config.json # Generated user-mode runtime config
    └── tun-config.json     # Generated TUN-mode runtime config
```

---

## Xray Inbound Ports (Default)

| Protocol | Port |
| --- | --- |
| SOCKS5 | `18888` |
| HTTP | `18889` |

---

## API Reference

See [API.md](./API.md) for complete API documentation.
