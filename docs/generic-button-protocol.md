# Generic Button: server protocol (version 1)

In Pocket Devices this device is called **Smart button** (kind
`smart-button`). Its firmware now sends `device_type: "smart-button"`; the
first firmware sent `"generic-button"`, which is still accepted. It is the only button.

Copied from the firmware (`apx-generic-button-fw`, `server-protocol.md`); the
firmware's copy and `app/cfg/src/cfg.c` are authoritative. The last section
says how Pocket Devices reads it.

The Generic Button is a one-press device. It is off all the time. A press
switches it on, it joins WiFi, sends **one** call to the server with the press
event, shows the answer of the server on its LED and switches itself off
again. The device always opens the connection (it may sit behind NAT), the
server never connects to it.

The protocol is the one of the NTP Clock (`POST /api/v1/device/sync`, Bearer
token, settings as strings, commands, OTA) with the differences listed here.

## Differences to the NTP Clock

| | NTP Clock | Generic Button |
|---|---|---|
| Calls | every `remote_poll_s` | once per press (no polling) |
| Device type | implicit | request field `device_type: "generic-button"` |
| `time` in the answer | required | optional, but send it |
| `weather`, `alarm` | yes | none |
| `commands` | 8 | `reboot`, `cfg_reset`, `ota_update` |
| LED | display | answer field `result` decides what the LED shows |
| Setup AP | yes | not in 0.1.x, settings through USB console |

A change made in the web interface is applied with the next press (the
answer of that press carries it, it takes effect at the press after that).
Commands are delivered with the next press, at most once.

## Transport and identity

Same as the NTP Clock: HTTPS or plain `http://` in a local network; base URL =
setting `server_url`; device id = WiFi MAC, 12 upper case hex digits; header
`Authorization: Bearer <device_token>` (12 to 64 characters, stored as a hash);
JSON bodies up to 8 KiB; `401` wrong token, `404` unknown device, `429` slow
down. The device has no clock after power-on; put `time.unix_ms` in the answer
(an OTA download over https needs it).

## Request (button to server)

```json
{
  "device_id": "A1B2C3D4E5F6",
  "device_type": "generic-button",
  "fw": "0.1.0",
  "reset_reason": "power-on",
  "uptime_s": 4,
  "heap_free": 181076,
  "press": { "seq": 42, "long": false, "held_ms": 180 },
  "battery": { "mv": 3912, "percent": 78, "charging": false },
  "wifi": { "ssid": "Apolyx", "rssi": -52, "channel": 10, "ip": "192.168.100.68" },
  "ota": { "slot": "ota_0", "state": "idle", "pending": false, "key": true },
  "config_rev": 3,
  "config": { "ssid": "Apolyx", "pass": "****", "result_ms": "1500" }
}
```

- `press.seq`: press counter in flash, +1 per call, never reset by a power-off.
  A gap = presses that never reached the server. `long` = held for
  `long_press_ms` or longer, `held_ms` the hold time (0 .. `long_press_ms`).
  One call per press, no retry, so `seq` is unique.
- `battery.mv` is 0 when unknown; `charging` = USB charger state.
- No `command_results`, no `config_errors`: the device is off before it could
  send them. The server must not wait for acknowledgements.

## Response (server to button)

```json
{
  "result": { "ok": true, "led": "green", "pattern": "solid", "ms": 1500, "msg": "door opened" },
  "config_rev": 4,
  "config": { "result_ms": "2000" },
  "commands": [ { "id": "c-43", "name": "reboot" } ],
  "time": { "unix_ms": 1764000012345 }
}
```

- `result`: `ok` (default true; green for true, red for false), `led`
  (`green`, `red`, `orange`, `off`; overrides the colour), `pattern` (`solid`,
  `blink` = 250 ms on / 250 ms off), `ms` (default the setting `result_ms`),
  `msg` (up to 32 characters, console log only). Without `result` a good
  answer shows green.
- `commands`: `reboot`, `cfg_reset`, `ota_update` with `url` and optional
  `force` (the device stays on until the download is done, at most 3 minutes).

Without a good answer the red LED blinks a code: 1 no server configured, 2 no
WiFi, 3 server did not answer, 4 `401`/`404`, 5 other status, 6 battery empty
(below `bat_off_mv`). A battery below `bat_low_mv` adds the 6-blink code after
any result.

## Firmware update

As for the NTP Clock, with its own key pair: firmware kind `generic-button`.

## Settings

| Key | Type | Range | Default | Group |
|---|---|---|---|---|
| `ssid` | text | 1 .. 32 | empty | WiFi |
| `pass` | text (secret) | 0 or 8 .. 64 | empty | WiFi |
| `hostname` | text | 1 .. 32 | `apx-generic-button` | WiFi |
| `wifi_tx` | number | 2 .. 20 | 20 | WiFi |
| `connect_to_s` | number | 3 .. 120 | 15 | Press |
| `reply_to_s` | number | 2 .. 60 | 10 | Press |
| `result_ms` | number | 200 .. 10000 | 1500 | Press |
| `long_press_ms` | number | 300 .. 5000 | 1000 | Press |
| `bat_low_mv` | number | 3000 .. 4200 | 3500 | Battery |
| `bat_off_mv` | number | 2800 .. 3700 | 3300 | Battery |
| `log` | bool | | off | System |
| `remote` | bool | | off | Server (never changed by the server) |
| `server_url` | text | URL, 1 .. 96 | empty | Server (never changed by the server) |
| `device_token` | text (secret) | 12 .. 64 | empty | Server (never changed by the server) |

The server's copy is `internal/kinds/generic-button.json`
(`TestGenericButtonTable` checks it row by row).

## How Pocket Devices reads it

- **Device type.** `device_type` must match the kind the device was added as;
  no `device_type` means `ntp-clock`. A mismatch is answered `404` (the LED
  blinks 4: "add the device") and written into the device's history.
- **Press devices.** The kind has `"presses": true`: no `poll_s` in the
  answer, no online/offline (the page says "Last press …"), a bigger rate
  bucket (30 calls, one more per second), and commands show as "delivered
  with a press, the button cannot confirm".
- **The press log.** Every press is a row (`device_presses`): time received,
  `seq`, `long`, `held_ms`, battery mV / percent / charging (0 = unknown, not
  stored), RSSI, firmware, the action that ran, its outcome and time, and the
  result sent. `lost` = the gap to the previous `seq`; a `seq` lower than the
  last one is a counter reset (after `cfg_reset`), not a loss. The same `seq`
  as the last press again gets the stored result back and runs nothing.
- **What a press does.** Per device, one action for short presses and,
  optionally, another for long ones: `none` (log only, `ok: true`) or
  `webhook` (method, URL, one header, body template with `{device}`
  `{device_id}` `{seq}` `{long}` `{held_ms}` `{battery}` `{battery_mv}`
  `{time}`; 2xx = ok; cut off after 200 to 2000 ms, default 1500), `wake`
  (a Wake-on-LAN magic packet to a MAC, sent from the server) or `command`
  (a shell command over SSH on one of the person's servers; still running at
  the cut-off = started, ok, and it goes on to its own limit). The LED
  colour and pattern for success and failure, the time and a message are
  set per action. The answer is always `200` with `result`; a failed action is
  `ok: false` with the reason in `msg` ("HTTP 500", "webhook timeout 1500 ms").
  Every press is also published on the Pocket Core bus as `devices.press`.
- **Low battery** alerts: `battery.percent` below 15, or `battery.mv` below
  the button's own `bat_low_mv`.
- **Time.** Every answer has `time.unix` and `time.unix_ms`.
