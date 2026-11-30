<!-- translated from docs/operations/deployment.md sha256:38301aec54788b69038d488b44a45b6d8f3933b85daab4c02d2d34bfcb4d8586 -->

# Deployment

## Installing

Tried on clean systems with a real systemd: Debian 13 and Ubuntu 24.04 (`deploy/package/test/run.sh`). Playback there is done by the processor: no hardware acceleration is validated on them.

**The package, the archive and the image bring ProtoFlix's own FFmpeg** (ADR 0041): there is nothing else to install. They need a recent distribution (glibc 2.36): Debian 12 and 13, Ubuntu 24.04 and later. On Ubuntu 22.04, use the Docker image.

A system FFmpeg is still accepted from version 5.1, the one in Debian 12, with `PROTOFLIX_FFMPEG_PATH` and `PROTOFLIX_FFPROBE_PATH`. With an FFmpeg that is too old, the server starts, writes this in its log, and neither analyses nor transcodes anything, without touching what it already knows.

With a system FFmpeg older than 6.1, there are two differences:
- **The file is reopened.** Before FFmpeg 6.0, the engine cannot read the file the server opened for it: it reopens it through `/dev/fd/3`, and only multimedia file formats are allowed to it. Under the separate account of the media service (ADR 0028), that account must be able to read the library.
- **Start-up is a little slower.** The transcoding does not build a lead at start-up: it works as fast as it can, and is paused when it is too far ahead of the player.

The engine's tests pass under FFmpeg 5.1, Debian 12, VAAPI included. The package itself has not yet been installed on a clean Debian 12.

### Debian, Ubuntu

```bash
sudo apt install ./protoflix_<version>_amd64.deb
```

The package brings its FFmpeg, creates the `protoflix` user (in the `video` and `render` groups), starts the service and gives the address to open to create the administrator account.

- **First account**: creating it requires a code that the server writes in its log, new at each start (`journalctl -u protoflix`), and is only possible from the local network. `PROTOFLIX_SETUP_TOKEN` sets it in advance.

- **Your films** must be readable by the `protoflix` user, and outside `/var/lib`.
- **Settings**: `/etc/protoflix/protoflix.env`, kept across updates.
- **Update**: the same command with the new package. The database is migrated at start-up, after a verified backup.
- **Removal**: `sudo apt remove protoflix` keeps the database. `sudo apt purge protoflix` also erases the database and the settings. Your films are never touched.
- **Log**: `journalctl -u protoflix`.

### Other systems with systemd

```bash
tar xzf protoflix-<version>-linux-amd64.tar.gz
cd protoflix-<version>-linux-amd64
sudo sh install.sh
```

systemd is required. The archive brings its FFmpeg; if it does not start, `libva2` and `libva-drm2` are missing. `sudo sh install.sh --remove` removes the service and keeps the database.

### Docker

```bash
docker compose -f deploy/docker/compose.yaml up -d
```

The image comes from `updates.protoflix.club/protoflix` (amd64 and arm64). To build it from this repository: add `-f deploy/docker/compose.build.yaml` and `--build`. It needs BuildKit (`docker buildx`): on Debian and Ubuntu, the `docker.io` package lacks it, so install `docker-buildx` too. Without it, Docker falls back to the old builder, which rejects the Dockerfile (“failed to parse platform”). First set your folders in `compose.yaml`. In the interface, add the library under its path in the container (`/media/films`). The image contains ProtoFlix's FFmpeg (ADR 0041): before distributing it beyond your server, see `risks.md`.

- **Update**: as with the package, in one click or automatically, from Administration › Updates. The `updater` container has the Docker socket: it pulls the new version's image, by the digest the version signs, recreates the server's container on it, then its own. Everything changes, the image's system and its drivers included. If the server does not respond in the new version, the old container comes back, with the database from before (ADR 0027, "Under Docker, with the socket"). A `docker compose up -d` afterwards keeps the new version.
- **Without the socket**: the socket is worth root on the machine. If you do not want to give it, remove its line in `compose.yaml`. The `updater` then installs the server, the interface and FFmpeg in the `protoflix-app` volume. The image's system only changes with `docker compose pull && docker compose up -d`.
- **Without built-in updates**: remove the `updater` service and `PROTOFLIX_SELF_UPDATE`; the image is then updated only by replacing it.

