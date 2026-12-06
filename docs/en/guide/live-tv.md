<!-- translated from docs/guide/live-tv.md sha256:66c7e1126a88928247d72d926d1c69850edd0561f76818dab04cfce07f59088f -->

# Setting up live TV

This guide is for the administrator: connecting a channel source (a Freebox over multiposte, IPTV playlists in M3U format), setting up the programme guide, and opening live TV to accounts. ProtoFlix restreams these channels to your accounts, at home or away. What the person in front of the screen then sees is covered in [During playback](watching.md#la-tv-en-direct).

## What you need

- An administrator account.
- The media engine (FFmpeg) installed on the server. Without it, channels and the guide show up, but none can be watched. See [Setting up the server](server-settings.md).
- For the Freebox: the server connected to the box's network. Multiposte channels can only be reached from that network.
- For IPTV: the address of an M3U playlist you are entitled to use.

## Turning the modules on

Live TV relies on two built-in modules, listed under **Live TV** on the modules page. Both are marked **Experimental**.

- **Freebox TV**: the Freebox's multiposte channels and their guide.
- **IPTV playlists**: M3U playlists and their XMLTV guides.

Account menu, **Server admin**, **Modules**, **Installed** tab. Choose the module: its page offers **Turn on and pair the Freebox** or **Turn on and add a playlist**. Turn on one, the other, or both. See also [Installing and managing modules](modules.md).

## Pairing a Freebox

1. Turn on **Freebox TV**. The **Freebox** block says which box it found on the network.
2. Select **Pair with the Freebox**. The block changes to "Waiting for approval on the Freebox".
3. On the screen of the **Freebox Server**, approve ProtoFlix's request with the right arrow (✓). It expires after a few minutes.
4. The block shows **Paired**, the model and the number of imported channels.

If the request was refused on the box, the block says "Access denied on the Freebox" and offers **Ask for access again**. If the Freebox refuses all new applications, allow them in Freebox OS, **Settings**, **Access management**, then try again. "No Freebox on the server's network" means the server cannot see the box: check that it is really connected behind it.

![The Freebox TV module, paired, with its settings](../../captures/tv-freebox-associee.webp "A Freebox paired with the server")

## Freebox settings

Once the box is paired, its block offers:

- **Imported channels**: **All**, or only **TNT** (the French free-to-air channels). Some channels are missing from multiposte because of broadcast rights: Free does not share TF1, M6 and their channels, and the live TV page says so.
- **Program guide**: import the guide for these channels (see below).
- **Box recordings**: show programmes recorded on the Freebox in ProtoFlix. On the phone, they appear under **Recordings** in live TV.
- **Refresh channels**: read the channel list and the guide again right away. Otherwise, channels are read again once a day.
- **Unpair**: forget the box. Then also remove ProtoFlix in Freebox OS, **Settings**, **Access management**.

If a channel shows no picture, the message may mention the firewall: the server machine must let in the UDP stream the box sends to FFmpeg.

## Adding an IPTV playlist

1. Turn on **IPTV playlists**.
2. Under **IPTV playlists (M3U)**, give the playlist a **Name** and its address (`https://…/playlist.m3u`).
3. If the playlist or its streams are at home, tick **The playlist or its streams are on my local network**. Otherwise, the local network stays closed to this playlist.
4. Select **Add playlist**.

The server reads the playlist before saving it: a wrong address, or a playlist without a single readable channel, is refused at once. Each playlist then shows its number of channels, "guide" or "no guide", and buttons to refresh it, delete it or turn it off without losing it.

Only add playlists you are entitled to use.

![The IPTV playlists module with one playlist added](../../captures/tv-listes-iptv.webp "Adding an M3U playlist")

## The programme guide

The guide comes from an XMLTV file, compressed or not.

- **Freebox**: at the first pairing, the server picks the free guide from xmltvfr.fr, which covers the French channels. The **Program guide** switch turns it on or off.
- **IPTV playlists**: if the M3U playlist's header names a guide (`url-tvg` or `x-tvg-url`), the server uses it. Otherwise the playlist stays at "no guide".

The guide is read again twice a day.

## Channels watched at the same time

A Freebox line only gives a small number of multiposte channels at once. ProtoFlix counts 2 by default, and the Freebox block reminds you of it. When they are all taken, the next person is asked to try again when one is freed.

IPTV playlists have no limit by default in ProtoFlix: only your provider's limit applies.

## Opening live TV to accounts

In **Server admin**, **Users** page, choose an account: the **Live TV** switch opens or closes the channels to it.

- It is on for an adult, off for a child. Channels carry no age rating: the age limit does not apply to them.
- An account without **Allow remote access** can only watch live TV from the home network.

Rights are described in [Household accounts](users.md).

![An account's rights with the Live TV switch](../../captures/tv-droits-compte.webp "Opening live TV to an account")

## Themes

You have nothing to sort: channels arrange themselves into **Themes**. Freebox channels follow Free's numbering (**TNT**, **General**, **News**, **Sport**, **Kids**, **Regional**…). Channels from IPTV playlists go under **IPTV lists**.

## Without a channel source

- Module off: the live TV page shows "Module turned off by the administrator."
- Module on but no channel imported: "No channels yet: they will show here as soon as the server has imported some."
- In the ProtoFlix demo, with no server connected, the page shows demo channels. **Watch** then answers "Demo channels" and suggests pairing a Freebox.

## Going further

- [During playback](watching.md#la-tv-en-direct): live TV from the viewer's side.
- [Installing and managing modules](modules.md).
