<!-- translated from docs/api/module-protocol.md sha256:12e2e21c509bf75de3e667f309a91b59f729654a1e87ab5abad90593a68b941c -->

# External module protocol

Version 1. An external module (ADR 0024) is a separate, confined program. This document is enough to write one in any language. The reference code is `server/internal/modules/protocol`.

## A module's folder

```
<id>/
  manifest.json
  bin/<programme>
  assets/            optional: surface images (PNG, JPEG, WebP)
```

The program must be self-contained: under confinement, it only reads `bin/`, its data folder and `/dev/null`, `/dev/urandom`. A dynamically linked program would not find its libraries.

```json
{
  "protocol": 1,
  "id": "exemple.module",
  "version": "1.0.0",
  "name": "Exemple",
  "description": "Ce qu'il fait, pour l'administrateur.",
  "category": "metadata",
  "support": "experimental",
  "requires": [],
  "program": "exemple",
  "capabilities": {
    "network_hosts": [{ "host": "api.example.org", "why": "son API" }]
  },
  "settings": [
    { "key": "api_key", "label": "Clé API", "type": "secret", "required": true }
  ]
}
```

An unknown field gets the module refused: the server never ignores a capability it does not know.

| Field | Rule |
| --- | --- |
| `id` | Lower-case letters, digits, `_` and `.`, without `..`. The folder has this name. An identifier already taken is refused |
| `category` | `acquisition`, `live_tv`, `metadata`, `music` |
| `support` | `validated`, `experimental` |
| `program` | A file name in `bin/`, without a path |
| `settings[].type` | `bool`, `int`, `text`, `choice`, `secret` |
| `surfaces` | Optional: its places in the clients, see "Surfaces" |
| `text` | Optional: its words in other languages, see "Languages" |

### Languages

French is the manifest's reference language. `text` gives the same words in other languages, by a two- or three-letter code (`en`); the administrator reads them when their account is in that language. Whatever is left out stays in French.

```json
"text": {
  "en": {
    "name": "Example",
    "description": "What it does, for the administrator.",
    "settings": { "api_key": { "label": "API key", "help": "…", "choices": { "valeur": "Label" } } },
    "network": { "api.example.org": { "why": "its API" }, "network_public": { "why": "…" } }
  }
}
```

Every word belongs to something declared: a setting by its key, a choice by its value, a host as written in `network_hosts`, or `network_raw`, `network_configured`, `network_public`. The length limits are those of the French. Host names and the data folder stay the server's, which says them in English itself.

## Capabilities

They are shown to the administrator before activation, and checked by the server on every call.

| Capability | Effect |
| --- | --- |
| `network_hosts` | `net.fetch` to these exact names, over HTTPS, private addresses refused, redirects checked. A host `*.example.com` covers any name under `example.com` (not `example.com` itself): the domain must belong to someone, never a public suffix (`*.com`, `*.co.uk`, `*.github.io` are refused), and a name passes under it only in lower-case ASCII, without a final dot (ADR 0024, "Suffixes d'hôtes") |
| `network_configured` | `net.fetch` only to the addresses in a setting, separated by spaces, over HTTP or HTTPS, local network included. This setting is a mandatory text, with no default value: the administrator is the one who chooses |
| `network_raw` | Direct Internet sockets. Nothing is checked any more, local network and server included, and the interface says so |

The other capabilities in ADR 0024 (`media.read`, `catalog.read`, `results.write`, `jobs.run`, `events.read`) do not exist yet: they will arrive with the first module that needs them.

A module never receives a session, an account token or any information about a person. The server applies its permission checks before calling it.

## The channel

The `PROTOFLIX_MODULE_FD` variable gives the descriptor number, a socket already connected to the server. It is the only way to reach the server: without `network_raw`, creating a socket is refused, Unix sockets included.

On Windows (ADR 0075), the variable is `PROTOFLIX_MODULE_HANDLE`: it gives the number of an already open named pipe, inherited from the server, in place of the socket. The frames are the same.