### Graphics card

At start-up, the server tries what the machine can do, and uses only what worked. If something fails along the way, the processor takes over.

- **Nvidia**: install the card's driver, with the `libnvidia-encode` library. In Docker, uncomment `gpus` in `compose.yaml`. Measured on a GTX 1080 through the Windows driver in Docker; **not yet tried on a real Linux**, the systemd service with its protections included. See `docs/testing/benchmarks/nvidia-gtx1080.md`.
- **Intel and AMD (VAAPI)**: the integrated graphics decode H.264 and HEVC (10-bit included), scale the picture down and encode it in H.264. The card's VAAPI driver is required: `intel-media-va-driver-non-free` for Intel, `mesa-va-drivers` for AMD; the package already puts the service user in the `render` group. Measured on an Intel UHD 750: six 4K to 1080p transcodes together keep up with real time, the limit is set at four (`docs/testing/benchmarks/vaapi-intel-uhd750.md`), and HDR tone mapping is computed on the card. Radeon cards have **not yet been tried** on real hardware.

### Port

The package and the image listen on port **8097**, because 8096 is Jellyfin's and the two can run side by side. The binary started on its own stays on `127.0.0.1:8096`.

### Building the packages

```bash
sh deploy/package/build.sh <version>
sh deploy/package/test/run.sh <version>
```

They are written to `dist/`, from the latest commit. Only git and Docker are needed.

## 1. Platforms

| Platform | Status |
|---|---|
| Linux x86_64 | Priority target. Installation tried on Debian 13 and Ubuntu 24.04 |
| Linux ARM64 | Package built, not tried as is. The server runs on a Pixel 6, installed by hand, with its hardware pipeline |
| Windows, macOS | Not supported as a server in V1 (local development works) |

Runtime dependencies:

- **no database to install**: the database is an SQLite file embedded in the binary (ADR 0019), `protoflix.db` in `PROTOFLIX_DATA_DIR`. `DATA_DIR` must be on a **local disk**: the server refuses to start if the database is on an SMB or NFS mount, because SQLite's locking is not reliable there;
- FFmpeg and ffprobe, version 5.1 or later, checked at start-up;
- for hardware acceleration: drivers and devices exposed (`/dev/dri` for VA-API/QSV, NVIDIA runtime for NVENC/NVDEC). No combination is declared supported before testing (`docs/media/`).

No database server, no Redis, no broker, no external search engine (ADR 0013, 0019).

## 2. Configuration

Configuration is validated at start-up: an invalid combination stops the process with an explicit message. Default values are safe.

