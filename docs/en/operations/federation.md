<!-- translated from docs/operations/federation.md sha256:b74654e6ed0ee655a6dce2542a223d426fc6e842ab4bf3da2a7a3660e3f84956 -->

# Linking two servers

Two ProtoFlix servers can be linked to share films and series: at a friend's, within the family, between two homes. Nothing is shared until you choose it, and each server stays in control of what it gives. The choices and their reasons are in ADR 0050; this guide says how to do it.

## What you need

- Two recent ProtoFlix servers (both with server links).
- An administrator account, or an adult account that an administrator has allowed to create links (**Links between servers** page, section "Who can make links", visible to the administrator).
- **One of the two servers reachable by the other.** One is enough: see "Who invites, who accepts".
- Clocks set to the right time (within 5 minutes). On Linux, the system's NTP synchronisation is enough.

## Linking

1. On the server that invites: account menu, **Links between servers**, **Invite a server**. Give a name ("Bruno's place"), then **Create the code**.
2. Copy **the message** offered and send it however you like (messaging app, email). The code works once, for 7 days. It gives access to nothing: it only allows the link to be created.
3. On the other server: **Links between servers**, **Accept an invitation**, paste the whole message, **Link**.
4. Both servers now show the link, with the other's fingerprint. You can compare it out loud if you want to be sure.

The link starts empty: neither side sees anything of the other.

## Who invites, who accepts

This is the point that matters most.

- **If one of the two servers cannot be reached from outside** (router without an open port, no public address): **it is the one that accepts the invitation**. It contacts the other, then itself keeps a connection open to it. The other server goes through that connection, and the link works in both directions, without opening anything on the router.
- **If both can be reached**: it does not matter.
- **If neither can be reached** (two routers without an open port, or two servers under Docker): turn on **Meeting point protoflix.club** on both servers, at the bottom of the **Links between servers** page (administrators). The two servers find each other there through anonymous tokens, which say neither who they are nor whom they are linked to, then connect directly through their routers, over encrypted QUIC. Videos never go through protoflix.club. An invitation can be accepted this way too. It only fails when both routers change ports for every destination (some mobile operators): you then need a shared VPN (Tailscale, WireGuard, ZeroTier), or a public address for one of the two.

The **Invite a server** page says what your server knows about how it can be reached: from the Internet, only through your VPN, or only at home. When it can only be reached at home, the page advises swapping the roles.

## Addresses, VPN and Docker

