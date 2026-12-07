<p align="center"><img src="web/public/favicon.svg" width="72" alt=""></p>
<h1 align="center">Pocket Devices</h1>
<p align="center">Your own hardware in one place: clocks, climate and air-quality sensors, buttons, door, motion and leak sensors, smart plugs. Add a device, paste three lines into its console, and from then on you change its settings here, see what it measures, get an alert when something is wrong (water under the sink, stuffy air, a door left open, a battery running low), and every button press or door opening reaches the rest of your Pocket apps. The device always calls in (it can sit behind NAT); the server never reaches out. Each kind of hardware is one data file, so the next one needs no new code.<br>One Go binary, one SQLite file, one volume. Part of the Pocket apps; works on its own too.</p>
<p align="center">
  <a href="https://github.com/abjelosevic88/pocket-homelab-devices/actions"><img src="https://github.com/abjelosevic88/pocket-homelab-devices/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
  <a href="https://github.com/abjelosevic88/pocket-homelab-devices/pkgs/container/pocket-homelab-devices"><img src="https://img.shields.io/badge/ghcr.io-amd64%20%7C%20arm64%20%7C%20armv7-blue" alt="image"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-green" alt="MIT"></a>
</p>

---

<p align="center"><img src="docs/screenshots/desktop-home.png" width="900" alt="All devices: clocks, sensors, a button and a plug, with their readings and two alerts"></p>

<table>
  <tr>
    <td width="50%"><img src="docs/screenshots/desktop-air.png" alt="An air quality monitor: CO2, fine dust, volatile compounds and two days of each"></td>
    <td width="50%"><img src="docs/screenshots/desktop-button.png" alt="A smart button and its presses"></td>
  </tr>
  <tr>
    <td align="center"><sub>Every reading a kind declares, with two days of history.</sub></td>
    <td align="center"><sub>Buttons, doors and motion tell events as they happen.</sub></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/screenshots/desktop-device.png" alt="A clock: alarm ringing, with a button to stop it"></td>
    <td width="50%"><img src="docs/screenshots/desktop-settings.png" alt="Settings grouped like the device groups them, a change waiting to be saved"></td>
  </tr>
  <tr>
    <td align="center"><sub>Alerts with what to do about them (here: stop the alarm).</sub></td>
    <td align="center"><sub>Every setting with its own control, range, help and "back to default"; restarts are marked.</sub></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/screenshots/desktop-kinds.png" alt="Adding a device: pick the kind"></td>
    <td width="50%"><img src="docs/screenshots/desktop-history.png" alt="History: who changed what and when"></td>
  </tr>
  <tr>
    <td align="center"><sub>Eight kinds of hardware to start with; a new one is a JSON file.</sub></td>
    <td align="center"><sub>History: changes here and at the device, alerts, refusals, commands.</sub></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/screenshots/desktop-add.png" alt="Adding a device: the token, shown once, and the console lines"></td>
    <td width="50%"><img src="docs/screenshots/desktop-commands.png" alt="Commands, the danger zone and what was sent"></td>
  </tr>
  <tr>
    <td align="center"><sub>Add a device: the token is shown once, with the exact console lines.</sub></td>
    <td align="center"><sub>Commands now, a danger zone that asks (erasing asks twice), and their state.</sub></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/screenshots/desktop-dark.png" alt="Dark mode"></td>
    <td width="50%"></td>
  </tr>
  <tr>
    <td align="center"><sub>Light and dark follow the system.</sub></td>
    <td></td>
  </tr>
</table>

<p align="center">
  <img src="docs/screenshots/phone-home.png" width="240" alt="Devices on a phone">&nbsp;&nbsp;
  <img src="docs/screenshots/phone-device.png" width="240" alt="A water leak sensor on a phone">&nbsp;&nbsp;
  <img src="docs/screenshots/phone-settings.png" width="240" alt="The alarm settings on a phone">
</p>

## What it does

**Kinds of hardware to start with** (an ESP32 each; [docs/protocol.md](docs/protocol.md) has what each reports):
NTP Clock · Climate sensor · Air quality monitor · Smart button · Door & window sensor · Motion sensor · Smart plug · Water leak sensor.