| Variable | Default | Role |
|---|---|---|
| `PROTOFLIX_HTTP_ADDR` | `127.0.0.1:8096` | HTTP address. Loopback by default: exposure goes through a reverse proxy |
| `PROTOFLIX_DATA_DIR` | `/var/lib/protoflix` | Persistent data: SQLite database `protoflix.db` (with `-wal` and `-shm`), encryption key for secrets, artwork, backups. **Local disk required** |
| `PROTOFLIX_AUTO_MIGRATE` | `false` (`true` in the Docker image) | Migrates an existing database at start-up, after a verified backup. Otherwise, the server refuses to start and points to `protoflix migrate up`. A new database is always initialised |
| `PROTOFLIX_FEDERATION_LOOPBACK` | `false` | Server links (ADR 0050): allows a linked server on this same machine (two servers side by side, for a trial). Otherwise a link address pointing to this machine is refused, as link-local always is |
| `PROTOFLIX_CACHE_DIR` | `DATA_DIR/cache` | Regenerable caches: provider images (`artwork/`), later thumbnails. Can be deleted without loss (everything is downloaded again), or placed on another disk |
| `PROTOFLIX_TRANSCODE_DIR` | `CACHE_DIR/transcode` | Temporary transcoding segments. **Emptied at each start**: never point it to a folder that contains anything else. A transcode can take up as much space as the source file (40 GiB at most) |
| `PROTOFLIX_DISCOVERY` | enabled | `off`: the server no longer announces itself on the local network (mDNS, private networks only). Clients then enter its address |
| `PROTOFLIX_FFMPEG_PATH` | `ffmpeg` found in the `PATH` | Absolute path to FFmpeg, used by playback transcoding and live TV (ADR 0021). Not found: only files that can be played as is are played, TV answers `tv_unavailable`, the rest of the server works. Version 5.1 at least; live TV benefits from 7.0 (`-readrate_initial_burst`) |
| `PROTOFLIX_FFPROBE_PATH` | `ffprobe` next to `PROTOFLIX_FFMPEG_PATH`, otherwise the one in the `PATH` | Absolute path to ffprobe, used to analyse files (tracks, HDR, chapters). Not found: files are indexed but not analysed, a warning is logged at start-up. The Docker image contains ProtoFlix's FFmpeg, chosen by default |
| `PROTOFLIX_PLAYBACK_EXPERIMENTAL` | `true` | Lets compatibility rules not yet measured by the test bench decide on direct play (`compatibility-matrix.md`). At `false`, only validated rules are used; there are none as long as the bench does not exist |
| `PROTOFLIX_READAHEAD_MIB` | `256` | File memory that read-ahead may fill in front of all current playbacks together, on slow disks only: mechanical, USB, network shares (ADR 0029). Between 32 and 4096, or `0` to turn it off |
| `PROTOFLIX_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `PROTOFLIX_LOG_FORMAT` | `json` | `json` or `text` (development) |
| `PROTOFLIX_ERROR_REPORTS_URL` | `https://protoflix.club/api/error-reports` | Where error reports go, once the administrator turns sending on in the settings (off by default); `off` removes this choice (ADR 0053) |
| `PROTOFLIX_ERROR_REPORTS_URL` | `https://protoflix.club/api/error-reports` | Where error reports go, once the admin switched sending on in the settings (off by default); `off` removes that choice (ADR 0053) |
| `PROTOFLIX_ROLES` | `api,worker,scanner` | Roles active in this process (ADR 0002) |
| `PROTOFLIX_TRUSTED_PROXIES` | empty | CIDRs of the reverse proxies whose `X-Forwarded-*` headers are trusted. Empty = none |
| `PROTOFLIX_PUBLIC_URL` | — | Public URL (`Origin` check, invitation links) |
| `PROTOFLIX_ADMIN_ADDR` | empty (disabled) | Administration listener without authentication (`/metrics`, `/debug/pprof/`), e.g. `127.0.0.1:9096`. Never behind the public proxy |
| `PROTOFLIX_OTLP_ENDPOINT` | empty (disabled) | Export of traces in OTLP/HTTP to a collector chosen by the administrator, e.g. `http://127.0.0.1:4318` |
| `PROTOFLIX_INTERNAL_ADDR` | empty (disabled) | Internal API between coordinator and remote workers (ADR 0020). Never behind the public proxy; TLS required outside `localhost` |
| `PROTOFLIX_MEDIA_SERVICE` | — | Socket of the media service (ADR 0028), for kernels without Landlock: see `deploy/systemd/protoflix-media.service` |
| `PROTOFLIX_ISOLATE_MEDIA` | `true` | Confines FFmpeg and ffprobe (ADR 0028). Turn it off only as a last resort |
| `PROTOFLIX_PRIVATE_MAX_GIB` | `0` | Ceiling for all private spaces together, 0 for none |
| `PROTOFLIX_GUARDIAN_RATE_MIB` | `25` | Read rate of the library guardian, in MiB/s (ADR 0032). `0` stops checksums |
| `PROTOFLIX_GUARDIAN_VERIFY_DAYS` | `90` | Each file is read again and verified after this number of days |
| `PROTOFLIX_SMART_DIR` | `/var/lib/protoflix/smart` | SMART reports written by the optional root timer in `deploy/smart`; the server never runs `smartctl` |
| `PROTOFLIX_PUSH_RELAY` | empty (disabled) | The project's notification relay (ADR 0034), `https://push.protoflix.club` for the official relay. Empty: nothing is sent to the project, the apps check the server every 15 minutes. See [push-relay.md](push-relay.md) |
| `PROTOFLIX_PRIVATE_DIR` | `/var/lib/protoflix/private` | Private libraries of accounts (quota per account set in the admin) |
| `PROTOFLIX_DOWNLOADS_DIR` | `/var/lib/protoflix/downloads` | Quarantine of the Downloads module (disabled by default) |
| `PROTOFLIX_ALLOWED_ORIGINS` | empty | Additional browser origins allowed to call the API with cookies, e.g. `http://localhost:5173` for the web development server. The server's own origin is always allowed |
| `PROTOFLIX_LOCAL_NETWORKS` | RFC 1918 private ranges, IPv6 ULA, loopback | Ranges considered "local" for remote access and the quick code |
| `PROTOFLIX_TRANSCODE_QUOTA` | `20GiB` | Ceiling of the transcoding directory |
| `PROTOFLIX_CACHE_QUOTA` | `10GiB` | Ceiling of the cache |

