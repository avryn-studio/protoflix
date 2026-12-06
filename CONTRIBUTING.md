# Contributing to ProtoFlix

Thank you for wanting to help. ProtoFlix is developed by [AVRYN](https://avryn.studio), a small independent studio, so the most useful contributions are often the simplest ones.

## Ways to help

- **Report a bug.** Open an issue with the form. For playback problems, the **playback plan** (in the player, or the "Why is it transcoded?" page) says what the server decided and why: paste it.
- **Try your hardware.** Results from machines we do not have (GPUs, NAS, ARM boards, TVs) are precious. Say the model, the system and what happened.
- **Suggest a feature.** Explain the need before the solution: what you wanted to do, and what got in the way.
- **Write a module.** Modules add sources and features without touching the core: see [`docs/`](docs/) and the module protocol on [protoflix.club/en/docs](https://protoflix.club/en/docs/).
- **Talk about it.** Telling people who run a home server is help too.

Questions are welcome in [Discussions](https://github.com/avryn-studio/protoflix/discussions). Security problems go through [SECURITY.md](SECURITY.md), never a public issue.

## Code

Please **open an issue before a large change**, so we can agree on the approach first. Small fixes can come straight as a pull request.

- **Languages.** Issues and pull requests in English or French. The code, its comments and the commit history are mostly in French and English mixed; write in the one you are comfortable with.
- **Layout.** `server/` (Go), `web/` (React), `apps/` (Kotlin), `engine/ffmpeg/` (our FFmpeg build), `api/` (the OpenAPI contract every client follows), `docs/` (architecture, ADRs, guides). Start with [`docs/architecture/README.md`](docs/architecture/README.md); large decisions are recorded as ADRs in [`docs/adr/`](docs/adr/).
- **The rules that matter here.** Direct play first, and every conversion explained. Nothing leaves a user's server without their yes. Few dependencies: the standard library first, and a new dependency must justify its cost. Figures are measured on real hardware, with their conditions.
- **Checks.** What CI runs:
  - server (Go, version in `server/go.mod`): `cd server && sh scripts/check.sh --full`
  - web (Node 22): `cd web && npm ci && npm run api:check && npm run build && npm run lint && npm run lint:css && npm run lint:i18n && npm test`
- **Changing the API.** Edit `api/openapi.yaml` first, then the server and the clients; `npm run api:check` keeps them in step.

## Licence

ProtoFlix is under the [AGPL-3.0](LICENSE). By submitting a contribution you agree that it is published under that licence. There is **no copyright assignment** and no CLA: you keep the rights to your work, and ProtoFlix can never be closed. Changes to FFmpeg (`engine/ffmpeg/`) follow FFmpeg's licence (LGPL 2.1 or later).

Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md).

---

**En français.** Les tickets et les propositions sont bienvenus en français comme en anglais. Ouvrez un ticket avant un gros changement. Aucune cession de droits : votre contribution est publiée sous AGPL-3.0, et vous en gardez les droits.