- **Add and connect**: pick the kind, type the device's id (the clock's WiFi MAC), and get a token, shown once, with the three console lines: `cfg set server_url …`, `cfg set device_token …`, `cfg set remote on`. A lost token is replaced in one click; the old one stops at once.
- **The outdoor temperature from here**: a clock in server mode does no weather request of its own. Devices fetches the temperature for the clock's place every `weather_poll` minutes (from your Pocket Weather, else Open-Meteo with no key) and sends it in every answer as `"weather": {"temp_c": 8.4}`, keeping the last good value when a fetch fails. Pick a place or just type a town: its coordinates are filled in. The device page shows the value, its age, the source and the last error. `OPEN_METEO_URL=off` / `OPEN_METEO_GEOCODING_URL=off` switch Open-Meteo off.
- **Check-in interval is a setting**: how often a device calls the server is its setting `remote_poll_s` (the clock: "Server poll interval", 10 to 3600 s, default 30), edited on the Settings tab like any other and delivered in `config`; the device page shows what the device has and marks a new value as waiting until it reports it back. `poll_s` in the answer carries the same value for older firmware.
- **Move to another WiFi network**: on a clock's or Smart button's page, type the new network name and password once. They go out together with the next check-in (a button: the next press), the password is kept encrypted only until then and deleted after; the page follows it to done, failed, or not confirmed. Never resent by itself, so a network changed at the device is never pushed back. Over plain http the page warns that the password crosses the network readable.
- **Smart button** (kind `smart-button`): a one-press device that is off until pressed (docs/smart-button-protocol.md). Each press is logged (number, short/long, hold time, battery, WiFi, firmware), with lost presses (gaps in the counter) and low battery flagged and a battery trend. **What a press does** is set per button: just log it, call a webhook (method, address, header, body with fill-ins, 2 s at most), wake a computer (Wake-on-LAN, sent from the server) or run a command on one of your servers over SSH (Settings → Servers: password, pasted key or a key made here, stored encrypted; the outcome goes into the device's history), with a different action for long presses if you like; the button's LED shows the result. Settings and commands go out with the next press. `pocket-devices simulate -kind smart-button -token … -once` presses it from the command line.
- **Firmware updates (OTA)**: the **Firmware** page (left side) is per kind of device: its releases (`<name>.bin` + `<name>.bin.sig`, version read from the image, kept byte for byte, served without login at `/fw/<file>` over http or https) and your devices of that kind with their running version, slot and update state. Pick a release, tick all of them or only some (force for the same or an older version) and update. A device's own page shows the same state and can update just that one. The device checks the signature itself; the server holds no key.
- **Settings with proper controls**: switches, time pickers, weekday toggles, selects, number fields with their ranges, a time-zone picker that writes the POSIX string the clock wants (from a list, from your browser, or from a Pocket Weather place). Grouped the way the clock groups them, checked with the clock's own rules before anything is sent, "back to default" per setting, a marker where a restart is needed and an offer to restart, a warning before WiFi changes.
- **What it has next to what you want**: every change waits as "pending" until the device confirms it. A change made at the device itself is taken over and logged, a refused value comes back with the device's reason.
- **Commands**: sync the time, refresh the temperature, stop a ringing alarm, play an alarm sound; restart, setup mode and erase in a danger zone. Delivered at most once, with their result.
- **Readings**: whatever the kind reports (temperature, CO₂, power, a door open, battery), live and as two days of charts; plus last check-in, online or not (three missed check-ins = offline), firmware, uptime, WiFi signal and address for every device.
- **Alerts**: water detected, stuffy air, too warm, a door left open, a plug drawing too much, a battery running low, a clock ringing — with your own limits from the device's settings, and the fix one click away (stop the alarm, stop the beeping).
- **Events**: Smart button presses (short and long, see below), doors opening and closing, motion, leaks — kept, shown, and sent to the rest of the box through Pocket Core.
- **History**: who changed what and when, here or at the device.
- **Notifications** when a device stops checking in, comes back, or refuses a setting (Apprise, ntfy or a webhook).
- **Everyone their own**: each person has their own devices; admins see no one else's.
- **No hardware at hand?** `pocket-devices simulate -kind contact-sensor -url … -id … -token … -event opened` behaves like any kind (`-kind smart-button … -once` presses the Smart button), and `DEMO_DATA=true` adds one simulated device of every kind, checking in live.

## The device side

The contract is [docs/protocol.md](docs/protocol.md): one endpoint, `POST /api/v1/device/sync`, JSON of at most 8 KiB, a bearer token per device (only its hash is kept), `401`/`404`/`429` as described, `time` in every answer for later; sensors and buttons add one optional `events` field. Every kind is one file in [internal/kinds/](internal/kinds/) — settings, commands, readings, alerts, events — read by the validator and the web UI alike, so a new setting, or a new kind of device, is a data change.

**Devices need a real certificate and a reachable address.** The clock checks the server's certificate against the public certificate authorities, so put the app behind HTTPS with Let's Encrypt (see [docs/reverse-proxy.md](docs/reverse-proxy.md)) at an address the clock's WiFi can reach. Set it under Settings → General if it differs from `BASE_URL`.

## Run it

```sh
docker run -d --name pocket-devices -p 8080:8080 -v ./data:/data \
  -e BASE_URL=https://devices.example.com -e SECURE_COOKIES=true \
  ghcr.io/abjelosevic88/pocket-homelab-devices:latest
```

or `docker compose up -d` with [docker-compose.yml](docker-compose.yml). Open it, create the first account and add your first device. All options: [docs/configuration.md](docs/configuration.md). API: [docs/api.md](docs/api.md). Backup: [docs/backup.md](docs/backup.md).

## With Pocket Core

Set `CORE_URL` and `CORE_REGISTRATION_KEY` and Devices joins the box: people sign in with Pocket Core, and a clock's place, coordinates and time zone come from their own Pocket Weather places with nothing to paste. Other Pocket apps can read your devices (`devices:read`: dashboards, Pocket Day, Pocket AI) or change settings and send everyday commands like switching a plug (`devices:write`, never restart or erase). Events on the bus: `devices.press` (a Smart button press), `devices.event` (a door, motion, a leak), `devices.alert`, `devices.alert_cleared`, `devices.connected`, `devices.went_offline`, `devices.back_online`, `devices.setting_refused` — so a button press can drive a Pocket Flows flow. Without Core, Pocket Weather can be connected directly with a URL and a token; the Core-only choices stay visible, greyed out.

## Develop

```sh
make dev     # API on :8080 with demo clocks + Vite on :5173
make test    # go vet, go test, tsc
make         # web + binary
```

MIT licensed.