The final names will be fixed with the implementation of `internal/platform/config`; this table is the starting reference.

## 3. Directories

| Directory | Contents | Backup | Quota |
|---|---|---|---|
| `DATA_DIR` | SQLite database (`protoflix.db`, `-wal`, `-shm`), secrets key, original artwork downloaded or imported, local configuration, `backups/` | **Yes**, through `protoflix backup create` (never a hot copy of `protoflix.db` alone, see `backup-restore-upgrade.md`) | Monitored; writes cleanly refused below a free-space threshold |
| `CACHE_DIR` | regenerable derived files | No | Yes, LRU eviction |
| `TRANSCODE_DIR` | temporary segments per job | No | Yes, cleaned at start-up and by TTL; new sessions refused if full |
| `PRIVATE_DIR` | files of private libraries, one opaque subdirectory per account | Optional (see backup) | Quota per account + global ceiling |
| `DOWNLOADS_DIR` | quarantine of downloads before import | No | Yes; new downloads refused below a free-space threshold |
| Logs | stdout/stderr → journald or Docker | Depending on policy | Rotation by journald / Docker driver |
| Libraries | original media; a hidden `.protoflix` folder at the root of a library open to downloads receives what arrives (download, extraction, files dropped on the site, ADR 0035 §7 and 0047) before it is filed by a link, without a copy | Outside ProtoFlix's scope | — (written only by downloads) |

Recommendation: `TRANSCODE_DIR` on a separate fast disk or a size-bounded `tmpfs`, never on the same file system as `DATA_DIR` without a quota: a full disk would block the database's writes.

## 4. Native systemd service

Dedicated user with no shell and no home directory:

```bash
sudo useradd --system --no-create-home --shell /usr/sbin/nologin protoflix
```

Proposed unit (`deploy/systemd/protoflix.service`, to be created and tested):

```ini
[Unit]
Description=ProtoFlix media server
After=network-online.target
Wants=network-online.target

[Service]
Type=notify
User=protoflix
Group=protoflix
# GPU access only if acceleration is enabled:
# SupplementaryGroups=render video
EnvironmentFile=/etc/protoflix/protoflix.env
ExecStart=/usr/bin/protoflix serve
Restart=on-failure
TimeoutStopSec=30

StateDirectory=protoflix
CacheDirectory=protoflix
# Libraries read-only:
ReadOnlyPaths=/srv/media

NoNewPrivileges=yes
PrivateTmp=yes
ProtectSystem=strict
ProtectHome=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictSUIDSGID=yes
LockPersonality=yes
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6
# To be tested with hardware acceleration before enabling:
# PrivateDevices=yes   (incompatible with /dev/dri without DeviceAllow=)
# SystemCallFilter=@system-service
MemoryMax=8G
TasksMax=512
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
```

`Type=notify` assumes that the binary signals its readiness (`sd_notify`) once the database is open and the migrations applied; otherwise `Type=exec` (the current choice in `deploy/systemd/protoflix.service`). To be decided at implementation.

The `protoflix.db` file is created with `0600` permissions, owned by `protoflix` (`StateDirectoryMode=0750`, `UMask=0027`). There is no database password: the database's protection relies on the permissions of the file and the directory.

