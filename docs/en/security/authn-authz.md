<!-- translated from docs/security/authn-authz.md sha256:23c32068252f85dc16de0540cc85baa81ea110fa9f00dc26ba6e9e353915a510 -->

# Authentication and authorisation

> State as of 2026-11-29, checked against the code during the V1 audit (`audit-v1.md`, zone 1). This document says **what the code does**. What is not done is marked **not done**. Related decisions: ADR 0008 (opaque identifiers), 0009 (accounts, per-device sessions, quick code), 0017 (downloads), 0018 (private library), 0040 (welcoming family and friends), 0046 (sign-in by user name, proposed), 0056 (forgotten password), 0060 (two-factor authentication).

## 1. Accounts

### 1.1 One account per person

There are **no** profiles under an account. Each person in the household or circle has **their own account**:

- e-mail (sign-in identifier) and password (Argon2id);
- role: `admin`, `adult` or `child`;
- display name, colour and language (visual identification on shared devices);
- rights set by the administrator (§ 6.2).

Progress, history, "My list", playback preferences and the private library belong to the **account**. The e-mail cannot be changed from the account.

### 1.2 Roles

| Role | Scope |
|---|---|
| `admin` | Administration: libraries, accounts and rights, invitations, tasks, diagnostics, logs, modules. **Does not see** other accounts' private data (§ 7), except the playback history (decision of 2026-11-07). |
| `adult` | Browsing and playback in the libraries granted, according to their rights; management of their account, devices and private library. |
| `child` | Like `adult`, with an age limit always set and no live TV by default. |

No custom roles in V1: the "role + per-account rights" combination covers a household's needs.

Safeguards in the code (`identity/admin.go`):

- the last active administrator can be neither demoted nor deactivated;
- nobody deletes their own account;
- switching an account to `child` imposes an age limit and removes live TV;
- every administration check goes through `Principal.IsAdmin()`, which refuses a session opened with a quick code (§ 3.3).

### 1.3 The owner account

The **owner account** is the one that created the server: it is read from the `server.setup` audit event. If it is no longer an active administrator, the oldest active administrator takes its place (`OwnerAccount`). `GET /api/v1/accounts` marks it with `owner: true`.

**Only it acts on another administrator's account**: password reset, role, state, rights, two-factor authentication, deletion. Each administrator keeps control of their own account, and every administrator of adult and child accounts. Owner's decision of 2026-11-29 (V1 audit, § 1.1): without it, an administrator could take over another's account by resetting its password.

### 1.4 Membership by invitation only

- **First start**: the first administrator is created from the local network only, with an 8-character code. The code is renewed at each start, written to the logs and to `DATA_DIR/setup-code` (mode 0600), then erased as soon as the administrator exists. `PROTOFLIX_SETUP_TOKEN` can set it.
- **Afterwards**: no open sign-up. The administrator creates an invitation; the person opens `/invitation/:code` and creates their account.
- Invitation: 144-bit random code, stored **hashed**, **single use**, 7 days, revocable, with role and rights set by the administrator. A used or expired code gives the same error as an unknown code.

## 2. Passwords

- **Argon2id**, `m = 19 MiB`, `t = 2`, `p = 1`, 16-byte salt, 32-byte key, in PHC format (`identity/password.go`). This is the OWASP minimum, chosen for small machines (Pixel 6, N100). The parameters are kept with the hash: a weaker hash is redone at the next sign-in.
- **At most 4 Argon2 computations at once** on the server. Beyond that, requests wait their turn, with no cap on the queue: a known risk (review of 2026-11-07).
- **8 to 256 characters**, counted in characters; no composition rule (choice of 2026-11-05). Refused, by a local check with no external call (`identity/validate.go`):
  - the e-mail itself, or its local part barely changed;
  - the most common passwords (embedded list);
  - a repeated character, a sequence (`12345678`, `abcdefgh`), a keyboard row (`azertyuiop`, `qwertyui`).
- Same answer and same cost for "unknown account" and "wrong password": a dummy hash is computed for an unknown e-mail.
- **Changing one's password** requires the old one. The account's other sessions close and all its quick codes are erased, in one transaction.
- **Forgotten password** (ADR 0056): a single-use code, given by the administrator (24 h, in memory) or produced by `protoflix account reset-password <email>` on the machine (30 min, file `DATA_DIR/password-reset`). Both close the sessions and erase the quick codes. No e-mail.

## 3. Shared devices and sessions

### 3.1 Server model

