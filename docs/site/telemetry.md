# Anonymous usage telemetry

HexoKit uses anonymous usage telemetry to count active installations and understand which platforms and client types people use. Telemetry is enabled by default in Settings. HexoKit first displays an in-app telemetry notice. Official release builds start sending 24 hours after that notice first appears on the installation.

A UTC day with a connected browser or desktop shell qualifies for a ping. A client that stays connected across UTC midnight counts on both days. The daemon can send another ping when it sees a new client kind that day. Each ping includes the cumulative set of up to 12 client kinds. The daemon waits one minute before sending to group clients that connect together and makes at most 12 attempts per UTC day.

## What HexoKit sends

The daemon sends a JSON body of at most 2048 bytes to `POST https://telemetry.shll.ai/v1/ping`.

```json
{
  "schema": 1,
  "tool": "hexokit",
  "install_id": "3f2b8c1e-9a4d-4c7b-8e21-5d6f7a8b9c0d",
  "version": "2.14.0",
  "os": "linux",
  "arch": "amd64",
  "channel": "brew",
  "clients": [
    { "surface": "browser", "os": "macos", "browser": "chrome", "form": "desktop" },
    { "surface": "shell", "os": "macos", "browser": "electron", "form": "desktop" }
  ]
}
```

| Field | Rule | On violation |
|---|---|---|
| `schema` | Integer `1` | 400 `unsupported_schema` |
| `tool` | `hexokit` | 400 `unknown_tool` |
| `install_id` | Lowercase random UUID v4, matching `^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$` | 400 `bad_install_id` |
| `version` | Release version matching `^\d{1,4}\.\d{1,4}\.\d{1,4}$` | 400 `bad_version` |
| `os` (daemon) | `linux`, `darwin`, `windows`, `freebsd`, `other` | Enum rule below |
| `arch` | `amd64`, `arm64`, `other` | Enum rule below |
| `channel` | `brew`, `other` | Enum rule below |
| `clients` | Array of 1–12 objects. The collector collapses duplicates. | 400 `bad_clients` |
| `clients[].surface` | `browser`, `shell`, `pwa`, `other` | Enum rule below |
| `clients[].os` | `macos`, `windows`, `linux`, `ios`, `android`, `chromeos`, `other` | Enum rule below |
| `clients[].browser` | `chrome`, `safari`, `firefox`, `edge`, `electron`, `other` | Enum rule below |
| `clients[].form` | `desktop`, `mobile`, `other` | Enum rule below |

For enum fields, the collector stores an unrecognized string matching `^[a-z0-9_-]{1,24}$` as `other`. A missing field, wrong type, or malformed value returns 400 `bad_field`. The collector ignores unknown fields. The daemon groups tablets under `mobile` and reports installed PWAs as browser clients in v1.

The collector assigns a UTC date at receipt. Repeated pings update the same row for each day, tool, and installation ID. The collector combines their client kinds and keeps the most recent daemon version, platform, and channel.

| Response | Daemon behavior |
|---|---|
| 204 | Acknowledges the reported client kinds for the day. |
| 400, 404, 405, 413 | Drops the payload. A 400 response includes an `{"error":"<code>"}` body. |
| 410 | Stops sending for the running version. |
| 429, 5xx, or network error | Retries on a later client connection or an hourly check while a client is connected. |

## Collection and retention

The HexoKit project operates the collector as a Cloudflare Worker with a D1 database at `telemetry.shll.ai`. It stores the allowed fields above and the UTC date. It deletes rows after 400 days. The aggregate public dashboard is at `https://telemetry.hexokit.com`.

HexoKit excludes session, window, and host names, filesystem paths, repository and agent names, command arguments, terminal content, and the browser or shell's raw User-Agent. The collector stores no request headers, IP addresses, or timestamps finer than the day. Cloudflare handles the IP address in transit. The collector uses it in memory only for rate limiting.

## Turn telemetry off

Open **Settings → General → Anonymous usage telemetry** and switch it off, or use the command palette's **Telemetry: Disable** action. You can also run:

```sh
rk telemetry disable
```

For a manual configuration change, set `telemetry.enabled: false` in `~/.config/hexokit/config.yaml`. Turning telemetry off stops sending and deletes the local installation ID and send history. If the collector asked a version to stop sending, HexoKit keeps only the retired version in local telemetry state. If you re-enable telemetry, HexoKit creates a new ID when it next has a ping to send.

Run `rk telemetry status` to see the effective state, the reason if sending is off, and any local send history. Add `--json` for machine-readable output.