## 5. Docker Compose

Docker is an option, not a requirement (GPU access and mounts are sometimes simpler natively).

The reference file is `deploy/docker/compose.yaml`: a `server` container without privileges or capabilities, an `updater` container for updates (ADR 0027), and the volumes `protoflix-data` (database, images, backups) and `protoflix-app` (installed versions). For an Intel or AMD card, uncomment `devices` and `group_add`, with the GID of the host's `render` group. For Nvidia, uncomment `gpus`.

Points to check: the `protoflix-data` volume on a local disk of the host (not a network mount), the `render` GID differs from host to host, SMB/NFS mounts of the **libraries** already mounted on the host and then exposed as `:ro`. Only one coordinator may open the data volume: never run two coordinator `protoflix` containers on the same `protoflix.db`.

**Server links (ADR 0050) under Docker.** The key that makes up the server's identity (`push-install.key`) is in `protoflix-data`: recreating the container keeps the links. There is nothing to open. A server that no one can reach links itself to the other one and shares through that connection: it is the one that accepts the invitation. A few points specific to the container:

- **Host VPN (Tailscale, WireGuard).** The container, on Docker's network, does not see the host's interfaces: ProtoFlix cannot put the VPN address in its invitations on its own. The Links page says so, and "Add an address" lets you give it, with the published port (`100.101.102.103:8097`). The page remembers it for later invitations. Going out to a host VPN works without any setting, through the host's route. With `network_mode: host`, or Tailscale in a neighbouring container (`network_mode: service:tailscale`), ProtoFlix sees the VPN and adds its address itself.
- **MagicDNS names** (`machine.tailnet.ts.net`): the container's DNS does not always resolve them. Give the 100.x address instead.
- **Published port other than 8097** (`18097:8097`): the invitation carries the address the browser uses, so the right port. For an address added by hand, use the published port.
- Tried on 28 November 2026: a server in a capped container (2 cores, 2 GB), whose address was unknown to the other server, accepted an invitation from a server on the host (added address `host.docker.internal:8193`). Both titles reached the other server. One was played through the reverse connection, identical byte for byte, and the permitted copy of the other was made. Copying a title that is only playable is refused (403 `federation_copy_denied`).

## 6. Reverse proxy

The server does not handle TLS itself in V1: it listens in HTTP on loopback (or a private Docker network) behind a reverse proxy.

Requirements:

- TLS terminated at the proxy; HSTS on the proxy side once the configuration is stable.
- `PROTOFLIX_TRUSTED_PROXIES` restricted to the proxy's address; otherwise `X-Forwarded-For` is ignored.
- No buffering of streaming and SSE responses.
- Long timeouts for SSE; `Range` requests passed on as they are.
- Modest maximum body size, except on the upload routes of "My library" (resumable upload in chunks, ADR 0018): the chunk size is yet to be set, and the proxy must accept it.

### Caddy

```caddyfile
media.example.org {
    reverse_proxy 127.0.0.1:8096 {
        flush_interval -1          # SSE and streaming without buffering
        transport http {
            read_timeout 0         # long streams
        }
    }
    request_body {
        max_size 10MB
    }
}
```

### nginx

```nginx
server {
    listen 443 ssl;
    http2 on;
    server_name media.example.org;
    # ssl_certificate ... ; ssl_certificate_key ... ;

    client_max_body_size 10m;

    location / {
        proxy_pass http://127.0.0.1:8096;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_buffering off;           # streaming
        proxy_request_buffering off;
        proxy_read_timeout 1h;         # SSE, long playbacks
    }

    # Server links (ADR 0050): the reverse connection is an HTTP/1.1
    # upgrade, like a WebSocket. Caddy lets it through without any setting.
    location /api/v1/federation/peer/tunnel {
        proxy_pass http://127.0.0.1:8096;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_buffering off;
        proxy_read_timeout 1h;         # closed earlier: the other server opens a new one
    }

    location /api/v1/events {
        proxy_pass http://127.0.0.1:8096;
        proxy_http_version 1.1;
        proxy_set_header Connection "";
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 24h;
    }
}
```

The exact SSE path will be set by the OpenAPI specification (`api/openapi.yaml`).