| Table | Role |
|---|---|
| `devices` | A client device (browser, TV, phone). It receives a 256-bit **device secret** at its first sign-in: HttpOnly `protoflix_device` cookie (400 days) on the web, sealed by the Keystore on the phone and the TV. Only its SHA-256 is kept. Name, client, last activity, last network (local or remote). |
| `account_sessions` | One session per **(account, device)** pair. 256-bit opaque token; only its **SHA-256** is kept. State `active`, `locked` or `revoked`; "opened with a quick code" mark. |
| `device_unlocks` | Argon2id hash of the **quick code** for an (account, device) pair, failure counter. |
| `password_proofs` | Date of the last password typed for an (account, device) pair: the quick code expires 90 days later (§ 3.3). |
| `second_factors` | An account's TOTP secret and remaining recovery codes, sealed by the server key (§ 10). |

**Opaque** sessions in the database (no JWT): immediate revocation, no signing key. `Authenticate` rereads the session, the account's state, its rights and remote access on every request. The last-used date is written at most once a minute.

### 3.2 Accounts remembered on a device

- A device's sign-in screen lists the accounts **remembered on that device** (display name, colour, ways to unlock): those with a non-revoked session on that device.
- This list is only served to whoever presents the device secret (`GET /devices/current/accounts`). It does not show the e-mail.
- "Sign out" **locks** the session: the account stays remembered and unlocks with the password or the quick code. "Forget this account" (`?forget=true`) revokes it.
- An account's owner revokes any of their devices (`DELETE /me/devices/{id}`): that device's session and quick code disappear, and its notifications stop (§ 3.7). **Not done**: the administrator cannot revoke another account's devices. They can deactivate the account, which closes all its sessions.

### 3.3 Quick code (4 digits)

- Optional, **per account**, and only if the administrator has allowed it for that account (`quick_code_allowed`).
- Valid **only** on the device where it was set: it is tied to the (account, device) pair.
- **5 wrong attempts**: the code is erased and the password is required. The counter is durable, counted before the check: a burst gets no more attempts.
- **Refused from outside the home**, unless the administrator allows it (`quick_code_remote`).
- **Expires 90 days** after the last password typed on that device (decision of 2026-11-29). It is then no longer offered; if tried, it is erased (`quick_code_locked`). What counts as proof: sign-in, unlock or confirmation by password, server creation, invitation, new password, setting a code. What does not: a QR link, a pairing.
- **A session opened with a quick code does not administer** until the password has been given again (`POST /auth/confirm-password`). Nor can it set a new code, or turn two-factor authentication on or off. If it gives an account to another device, through a QR link or a pairing, that device's session keeps the same mark (V1 audit fix, § 1.5).

**Accepted limit**: 4 digits, 10,000 combinations; with 5 attempts, someone guessing at random has a 0.05 % chance. The quick code is a **local convenience** for switching accounts on a shared screen, **not** an authentication factor. It does not protect against someone who knows it or saw it typed.

### 3.4 Signing in without a password

| Means | Secret | Lifetime | Limits |
|---|---|---|---|
| **Pairing** (`/appareil`): the TV or phone shows a code, an account signed in elsewhere enters it | 8 characters out of 31 (about 40 bits); 256-bit follow-up token kept by the device | 10 min, in memory | 8 pending per address; 1,024 in total, at most half of them for requests from outside. Entering the code requires an account and counts errors. |
| **QR link**: the web shows `protoflix://signin?server=…&token=…`, the phone reads it | 256 bits | 2 min, single use, in memory | 4 pending per account, 1,024 in total |

In both cases, the account must be active and allowed from where the device is. Two-factor authentication is not asked again: the session vouching for it has already passed it.

### 3.5 Transport and CSRF

| Client | Transport | Protection |
|---|---|---|
| Web | HttpOnly session cookie, `SameSite=Lax`. Over HTTPS (direct, or behind a declared proxy that says so): `__Host-protoflix_session`, `Secure`, and **only** the `__Host-` names are read. Over HTTP: `protoflix_session`. | Every write to `/api/` must come from an allowed origin (`Origin`, else `Referer`). With a session cookie, it must also send back the CSRF cookie in `X-CSRF-Token` (double submit). |
| Phone, TV | `Authorization: Bearer <token>` (`session_mode: "token"`), sent only to the session's origin | A request carrying `Authorization` skips the CSRF check: a third-party site cannot set that header without a preflight, and the server sends no CORS header. **This holds as long as no CORS is added.** |

The phone and the TV try `https://` first when the address is typed without a scheme, then `http://` (decision of 2026-11-29). They accept plain HTTP and user-added certificate authorities, for home servers.

### 3.6 Lifetimes

