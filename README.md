# Wirewatch

See the traffic of every port of your managed switch, live. One small program for one switch at home, for when a
network monitor made for hundreds of devices is too much.

- **Live**: every port, every 2 seconds, on a drawing of the front panel.
- **The past** of any port: the last hour, day, week, month or year.
- **Who is on each port**, by the name you give or the one your router knows.
- **How much each port moved** today, this month and last month.
- **Link aggregation**: the total of each group, how its members share it, and a warning if one is down.
- **What goes wrong**: errors, discards, and links that negotiated less than 1 Gbit/s.
- **Alerts on Discord** for the ports that matter, without repeating them.
- **The logs of the switch**, to search, without the lines that only make noise.
- **Small**: one process that uses about 20 MB of memory with 28 ports. The history lives in one SQLite file. Nothing to install on the switch.
- **Read-only**: it cannot change anything on the switch.

> **Status: young.** Tested on a Dell EMC N2024 (DNOS 6.7). Other switches of the N-Series should work. Other brands
> need changes: ports are recognized by their Dell names (`Gi1/0/1`, `Te1/0/1`, `Po1`).

## Try it without a switch

```bash
docker run --rm -p 8080:8080 ghcr.io/juniorbarchini-oss/wirewatch wirewatch -demo
```

Open `http://localhost:8080`.

## Run it

1. On the switch, create an SNMPv3 user that can only read, with SHA authentication and AES-128 privacy.
2. Copy [config.example.json](config.example.json) to `/data/config.json`, fill it in, and make it readable only by its owner (`chmod 600`).
3. Start it:

```bash
docker run -d --name wirewatch --restart unless-stopped -p 8080:8080 -v ./data:/data ghcr.io/juniorbarchini-oss/wirewatch
```

### On Proxmox VE 9, as an OCI container

Pull `ghcr.io/juniorbarchini-oss/wirewatch` with a version tag into a storage that holds templates, and create the
container from it: unprivileged, 1 core, 128 MB of memory, and a mount point of its own for `/data`, so that the
settings survive when the container is replaced. Start it, write `/data/config.json` inside, and restart it.

| Setting | Default | |
|---|---|---|
| `interval` | `2` | Seconds between readings, 2 to 60 |
| `listen` | `:8080` | Address and port of the web page |
| `timezone` | `UTC` | When a day starts for the usage, such as `Europe/Madrid` |
| `hosts_url` | | Where to ask for the names the router knows: a TR-069 server with the API of [GenieACS](https://genieacs.com), such as `http://192.0.2.20:7557` |
| `switch.address` | | Address of the switch |
| `switch.port` | `161` | |
| `switch.user` | | SNMPv3 user |
| `switch.auth_password` | | Or the variable `WIREWATCH_AUTH_PASSWORD` |
| `switch.priv_password` | | Or the variable `WIREWATCH_PRIV_PASSWORD` |
| `alerts` | | See [Alerts](#alerts) |
| `logs` | | See [Logs](#logs) |

**The page has no password.** Anyone who can open it sees your devices and their traffic, and can change the
names of the devices, which is the only thing that can be changed. Keep it in your
home network and do not publish it on the internet.

## Alerts

Only the ports in `alerts.ports` are watched, by their name on the switch. Without a webhook there are no alerts.

| Setting | |
|---|---|
| `alerts.discord_webhook` | Or the variable `WIREWATCH_DISCORD_WEBHOOK` |
| `alerts.ports.PORT.name` | What is connected, for the messages |
| `alerts.ports.PORT.down` | `true` to tell when it has no link. Leave it out if something else already tells you |
| `alerts.ports.PORT.host` | Its name in the answer of `quiet_url` |
| `alerts.quiet_url` | Where to ask what is off on purpose, such as in a power cut. The answer is `{"hosts": ["server"]}` |

Every port in the list tells when a group has fewer links than it should, when a link is slower than 1 Gbit/s, and when
there are 10 errors or more in an hour. Something must last 2 minutes to be told, and 2 minutes to be over. After a start,
and after a host leaves the answer of `quiet_url`, there are 10 minutes for everything to come back.

While `quiet_url` does not answer, its last good answer counts.

Messages wait if there is no internet. If the problem is over by then, you get one message with when it started and ended.

## Logs

Wirewatch can be the syslog server of the switch. Set `logs.listen` and point the switch to it (on a Dell N-Series,
`logging 192.0.2.30`). Only what comes from `switch.address` is accepted.

| Setting | |
|---|---|
| `logs.listen` | Address and port, always UDP, such as `:514`. Without it there are no logs. With Docker, publish it with `-p 514:514/udp`. Docker may change the address of the sender; if no lines arrive, use `--network host` |
| `logs.ignore` | Lines with any of these texts are thrown away. The page shows how many there were today, so that you notice if a text catches too much |

The same line several times in a row is kept once, with a count. Lines are kept for 30 days, up to 20,000.

## Why 2 seconds

The N2024 we measured refreshes its counters about every 2.1 seconds. Reading faster brings nothing new. Reading slower
makes steady traffic look like it jumps, because some readings hold one refresh and others two: at 3 seconds we saw
jumps of up to 25 %, and at 2 seconds, following the rhythm of each port, ±5 %. What you see is the average of the last 6 seconds, or
of the last three readings if they are slower.

## What is kept

Everything is in `/data/wirewatch.db`. Each minute is kept for 30 days and each hour for a year, with its average and its
peak. The last hour, reading by reading, is only in memory. Devices without a name are forgotten 30 days after they leave.

Bytes are counted from the counters of the switch, so what moves while Wirewatch is off is counted too, on the day it
comes back, unless the switch restarted in between.

## API

| Path | What |
|---|---|
| `GET /api/state` | Everything on the page, as JSON |
| `GET /api/events` | The same, sent after every reading (server-sent events) |
| `GET /api/history?port=ID&range=1h` | The past of a port: `1h`, `24h`, `7d`, `30d` or `1y` |
| `GET /api/devices` | Every device seen, with its port and names |
| `PUT /api/devices/MAC` | Name a device: `{"name": "Printer"}`, or `""` to take the name away |
| `GET /api/usage` | Bytes of each port today, this month and last month |
| `GET /api/logs?q=TEXT&before=ID` | What the switch wrote, 100 lines at a time, newest first |
| `GET /healthz` | 200 if the switch was read in the last minute, 503 if not |

`rx` is what enters the switch from the device; `tx` is what goes out to it.

## Develop

`./dev.sh go test ./...` runs Go inside a container (podman), so there is nothing to install.

## License

[MIT](LICENSE). Credits in [THIRD_PARTY.md](THIRD_PARTY.md).