- An invitation carries the public address set in the **Welcoming friends and family** module, the server's VPN addresses (Tailscale, WireGuard…) and the address through which you open ProtoFlix.
- Outside your network and your VPN, the other server must be reached over **HTTPS**. On the home network or through a VPN, plain HTTP is accepted.
- **Under Docker**, the container does not know the addresses of the machine that runs it. In **Invite a server**, choose **Add an address (VPN, Docker…)** and give the machine's address, on the local network or the VPN, with the published port (for example `192.168.1.20:8097` or `100.101.102.103:8097`). Without it, the code works for no one. Simpler still: have yourself invited, and accept from the server under Docker. The page remembers it for next time. With `network_mode: host`, or Tailscale in a neighbouring container, ProtoFlix finds the address on its own.
- **HTTPS without a domain name** (links v2, since 1.2): with `PROTOFLIX_FEDERATION_TLS_ADDR=:8443`, the server opens a second port, for linked servers only, whose certificate is made of its installation key. The other server checks that key itself (the one whose fingerprint the code carries, then the link's): no authority, no domain, no proxy. The invitation then carries `https://` and the machine's public IPv6 addresses (not the temporary ones, which change every day). The box only has to let that port in, over IPv6 or through an IPv4 port forward; in the latter case, give the address seen from the Internet with `PROTOFLIX_FEDERATION_TLS_PUBLIC=name-or-ip:8443`. A browser cannot open this port: it serves servers only.
- Behind **nginx**, the reverse connection needs HTTP upgrades to be passed through, as for a WebSocket: see the `location /api/v1/federation/peer/tunnel` block in the [installation guide](deployment.md). Caddy and Traefik need nothing.
- A link address cannot be this machine itself (`localhost`) or a reserved address. To try two servers on the same computer, start them with `PROTOFLIX_FEDERATION_LOOPBACK=true`.

## Sharing

On the link's card, **What I share**:

- For each library, or for a specific title: **Nothing**, **See** (the title pages), **Play** (watch them), **Copy** (make a copy on the other server). A title set on its own takes precedence over its library.
- You share only what your account can see, and only for as long as it can see it. What is shared with you is never shared on.
- A copy stays on the other server, even if you stop sharing afterwards.

**Limits** of the link:

- **Simultaneous streams** (2 by default), copies included.
- **Bandwidth**: what the other server can draw from your connection. A film heavier than its share is transcoded on your side to fit under it, if transcoding is allowed.
- **Allow conversion**: otherwise, only devices that play the file as is can watch.

**Suspend** cuts everything off at once, current playbacks and copies included, without forgetting anything. **Undo the link** forgets it on both sides. Removing a share also cuts off what was in progress.

## Receiving

- Shared titles arrive in your catalogue: a "Shared by …" row per link on the home page, search, filters ("Where titles come from"). A badge on the poster says who is sharing.
- A film you already have, or that two servers share with you, is shown only once: yours first. Its page says where else it can be found.
- At first, only the account that accepted the invitation sees what the link brings. On the link's card, it can open it to other accounts on the server, each within its own rights (age limit, remote access).
- **Copy** (if allowed): from the title's page, to one of your libraries. For a series: the whole series, a season, or a single episode. Copies can be followed in **Downloads** and on the links page.
- **Keep on the phone** a received title: only if copying it is allowed. It is then kept as is.

## When it does not work

The link's card says which way your server reached the other one last time, and since when it has stopped responding.

| Message | What to do |
|---|---|
| The other server does not respond | It is switched off, or its address has changed. If it cannot be reached from outside, swap: invite it, and have it accept. |
| Reachable only at home | Same thing: swap the roles. If your server cannot be reached either, turn on **Meeting point protoflix.club** on both sides, or go through a shared VPN. |
| No address answers, meeting point off | Turn on **Meeting point protoflix.club** on this server and on the other, then try again. |
| Found through protoflix.club, but no connection | Both routers change ports for every destination: go through a shared VPN. |
| The clocks differ by more than 5 minutes | Set the server that is behind to the right time (NTP). |
| Outside your network, HTTPS is required | Give an `https://` address (a proxy with a certificate), or go through a VPN. |
| This code has expired, has been withdrawn or has already been used | Ask for a new code. |
| Simultaneous playbacks and copies reached | Wait for a playback or a copy to end, or ask for a higher limit. |
| Not enough space for the copy | Free up space on the library's disk (2 GB must remain free). |
| The other server no longer knows this link | It has undone it: a new invitation is needed. |

## Large libraries

The shared catalogue is sent in pages, and a re-read writes only what has changed. For 10,000 films and 3,000 episodes, the first read takes about 12 seconds on a desktop PC, and the following ones less than a second. The figures and their conditions are in `docs/design/federation/README.md`.

## Changing the server's key

The installation key (`push-install.key`, in the data folder) is the server's identity: linked servers, the TV and the phone pin it. To change it as a precaution, for example after a copy of the data folder went around:

1. stop the server;
2. run `protoflix key rotate` (under Docker: `docker compose stop server`, then `docker compose run --rm server key rotate`);
3. start it again.

The old key signs the new one. Linked servers that are up to date follow it within a minute of the restart, and an up-to-date TV and phone follow it at their next connection, without signing out. The notification relay follows too. Invitations not used yet are withdrawn: make new ones. The old key is kept in `push-install.key.retired-<date>` (unless `-forget-old`): delete it once everything works.

If the key was stolen, a rotation is not enough, since the thief can sign a false succession too. Then a new installation is needed, with links and devices redone by hand (ADR 0066).