| Item | Lifetime |
|---|---|
| Session (inactivity) | 30 days, sliding |
| Session (absolute) | 180 days; a password sign-in after that date opens a fresh session |
| Quick code | 90 days after the last password typed on the device |
| Two-factor challenge | 5 min, 5 attempts |
| Playback token | 4 h, renewed during playback (§ 5) |
| Invitation | 7 days, single use |
| Pairing code | 10 min |
| QR link | 2 min |
| Forgotten-password code | 24 h (administrator), 30 min (command) |
| First-start code | until the next start |

**Not done, and removed from the docs**: rotating access and refresh tokens for the apps (they use the same session as the web, and a 401 sends them back to sign-in); re-entering the password within 15 min for sensitive actions. Only a session opened with a quick code has to give its password again.

### 3.7 Revocation

- New token at each sign-in, unlock, pairing, QR link and new password. No rotation during a session's life.
- Password change or reset: all the account's other sessions and all its quick codes disappear.
- Account deactivation: all its sessions are revoked. Rights and remote access are reread on every request, so they apply from the next one.
- **Notifications** only go to a device where the account still has a non-revoked, unexpired session (V1 audit fix, § 1.13).
- **Not done**: cleaning up revoked or expired sessions, devices without a session, and `audit_events` (V1 audit, open).

## 4. Rate limiting

`identity.Throttle`, in memory (ADR 0013), lost on restart, which is accepted. The quick code's counter, however, is **durable**.

- Each key gets **5 failures** in a 15 min window; `account:` keys get **50**, so that a stranger cannot cheaply lock an account. Beyond that, the wait is 30 s, doubled at each failure up to 15 min. A success clears the account's key, never the address's.
- Attempts **in progress** count: a burst sent all at once gets no more tries than someone patient.
- An IPv6 address counts by its /64.
- Memory capped at 10,000 keys, but an `account:` key still counting failures is never evicted before the end of its window (V1 audit fix, § 1.7).

| Flow | Keys |
|---|---|
| Password sign-in | address; e-mail + address; `account:` + e-mail |
| Unlock (password or quick code) | address; account + device |
| Password change or confirmation, two-factor authentication (password) | `pw:` + account |
| Two-factor code | address (checked before even looking up the challenge); `2fa:` + account |
| First start, QR link, forgotten password | address |
| Entering a pairing code | `pairing:` + account; address |
| Invitation lookup | address |

The client address comes from `X-Forwarded-For` (all its lines) only if the connection comes from a proxy listed in `PROTOFLIX_TRUSTED_PROXIES`. A request carrying forwarding headers without coming from a declared proxy counts as **remote**. Local or remote is decided on the server side, from that address and the local ranges, never on the client's word.

**Not done**: a general limit per account and per family of API routes.

## 5. Playback tokens

Players (`<video>`, hls.js, native players) request files, playlists, segments and subtitles without always being able to attach `Authorization`.

- When a **playback session** is created, the server checks access (library, age limit, remote access, maximum remote quality) and issues a **playback token**: an HMAC-SHA256 truncated to 16 bytes over the playback session and its expiry, with a key derived from the server secret. Nothing is stored in the database.
- The token opens **only** that session's resources. It is carried in the **path** (`/api/v1/media/s/{token}/…`) so that relative addresses in HLS playlists work without rewriting.
- 4 h at most, renewed by the API during playback. On each request, delivery checks that the playback session is alive, the account active and the device still allowed.
- Logs name the route, never the raw path. An application error quoting a media address has its token masked before being written (V1 audit fix, § 1.12).

Accepted risks: the token may appear in the proxy's logs; a token taken at home stays valid outside until it expires.

## 6. Permission model

### 6.1 Rules

1. **Shared libraries**: visible only if granted to the account. Otherwise `404`, not `403`, so as not to confirm they exist.
2. **Age limit** per account, always set for a `child`. A title with **no known rating** is hidden under any age limit (`catalog.visibleRoot`).
3. **Remote access**: allowed or not per account, with a **maximum remote quality**, enforced by the server, never by the client.
4. **Quick code** allowed or not per account, and from outside or not (§ 3.3).
5. **Private library**: for the owning account only (§ 7, ADR 0018). It is in no library list; the administrator has no access to it, neither through the title routes nor through their corrections, and sees "Private content" instead of the title in playback lists. Tests: `privatespace/security_test.go`.
6. **Administration**: `admin` role, outside a session opened with a quick code.

The age limit and libraries are applied **in the queries** of the catalogue, search, "Continue watching", music, images, previews, trailers, people, collections, links between servers and playback: they all go through `visibleRoot`, `visibleCollection`, `visiblePerson` or `scoped`. The remote control makes the TV play with its own session, so with the rights of the TV's account.

### 6.2 Rights set by the administrator (`identity.Policy`)

