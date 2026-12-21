# API Reference

Base URL: `http://127.0.0.1:11888/api` (dev: `10888`)

---

## Console & Events

| Method | Endpoint | Description |
| --- | --- | --- |
| GET | `/console` | Get console snapshot (node summary, runtime, subscriptions, protocols) |
| GET | `/events` | SSE stream pushing `runtime` (2s), `logs` (batch), and `access` (realtime routing) |

---

## Subscriptions

| Method | Endpoint | Description |
| --- | --- | --- |
| POST | `/subscriptions` | Create subscription |
| PUT | `/subscriptions/:id` | Update subscription |
| DELETE | `/subscriptions/:id` | Delete subscription and its nodes |
| POST | `/subscriptions/refresh` | Refresh subscriptions by `ids` or all (SSE stream) |

---

## Nodes

| Method | Endpoint | Description |
| --- | --- | --- |
| GET | `/nodes` | List nodes (cursor pagination & filtering) |
| POST | `/nodes/speedtest` | Speed test by `ids` or `filter` (SSE stream) |
| POST | `/nodes/speedtest/cancel` | Cancel running node speed test |
| POST | `/nodes/:id/activate` | Activate node |
| DELETE | `/nodes/:id` | Delete node |
| POST | `/nodes/delete-failed` | Delete timeout nodes matching filter |

### Query Parameters for `GET /nodes`

| Parameter | Description |
| --- | --- |
| `subscription_id` | Filter by subscription |
| `protocol` | Filter by protocol |
| `keyword` | Filter by name / address / protocol / raw URL / port |
| `latency_statuses` | Filter by latency status (`available`, `pending`, `timeout`, repeatable) |
| `cursor` | Pagination cursor |
| `limit` | Page size |

---

## Xray

| Method | Endpoint | Description |
| --- | --- | --- |
| POST | `/xray/runtime/start` | Start Xray |
| POST | `/xray/runtime/stop` | Stop Xray |
| GET | `/xray/config` | Get user Xray config |
| GET | `/xray/config/default` | Get default Xray config |
| PUT | `/xray/config` | Save Xray config (restarts if running) |
| PUT | `/xray/routing-mode` | Switch routing mode (`rule`, `global`, `direct`) |
| POST | `/xray/speedtest/websites` | Test configured websites via active node |
| POST | `/xray/speedtest/websites/auto` | Auto-select best node via website speed test (SSE stream) |
| POST | `/xray/speedtest/websites/auto/cancel` | Cancel auto-selection |
| GET | `/xray/egress` | Probe active node egress IP & geo |

---

## TUN

| Method | Endpoint | Description |
| --- | --- | --- |
| GET | `/tun/preflight` | Check TUN prerequisites (xray binary & passwordless sudo) |
| POST | `/tun/enable` | Enable TUN mode (root xray) |
| POST | `/tun/disable` | Disable TUN mode |

---

## Proxy (macOS only)

| Method | Endpoint | Description |
| --- | --- | --- |
| POST | `/proxy/toggle` | Toggle macOS system proxy |

---

## Geo Files

| Method | Endpoint | Description |
| --- | --- | --- |
| GET | `/geo/status` | Get geo files status |
| POST | `/geo/download/all` | Download geoip.dat and geosite.dat |

---

## Settings

| Method | Endpoint | Description |
| --- | --- | --- |
| GET | `/settings` | Get user settings and system metadata |
| GET | `/settings/default` | Get default user settings |
| PUT | `/settings` | Update user settings |

---

## Logs

| Method | Endpoint | Description |
| --- | --- | --- |
| GET | `/logs` | List persisted logs (`level`, `tags`, `keyword`, `before_id`, `limit`) |
| DELETE | `/logs` | Clear persisted logs and truncate log files |
| GET | `/logs/access` | List recent in-memory traffic routing records |
| DELETE | `/logs/access` | Clear in-memory traffic routing records |

---

## Clash

| Method | Endpoint | Description |
| --- | --- | --- |
| GET | `/clash` | Generate Clash subscription config (YAML) |

---

## Error Response

```json
{
  "code": 400,
  "message": "error description"
}
```