## 7. Remote exposure

- Never expose port 8096 directly to the Internet.
- The administration endpoints remain reachable through the same domain but require the admin role; an option to restrict `/api/v1/admin/*` to local networks is planned.
- `/metrics` is never exposed by the proxy (separate listener, see `observability.md`).
- Whether a connection is local or remote (the "remote access" right, the quick code) is deduced from the client IP seen through `PROTOFLIX_TRUSTED_PROXIES` and from `PROTOFLIX_LOCAL_NETWORKS`. A wrongly declared proxy makes everyone appear local: `protoflix doctor` must report it.

## 8. Remote workers (planned, ADR 0020)

By default, all roles run in a single process, the **coordinator**, which is the only one to open `protoflix.db`. A remote worker (another process or another machine) **never** accesses the database: it talks to the coordinator through the internal API.

- **Coordinator**: `PROTOFLIX_INTERNAL_ADDR` (disabled by default), for example `10.0.0.5:8097` on the local network, or `127.0.0.1:8097` for a worker on the same machine. This address is **never** published by the public reverse proxy. TLS required outside `localhost` (certificate provided by the administrator; mTLS to be evaluated in phase 6).
- **Enrolment**: `protoflix worker enroll --name gpu-1`, run on the coordinator, produces a worker token (stored hashed, revocable in the administration). The token is passed to the worker through a file (`PROTOFLIX_WORKER_TOKEN_FILE`), never on the command line.
- **Source mapping**: each worker declares `source_id → local root` for the sources it can see (the same NAS may be mounted at a different path). A worker only claims jobs from sources it can read.
- **Failure**: a lost worker lets its lease expire. The job goes to another worker, and a playback transcoded by that worker is renegotiated by the client.

Example of a GPU worker (target, not tested):

```ini
# /etc/protoflix/worker.env on the GPU machine
PROTOFLIX_ROLES=worker
PROTOFLIX_COORDINATOR_URL=https://10.0.0.5:8097
PROTOFLIX_WORKER_TOKEN_FILE=/etc/protoflix/secrets/worker-token
PROTOFLIX_SOURCE_MAP=src_01JD…=/mnt/nas/films,src_01JE…=/mnt/nas/series
PROTOFLIX_TRANSCODE_DIR=/var/cache/protoflix/transcode
```

The worker's systemd service reuses the server's unit, with `SupplementaryGroups=render video` and `DeviceAllow=/dev/dri/renderD128 rw` for GPU access. A worker does not need a `DATA_DIR` containing a database. The names of the worker's variables will be fixed at implementation.

## 9. BitTorrent Downloads module (if enabled)

The BitTorrent client is not embedded in the binary: it runs as an **isolated external daemon** (ADR 0017), under a dedicated account, with writes limited to `DOWNLOADS_DIR`, without access to the libraries or the database. Incoming port closed by default; seeding disabled by default. The choice of daemon and a deployment example are to be set with the ADR.
- Alternatives to an open port (mesh VPN, tunnel): documented as the administrator's choice, not integrated into the product.

## 10. Forgotten password (ADR 0056)

A member asks the administrator for a code (Administration › Users, on their account). An administrator who has forgotten their own runs, on the server's machine, without stopping it:

```bash
sudo protoflix account reset-password your@address
docker compose exec server protoflix account reset-password your@address
```

The command prints a code, valid for 30 min and once, and the link to the page that opens it. It reads `/etc/protoflix/protoflix.env` if `PROTOFLIX_DATA_DIR` is not in its environment. The new password closes all the account's sessions.

## 11. Post-installation check (planned)

The `protoflix doctor` command: database open for reading and writing, `DATA_DIR` on a local file system (SMB/NFS mounts refused), WAL mode active, `PRAGMA quick_check`, migrations up to date, permissions of `protoflix.db` (`0600`), FFmpeg found and its version, directory permissions, disk space, read access to the libraries, presence of expected proxy headers, configuration warnings (non-loopback listener without a trusted proxy, secrets files too permissive, `PROTOFLIX_INTERNAL_ADDR` reachable from the Internet or without TLS outside `localhost`).