| Right | Values |
|---|---|
| Visible libraries | all, or a list |
| Age limit | All ages, -10, -12, -16, none |
| Remote access | yes or no; maximum remote quality |
| Quick code | allowed or not; from outside or not |
| Private library quota | size (0: disabled) |
| Downloads | allowed or not (module disabled by default) |
| Live TV | allowed or not; not for a child, unless the administrator knowingly opens it |
| Offline copies | allowed or not |

### 6.3 Where to check: the domain layer, not only the handler

**Each domain service receives the caller (`identity.Principal`: account, session, device, role, rights, network, "quick code" mark) and checks access to the requested object itself.**

- The HTTP handler authenticates (`authAPI.authed`) and may refuse early (`adminOnly`). That refusal is **one more defence**, not the check.
- Catalogue lists put the access filter in the SQL; they do not load everything to sort it in memory afterwards.
- Tasks started by an account carry its identity; system tasks say so.

## 7. Privacy between accounts

**Private** to the account: "My list", progress, playback preferences, private library (files and metadata), devices (the administrator sees their number and the last name).

- **The administrator sets the rights but does not see this data.** No administration route returns the list or the contents of another account's private library; domain services refuse the administrator on these objects, like any other account.
- Exceptions, documented and minimal:
  - **playback history**: the administrator sees who watched what, on which device and when (decision of 2026-11-07). Clearing one's history also clears these lines;
  - **current playbacks** show who is watching what for shared libraries, and "Private content" for a private file;
  - **quotas**: the space used per account, not the files;
  - **audit**: sensitive actions, without what was watched.
- **Honest limit**: whoever controls the machine (root, the database file, its backups, the storage) can read this data, which is not end-to-end encrypted. Privacy between accounts protects from other users **and from the administrator going through the application**, not from the person who has the machine.

## 8. Modules with specific rights

- **Downloads** (ADR 0017): module disabled by default, enabled by the administrator. An account only starts a download if the administrator allows it, and only towards a permitted destination: a shared library on which it has an explicit write right, or its private library. The destination is designated by identifier, never by path. Files **dropped on the site** (ADR 0047) are downloads with the `upload` source: same rights, checked on each chunk, same bounds (size, quota, disk reserve). A dropped folder's paths are never used as paths; a path leaving its folder makes the whole drop refused.
- **Private library** (ADR 0018): files sent by the owner only, within their quota; objects invisible to any other account, administrator included (§ 7).

## 9. Tests

In place:

- the V1 audit's attacks, each written as a test: `transport/httpapi/audit_identity_test.go` (quick code passing on administration, cookies over HTTPS, owner account, two-factor authentication), `identity/throttle_audit_test.go`, `identity/pairing_audit_test.go`;
- the review of 2026-11-07: `transport/httpapi/security_test.go`;
- the quick code (device, attempts, outside, expiry): `identity/sqlstore/service_test.go`;
- the contract: every route served must be in `api/openapi.yaml` (`contract_test.go`).

**Not done**: an inventory test that fails when a route has no declared access level (V1 audit zone 2), and a systematic test of each route for the owner, another adult, a child, the administrator and an anonymous caller.

## 10. Two-factor authentication

Done on 2026-11-29 (ADR 0060). **Each account's choice, never mandatory.**

- TOTP code (RFC 6238: SHA-1, 6 digits, 30 s, one step of tolerance), never accepted twice. The computation is shared with the project site (`platform/totp`).
- Turned on from one's account, with the password then a first correct code. **10 recovery codes** (`xxxx-xxxx`, 40 bits each) are then shown once. Secret and remaining codes are sealed by the server key (`secretbox`), tied to the account.
- **Asked for** at password sign-in (401 `second_factor_required` with a challenge, then `POST /auth/second-factor`) and after a reset code given by the administrator.
- **Not asked for** when unlocking an account remembered on the device, when confirming the password after a quick code, for QR links and pairings: the device, or the session vouching for it, has already passed both steps.
- **Removed** by oneself (password), by the administrator for a member (only the owner account for another administrator), or by the command on the machine, which remains the emergency exit.
- **Not done**: WebAuthn and passkeys, to be assessed later.

## 11. Audit

`audit_events` receives, without any secret value:

- server creation (`server.setup`), server name and language;
- invitations created, accepted, revoked;
- accounts changed (role, state), rights changed, accounts deleted;
- password changed, confirmed, reset; reset code given;
- two-factor authentication turned on or off, recovery codes renewed or used;
- administration actions outside accounts: modules, metadata sources, updates, imports from Jellyfin or Emby, links between servers.

**Not done**: successful and failed sign-ins (only a metric counts them), one-year retention (nothing is purged) and reading the audit by the administrator.
