<p align="center">
  <a href="https://protoflix.club"><img src="https://protoflix.club/og/en/accueil.png" alt="ProtoFlix: played as is. Otherwise, we tell you why." width="720"></a>
</p>

<h1 align="center">ProtoFlix</h1>

<p align="center">
  A free, self-hosted media server, with its own apps for the browser, Android TV and phones.<br>
  <a href="https://protoflix.club/en/"><b>Website</b></a> ·
  <a href="https://protoflix.club/en/install/">Install</a> ·
  <a href="https://protoflix.club/en/docs/">Docs</a> ·
  <a href="https://protoflix.club/en/bench/">Benchmarks</a> ·
  <a href="https://protoflix.club/en/support/">Support the project</a> ·
  <a href="#en-français">Français</a>
</p>

---

Media servers can play almost anything. They rarely say how, and never what they gave up along the way. ProtoFlix plays your films, shows and music **as they are**, and when it has to convert something, the playback plan tells you **why**: an audio track, a container, an image-based subtitle.

- **Every playback is explained.** Direct play first; any conversion is a visible line in the plan, never a silent re-encode.
- **Your library never loses anything silently.** A sleeping disk or an unplugged cable does not make a title or its watch history vanish.
- **Figures are measured, not claimed.** Hardware support comes from real machines (Intel N100 and UHD, AMD Radeon, Nvidia RTX, a Pixel 6), with the protocol published.
- **One contract for every screen.** The web app, the Android TV app and the phone app follow the same API and the same playback rules.
- **Nothing leaves your server without your yes.** No account with us, no telemetry, no ads.
- **Signed, sandboxed modules** add what is missing (live TV, downloads, music) without touching the core.
- **Coming from Plex, Jellyfin or Emby?** ProtoFlix picks up what people have watched and where they stopped, after a dry-run preview ([what comes over from each](https://protoflix.club/en/migrate/)). Both servers can run side by side.

## Install

ProtoFlix runs on a recent Linux (Debian 12 and 13, Ubuntu 24.04 and later), on x86-64 or ARM64, as a `.deb` package, an archive, or with Docker. It brings its own FFmpeg build and updates itself, signed by the project's keys.

```bash
wget https://protoflix.club/compose.yaml
docker compose up -d
```

Then open `http://<your-server>:8097`. Every system, with its exact commands and what was tried on it: **[protoflix.club/en/install](https://protoflix.club/en/install/)**.

| Hardware | Acceleration |
|---|---|
| Intel integrated graphics | VAAPI, QSV |
| AMD graphics | VAAPI |
| Nvidia | NVENC |
| No graphics card | CPU, always available |

## Repository

```text
server/      the Go server (single binary "protoflix")
web/         the React web app
apps/        native Kotlin apps: core/ (shared), tv/ (Android TV), mobile/ and mobile-android/, wear/ (Wear OS)
engine/      ProtoFlix's FFmpeg build and its patches (also at avryn-studio/protoflix-ffmpeg)
api/         the OpenAPI contract shared by the server and every client
deploy/      packages, systemd units, Docker
docs/        architecture, ADRs, guides, security, operations, benchmarks
```

Developing locally needs Go 1.27 and Node 22: `cd server && go run ./cmd/protoflix serve`, then `npm --prefix web run dev`. Start with [`docs/architecture/README.md`](docs/architecture/README.md).

## How it is made

ProtoFlix is built by one developer at [AVRYN](https://avryn.studio), an independent studio in France. A large part of the code is written with Claude, Anthropic's AI model, used as a development tool; nothing ships without being tried on real hardware and reviewed by hand. More on [the Why page](https://protoflix.club/en/why/).

## Licence

ProtoFlix is free software under the **GNU Affero General Public License v3** ([`LICENSE`](LICENSE)). You may use, study, modify and share it; any modified version, including one offered as an online service, must publish its code under the same licence. There is no copyright assignment: ProtoFlix cannot be closed again, by anyone, its author included.

- The FFmpeg patches (`engine/ffmpeg/patches/`, mirrored at [avryn-studio/protoflix-ffmpeg](https://github.com/avryn-studio/protoflix-ffmpeg)) follow FFmpeg's licence (LGPL 2.1 or later, GPL when built with x264). Fonts keep theirs (SIL OFL). The Blender Foundation films used in the demo are under Creative Commons Attribution.
- The licence covers the code, not the name and logo: a modified version must use another name, and cannot present itself as the official updates or module repository, which are signed by the project's keys.

## Support ProtoFlix

ProtoFlix is free and stays free: no subscription, no ads, nothing reserved for those who pay. But your server's updates, modules and relay run on a server the project pays for every month, as does the tool used to build it. If ProtoFlix is useful to you, a donation helps it last.

<p>
  <a href="https://ko-fi.com/protoflix"><img src="https://img.shields.io/badge/Donate-Ko--fi-FF5E5B?logo=kofi&logoColor=white" alt="Donate on Ko-fi"></a>
</p>

| What ProtoFlix costs | |
|---|---|
| Dedicated server, shared | €68.86 per month |
| protoflix.club domain | €16.49 per year |
| Google Play, planned | $25 once |
| Claude, to build it | €20 per month |

Once or every month, on [Ko-fi](https://ko-fi.com/protoflix). Where the money goes: [protoflix.club/en/support](https://protoflix.club/en/support/).

---

## En français

ProtoFlix est un serveur multimédia libre et auto-hébergé, avec ses applications pour le navigateur, la TV Android et le téléphone. Il lit vos films, séries et musique **tels quels**, et quand il doit convertir, le plan de lecture dit **pourquoi**. Gratuit pour toujours : sans abonnement, sans publicité, rien de chez vous ne part chez nous.

- Le site : **[protoflix.club](https://protoflix.club)**, l'installation : [protoflix.club/installer](https://protoflix.club/installer/), la documentation : [protoflix.club/docs](https://protoflix.club/docs/).
- Licence **AGPL-3.0**, sans cession de droits : une fois publié, ProtoFlix ne peut plus être refermé. Les correctifs de FFmpeg gardent la licence de FFmpeg ; le nom et le logo ne sont pas couverts par la licence.
- Fait par [AVRYN](https://avryn.studio), studio indépendant en Aveyron, en grande partie avec Claude, le modèle d'IA d'Anthropic. Pour aider : [un don sur Ko-fi](https://ko-fi.com/protoflix), une fois ou chaque mois ; où va l'argent : [protoflix.club/soutenir](https://protoflix.club/soutenir/).
