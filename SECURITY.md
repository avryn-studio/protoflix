# Security policy

## Reporting a vulnerability

Please **do not open a public issue** for a security problem.

- Preferred: GitHub's private reporting, **[Report a vulnerability](https://github.com/avryn-studio/protoflix/security/advisories/new)** on this repository.
- Or by email: **hello@avryn.studio**, with "Security" in the subject.

Say what is affected (server, web app, Android TV or phone app, a module, the update or module repository), the version, and how to reproduce it. A proof of concept helps; please use your own server and media, never someone else's.

ProtoFlix is made by a small independent studio. We aim to acknowledge a report within 7 days, keep you informed until it is fixed, and credit you in the advisory and the changelog if you wish. There is no bug bounty.

## Supported versions

Only the **latest release** gets security fixes. Fixes ship as signed updates through `updates.protoflix.club`: servers with automatic updates receive them on their own, and the Docker image is republished.

## Scope

In scope: this repository's code and the project's official services (`updates.protoflix.club`, `modules.protoflix.club`, the push relay and the meeting point used by servers). Out of scope: third-party services a module connects to, and denial of service by sheer volume.

How ProtoFlix is defended is documented in [`docs/security/`](docs/security/): the threat model, transcoder hardening, secrets and privacy.

---

**En français.** Pour signaler une faille, n'ouvrez pas de ticket public : utilisez le signalement privé de GitHub (lien ci-dessus) ou écrivez à hello@avryn.studio. Seule la dernière version reçoit les correctifs, livrés par les mises à jour signées.