The current directory, `HOME` and `TMPDIR` are the data folder. The environment contains nothing else.

## Frames

Each frame is a 4-byte length (big-endian), followed by a JSON message.

```json
{ "id": 7, "method": "net.fetch", "params": { } }
{ "id": 7, "result": { } }
{ "id": 7, "error": { "code": "forbidden", "message": "…" } }
{ "method": "log.write", "params": { } }
```

- Each side can call the other, and calls overlap: a response carries the `id` of its call.
- Without an `id` (or with 0), it is a notification, with no response.
- A frame of more than 2 MiB to the server, or of more than 16 MiB to the module, ends the conversation. So does a message that is neither a call nor a response.
- Beyond 32 calls in progress, the response is `busy`: retry later.
- A side that stops reading for more than 10 s loses the connection.

**Separate bytes.** A response can carry raw bytes in the frame that immediately follows it, instead of base64 in the JSON: the message says `"bin": n`, then comes a frame of `n` bytes, with no JSON. Only in a response, and only if the other side has said it reads them (`"binary": true` in `module.hello` for the module, in the server's response for the server). The frame size limits apply to them. The methods that use them say so; a module that does not say `binary` receives everything in JSON, as before. Passing large volumes as base64 in JSON took most of the time (about 100 MB/s, against 1 GB/s raw, measured on a PC).

## The module calls

### `module.hello`

The first call, within 10 s of start-up. Before it, everything is refused (`not_ready`).

```json
{ "protocol": 1, "module": "exemple.module", "version": "1.0.0" }
```

Response: `{ "protocol": 1, "capabilities": ["network.hosts"] }`.

A different `protocol` (`incompatible`) or a different `module` (`bad_request`) gets the program marked as unavailable, until the server restarts.

The engine of a described module (see "Described modules") does not know the module it runs: it introduces itself with `engine`, without `module`, and the server gives it the module in `described`.

```json
{ "protocol": 1, "module": "", "engine": "engine.blueprint", "version": "1.0.0" }
```

```json
{ "protocol": 1, "capabilities": [],
  "described": { "module": "x.rss_accueil", "version": "1.0.0", "graph": { "format": 1, … },
                 "settings": { "feed_url": "text", "count": "int" }, "surfaces": { "row": "home", "page": "nav" } } }
```

### `net.fetch`

```json
{ "method": "POST", "url": "https://api.example.org/x", "headers": { "Accept": ["application/json"] }, "body": "base64" }
```

Response: `{ "status": 200, "headers": { }, "body": "base64" }`.

Body of 1 MiB at most when sending, 8 MiB at most when receiving, 30 s at most, port 443 only (except for an address from `network_configured`, on its port), 4 calls in progress at most (`busy` beyond that). Methods: `GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE`. `Host`, `Content-Length`, `Connection` and proxy headers are refused. The server keeps the module's `User-Agent`, and sets `ProtoFlix-module/<id>` when it gives none. The response body comes as raw bytes if the module reads them (`binary`).

In Go, `protocol.FetchTransport` makes `net.fetch` the transport of an `http.Client`: `client := &http.Client{Transport: t}`, then `t.Use(peer)` once `protocol.Serve` has returned. Requests made before wait.

### `log.write`

```json
{ "level": "info", "message": "…" }
```

`level` is `debug`, `info`, `warn` or `error`. Beyond 20 lines per second or 64 KiB per minute, lines are lost. Texts are cut at 1,000 bytes, without control characters.

## The server calls

### `module.configure`

`{ "settings": { "api_key": "…" } }`, secrets in clear text, at each start-up and at each change. This call can arrive before the response to `module.hello`.

### `module.check`

Response:

```json
{ "state": "ok" }
{ "state": "setup_needed", "message": "Aucun compte relié" }
{ "state": "error", "message": "Le service refuse la clé" }
```

The module responds in less than 10 s. The message is shown to the administrator in its original language.

### Extension points

The server calls these methods on the single module that fills this role, designated by its identifier.

| Module | Method | Parameters | Response |
| --- | --- | --- | --- |
| `debrid.megadebrid` | `debrid.connect` | `login`, `password` | `token`, `name`, `premium_until` |
| | `debrid.unlock` | `token`, `link` | `link` |
| | `debrid.submit` | `token`, `magnet` | `ref`, `name`, `size`, `ratio`, `peers`, `rate`, `link` |
| | `debrid.torrent` | `token`, `ref` | `name`, `size`, `ratio`, `peers`, `rate`, `link` |

| `downloads.bittorrent` | `torrent.add` | `magnet` | `ref`, `name`, `has_info`, `size`, `done`, `rate`, `peers`, `complete`, `files` |
| | `torrent.status` | `ref` | the same response |
| | `torrent.stop` | `ref`, `delete` | nothing |
| `downloads.ytmusic` | `ytmusic.add` | `link` (a music.youtube.com, youtube.com or youtu.be link) | as for `torrent.add` |
| | `ytmusic.status` | `ref` | the same response; `size` is an estimate, `files` only arrives with `complete` |
| | `ytmusic.stop` | `ref`, `delete` | nothing |
| | `ytmusic.home` | `artists` (the artists listened to here, most listened to first), `fresh` | `account`, `shelves`: the rows of the Music page (ADR 0051) |
| | `ytmusic.search` | `query` | rows of `songs`, `albums`, `artists`, `playlists` |
| | `ytmusic.page` | `id` (`MPREb_…`, `UC…`, `VL…`) | the album, the artist or the playlist: `tracks`, `shelves` |

The server takes the files in `files` (`path`, `size`) from `torrents/` (`ytmusic/` for YouTube Music) in the data folder, and does not trust them: path, size, regular file and single link are checked, then the content is read again.

A refusal from YouTube Music carries `ytmusic_bad_link` (unreadable link) or `ytmusic_refused` (private track, removed, not available in the country: no point retrying); `ytmusic_unknown` says that the module has restarted, and the server gives the link again. See ADR 0049.

A refusal from a debrid service carries one of these codes, and its message is shown to the administrator: `debrid_bad_credentials`, `debrid_token_expired`, `debrid_not_premium`, `debrid_refused`, `debrid_unavailable`.

| Module | Method | Parameters | Response |
| --- | --- | --- | --- |
| `client.qbittorrent`, `client.transmission` | `transfer.add` | `magnet` | as for `transfer.status`, with `ref` |
| | `transfer.status` | `ref` | `name`, `size`, `ratio`, `peers`, `rate`, `done`, `files` |
| `search.torznab` | `search.query` | `query` | `results` (`title`, `size`, `seeders`, `magnet`, `source`), `failed` |

| `subtitles.opensubtitles` | `subtitles.search` | `kind`, `title`, `year`, `imdb_id`, `tmdb_id`, `parent_imdb_id`, `parent_tmdb_id`, `season`, `episode`, `languages` (two letters), `moviehash`, `file_name` | `results` (`id`, `language`, `release`, `downloads`, `hearing_impaired`, `hash_match`, `machine_made`), `credit`, `quota` (`remaining`, `reset_at`) |
| | `subtitles.fetch` | `id` | `name`, `data` (2 MiB at most), `quota` |

| `downloads.archives.more` | `archive.list` | `ref`, `size`, `from` | `entries` (`index`, `name`, `size`, `regular`, `encrypted`, `unknown_size`), `more` |
| | `archive.read` | `ref`, `size`, `index`, `offset`, `max` (1 MiB at most) | `data` (separate bytes if allowed), `eof` |
| | `archive.close` | `ref`, `size` | nothing |

The Archives module is the only one that also calls the server beyond the common calls: `archive.source` (`ref`, `offset`, `length` of 4 MiB at most) returns `data`, bytes of the archive that the server opened for it under this reference, separately if allowed. See ADR 0035, §6.

When `done` is true, `files` gives paths relative to the client's download folder (`path`, `size`). The server reads them in the folder set by the administrator, which the module cannot leave. A refusal carries `client_refused` (no point retrying) or `client_unavailable`.

## Surfaces

A module can appear on the TV and on the website without an update of these clients (ADR 0030). It declares surfaces there, which it fills with blocks, on request, in the vocabulary of `api/surfaces/schema.json`. It never supplies code, HTML or an external address.

```json
"surfaces": [
  { "name": "page", "placement": "nav", "clients": { "tv": false, "web": true }, "audience": "everyone",
    "refresh_s": 30, "label": { "fr": "Démonstration", "en": "Demo" }, "icon": "sparkles" }
]
```

| Field | Rule |
| --- | --- |
| `name` | `^[a-z][a-z0-9_]{0,31}$`, unique within the module; 16 surfaces at most |
| `placement` | `nav` (a page of the rail or the menu), `home` (a row of the home page), `title` (a section of the title page), `title.action` (a button of the title page), `player` (a line of the player), `settings` (a setting, on the module's page in the administration, never in the menu) |
| `clients` | `tv`, `web`, `mobile`: shown by default or not. Without `mobile`, the phone app follows `web`. The administrator then chooses, client by client |
| `audience` | `everyone`, `admins`, `downloads_allowed`, `live_tv_allowed` |
| `refresh_s` | 0 (never read again), or from 5 to 86400 |
| `label` | `fr` and `en`, 60 characters at most each |
| `icon` | A name from the schema's `x-icons` list; it is the icon of clients that do not draw `custom_icon` |
| `custom_icon` | Optional: the name of one of the module's icons, declared in `icons` (ADR 0058) |
| `since`, `essential` | Required block version (1 by default), and whether a client that is too old must say so rather than skip it |

A module can draw its own icons (ADR 0058), at the top level of the manifest. Each is a list of paths, as SVG path data in a 24 × 24 box, which clients draw as a stroke in the text colour, like their built-in icons:

```json
"icons": { "disque": ["M12 2a10 10 0 1 0 0 20a10 10 0 1 0 0-20z", "M12 9a3 3 0 1 0 0 6a3 3 0 1 0 0-6z"] }
```

The server refuses the module if an icon exceeds its bounds: 8 icons at most, 1 to 8 paths each, 1 KiB per path and 4 KiB per icon. A path contains only path commands, numbers, commas and spaces, and starts with `M` or `m`. A server older than this field refuses the manifest: in a repository, it keeps the module's previous version.

### `surface.render`

The server calls:

```json
{ "surface": "page", "params": { "scope": "mine" }, "context": { "item_id": "itm_…", "position_ms": 3720000 },
  "locale": "fr", "audience": "member", "subject": "Zx…" }
```

The module responds with the page, `{ "title": "…", "blocks": [ … ] }`, as the schema describes it. The context only contains what the placement gives: `item_id` for `title`, `title.action` and `player`, and `position_ms` (in 10 s steps) for `player`.

The module never receives the account. `subject` is a pseudonym specific to the module and the account: the same on every call, different for another module, and impossible to link to the account without the server's key. It is enough to keep per-person data, in the module's data folder. A purge of the module erases its key, and the pseudonyms then change.

An image is written `{ "asset": "logo.png" }` (a file in the module's `assets/` folder) or `{ "item_id": "itm_…" }` (the artwork of a title). The server replaces it with an address of its own: a client never sees an external address.

### `subject.forget`

`{ "subject": "Zx…" }`: an account has been deleted, and the module erases what it kept under this pseudonym. The server keeps the list of pseudonyms to forget for each module that has any. It gives it when the module starts, then as soon as another account disappears, at the next surface call. A module that does not know the call (`unknown`) is considered to keep nothing per person: the list is emptied. Any other error leaves the pseudonym in the list, for the next time. The module purge erases the list along with its key.

### `surface.action`

It is the same request, with `action` and the `values` of a form in addition. The server has already checked the audience and the values. The module responds with one of the schema's results: `toast`, `refresh`, `open_surface`, `open_item` or `form`.

### Limits

- **Timeout:** 2 s per call. Beyond that, the server gives up and serves the last valid page, marked `stale`.
- **Size:** 256 KiB for a page, 64 KiB for the result of an action.
- **Validation:** the server validates every response against the schema. A refused response becomes a `notice` block, and the error is logged for the administrator.
- **Images:** an image is 512 KiB at most. Its type is checked on its bytes, whatever its name, and only PNG, JPEG and WebP are accepted. The server reads it from the package, signed with the module, without calling the program: it is displayed even when the module is stopped.
- **Availability:** a module only has surfaces if it is enabled.

The `server/modules/exemple_surfaces` module uses every block and every placement. To load it:

```bash
deploy/package/dev-modules.sh /dossier/de/dev arm64 exemple_surfaces
PROTOFLIX_MODULES_DEV_DIR=/dossier/de/dev protoflix serve
```

## Described modules

A described module (ADR 0038) is made without code: its folder contains a graph of cards instead of a program, and the official engine `engine.blueprint` runs it, confined like any module.

```
<id>/
  manifest.json      "engine" instead of "program"
  graph.json         the logic: api/blueprints/graph.schema.json
  assets/            the surface images
```

```json
"engine": { "id": "engine.blueprint", "format": 1 }
```

- `format` is that of `graph.json`: 1, or 2 for a graph that has drawn screens (ADR 0037). The server chooses an engine that reads this format; the official engine declares `"formats": [1, 2]`.
- The capabilities are deduced from the graph: the hosts written in its HTTP requests go into `network_hosts` (with their `why`), and the setting from which a request reads the address goes into `network_configured`. The server recomputes these capabilities on loading and refuses a manifest that declares others. `network_raw` is refused.
- Each setting the graph reads, and each surface it fills, is declared in the manifest; each surface in the manifest has its display event.
- The server launches the engine instead of a program and gives it the graph in the response to `module.hello`. The engine reads no file of the module.

The engine itself responds to `module.configure`, `module.check`, `surface.render` and `surface.action`, within the budgets of ADR 0038 (10,000 cards, 1.8 s for a surface, 20 requests per run). An overrun or an error in a card returns `unavailable` with the card at fault, and a line in the log.

The engine is itself a package from the official repository, with the manifest `"kind": "engine"`: it is installed once, with no settings or process of its own, and serves all described modules. Without it, a described module is unavailable and says so. In development, it goes in the same folder:

```bash
deploy/package/dev-modules.sh /dossier/de/dev arm64 blueprint api/blueprints/examples/rss-accueil
```

To publish a described module, its files are the same on every machine: `pfrepo release -module linux/amd64=<dossier> -module linux/arm64=<dossier> …`. `pfrepo` refuses to sign a graph that does not match its manifest.

The `api/blueprints/examples/exemple-surfaces` graph redoes the `exemple.surfaces` module; `api/blueprints/examples/rss-accueil` shows an RSS feed in a row of the home page.

## Errors

`forbidden`, `bad_request`, `unknown`, `busy`, `unavailable`, `host_refused`, `too_large`, `incompatible`, `not_ready`.

An error can also carry `reason`, the cause of a refusal, and `retry_after`, in seconds. The server uses them to write the message in the administrator's language, and `message` remains for a server that does not know the cause. A subtitles module refuses with `subtitles_refused` and one of these causes: `quota` (the day's downloads used up, `retry_after` until the reset), `busy` (too many requests) or `login` (account refused).

## Lifecycle

- Enabling the module starts the program; disabling it stops it with `SIGTERM`, then `SIGKILL` after 5 s, along with everything it has launched.
- A program that stops is restarted, with an increasing wait. After 5 failures in a row, the module goes into error, until the administrator enables it again.
- Its data remains when it is disabled. The purge erases it.

## Developing a module

`PROTOFLIX_MODULES_DEV_DIR=/chemin/absolu` loads the subfolders of this folder, without a signature. This variable cannot be set from the interface. The module carries the `development` notice in the administration (`notices`), and stays `experimental` whatever its manifest says.

Confinement stays active. Without Landlock on the machine, the `no_confinement` notice is added, with the reason.
