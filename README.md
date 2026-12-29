# Wirewatch

See the traffic of every port of your managed switch, live. One small program for one switch at home, for when a
network monitor made for hundreds of devices is too much.

- **Live**: every port, every 2 seconds, on a drawing of the front panel.
- **The last hour** of any port, with one click.
- **Link aggregation**: the total of each group, how its members share it, and a warning if one is down.
- **What goes wrong**: errors, discards, and links that negotiated less than 1 Gbit/s.
- **Small**: one process that uses about 15 MB of memory with 28 ports. No database, nothing to install on the switch.
- **Read-only**: it cannot change anything on the switch.

> **Status: young.** Tested on a Dell EMC N2024 (DNOS 6.7). Other switches of the N-Series should work. Other brands
> need changes: ports are recognized by their Dell names (`Gi1/0/1`, `Te1/0/1`, `Po1`).

## Try it without a switch

```bash
docker run --rm -p 8080:8080 ghcr.io/juniorbarchini-oss/wirewatch -demo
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
| `switch.address` | | Address of the switch |
| `switch.port` | `161` | |
| `switch.user` | | SNMPv3 user |
| `switch.auth_password` | | Or the variable `WIREWATCH_AUTH_PASSWORD` |
| `switch.priv_password` | | Or the variable `WIREWATCH_PRIV_PASSWORD` |

**The page has no password.** Anyone who can open it sees the names of your ports and their traffic. Keep it in your
home network and do not publish it on the internet.

## Why 2 seconds

The N2024 we measured refreshes its counters about every 2.1 seconds. Reading faster brings nothing new. Reading slower
makes steady traffic look like it jumps, because some readings hold one refresh and others two: at 3 seconds we saw
jumps of up to 25 %, and at 2 seconds, following the rhythm of each port, ±5 %. What you see is the average of the last 6 seconds, or
of the last three readings if they are slower.

## API

| Path | What |
|---|---|
| `GET /api/state` | Everything on the page, as JSON |
| `GET /api/events` | The same, sent after every reading (server-sent events) |
| `GET /api/history?port=ID` | Last hour of a port |
| `GET /healthz` | 200 if the switch was read in the last minute, 503 if not |

`rx` is what enters the switch from the device; `tx` is what goes out to it.

## Develop

`./dev.sh go test ./...` runs Go inside a container (podman), so there is nothing to install.

## License

[MIT](LICENSE). Credits in [THIRD_PARTY.md](THIRD_PARTY.md).
