<!-- translated from docs/guide/server-settings.md sha256:bc5b4986b3aa0eca678ca4ed4f7e100b4fdc03e062bb9c5fa5964fea58d0fda6 -->

# Setting up the server

The admin **Server** page gathers what the server knows about its machine and the settings that apply to everyone: its name, its updates, what video conversions do, its default language. It also leads to the library guardian and to recent errors. Nothing is shown there that the server has not measured. This guide goes through each setting: what it does, and when to change it.

## Opening the page

Account menu, **Server admin**, then **Server**. You need an administrator account. If you came in with the quick code, ProtoFlix first asks for your password (**Open server admin**).

Each setting is saved as soon as you change it, except the name, which has its own **Save** button.

![The Server page, with the name, the machine's status and updates](../../captures/reglages-page-serveur.webp "The top of the Server page")

## Server name

This is the name your devices, the sign-in screen, invitations and linked servers see. Change it when you have several servers, or so your family and friends recognise yours ("Home films"). 60 characters at most.

## What the machine can do

Under the name, the page shows the ProtoFlix version, how long the server has been running, the system and the processor. Then, under **Playback and conversion**:

- **Media engine** (FFmpeg). **Missing**: only files that play as they are can be played. Set its path with `PROTOFLIX_FFMPEG_PATH`.
- **Video conversion**: hardware when a graphics chip passed its test at start-up, software otherwise. A chip is only used once its full chain has been tested on this machine.
- **Database**: built into the server.

These cards are not settings: they say what works. **Server storage** then shows its own folders and the free space on each disk. Only the first, the data folder, needs backing up: see [Backup, restore, upgrade](../operations/backup-restore-upgrade.md).

## Decoding on the processor when the card is full

This setting only appears if the graphics card allows it. Once the card is busy with all the conversions it can hold, the next ones are decoded by the processor and still encoded by the card. You gain simultaneous playbacks, at the cost of the processor. It is off by default: turn it on if playbacks wait while the server's processor is lightly loaded.

## Updates

The server and its web interface update together. Every release is signed by the project and checked before it is installed.

- When a version is available: read **What changes**, then **Install**. The server restarts, and playback pauses for a moment. If the new version does not start, the old one comes back on its own, with its database.
- If playbacks are running, the installation waits for them to end. **Install without waiting** stops them, after confirmation.
- **Check now** asks straight away whether a new version exists.

**Settings** opens the choices. Their labels come from the server and are shown in French for now:

1. **Installation**: **Me prévenir, j'installe en un clic** (tell me, I install in one click; the default), or **Automatique** (automatic). When automatic, the update happens at night, when nobody is watching. A major version, or a version that has already failed, always waits for your click.
2. **Début des heures d'installation** and **Fin des heures d'installation** (start and end of the installation hours): local time, 3:00 to 6:00 by default. Choose hours when nobody watches.
3. **Source**: the address releases come from. Do not change it without a reason: a source that does not have the project's key cannot get anything installed.

**Turn updates off** stops the server from contacting anyone to find out whether a new version exists. This setting also applies to modules: see [Installing and managing modules](modules.md).

If the page shows **Updates handled outside ProtoFlix**, the server cannot replace its own files (a Docker image without its update agent, or started by hand): update it the way you installed it. The details, and the backup to make first, are in [Backup, restore, upgrade](../operations/backup-restore-upgrade.md).

![The Updates block, with a version available and the settings open](../../captures/reglages-mises-a-jour.webp "An available update and its settings")

## Playback first

On by default. While someone is watching, downloads, uploads and heavy tasks (previews, intros and credits, analysis) make room for them:

- **Away from home**: they slow down as soon as playback starts, then gradually take back everything the film does not use.
- **At home**: they only slow down if playback suffers.

Nothing stops or fails. After playback, or after a minute of pause, everything returns to full speed. Meanwhile, the **Downloads** page shows "Slowed down: someone is watching". A film watched while it downloads is never slowed down.

Only turn this off if your downloads matter more than playback.

## When conversion can't keep up

If the machine converts slower than playback, the video keeps stopping to load. Two choices:

- **Always the best quality** (the default): the planned resolution is kept, even if playback has to wait.
- **Never pause**: if the machine can't keep up, the resolution drops (720p, then 540p) for the rest of the playback. Playback that keeps up is never touched.

Choose **Never pause** if converted playbacks often stop to load, for example on a small machine.

## Transcoding on several cards

This section says which card does each conversion, when the server has several (Nvidia card, VA-API card, Pixel chip, processor).

- **A single card** or **All cards**. With a single card, only the first one is used; the others are shown for information.
- **Chains found**: each card tried at start-up, with its load, its running conversions, its memory and **What it does**. **Use it** sets it aside or takes it back. **Most conversions** limits the number of conversions at once (from 1 to 64); empty, it is the room measured by the server.
- **Preference order, for the same picture**: the arrows change the order. **Back to the default order** cancels it.
- **When a card is full**: **Keep room for what only one card does**, and **The processor alone when the cards are full, if it keeps up**.

A change applies from the next conversion. Running ones finish on their chain. As long as nothing is saved, the section says so and applies the default settings.

![The Transcoding on several cards section, with two chains](../../captures/reglages-conversions-cartes.webp "The cards found and their order")

## Default language

Used on the sign-in screen and for new accounts. Each account then keeps its own: changing it here does not touch existing accounts.

## Library guardian

The link at the bottom of **Server storage** opens the **Library guardian**. It reads every file again to see whether it changed for no reason, watches the disks, and tells what a failure would cost.

- **Alerts**: from the most serious to the least, each with what to do. **Seen** removes it from the list; its cause is still followed. For a file changed on purpose, **Accept this content** makes it the new reference.
- **Checksums**: how far the reading of files has got. It never runs during playback or a conversion. **Run a pass** reads the files due straight away.
- **Disks**: each disk, its space, its SMART status when it is read, and **If this disk died**: the works that would be lost.

## Recent errors

The second link opens **Recent errors**: the log's warnings and errors since start-up, grouped by kind, without a terminal.

- **Find a reference**: paste the reference an error showed someone, to see the lines of that request.
- **Log detail**: **Detailed for 1 h** when you are looking for the cause of a problem. The log goes back to **Normal** on its own after an hour.
- **Clear the list** starts from zero.

More diagnostics, on the machine side, in the [observability guide](../operations/observability.md).

![The Recent errors page, with one warning](../../captures/reglages-erreurs-recentes.webp "Recent errors, grouped by kind")

## Error reports

When an important error happens, a window opens for administrators: **ProtoFlix ran into an error**. It offers to copy its report for the ProtoFlix team, or to send it if sending is on. The report holds no file name, title, e-mail or IP address, nor any id, and you can read it first (**See what will be copied**). You can also answer **Later**, **Don’t send** or **Don’t ask again**.

The setting is at the bottom of **Recent errors**, section **Error reports for the ProtoFlix team**:

1. **Sending off** or **Sending on**. Off, nothing leaves: reports can only be copied. On, the **Send the report** button sends them, always after you have seen them.
2. **When an important error happens**: **Ask**, **Never ask**, or, once sending is on, **Send automatically** (at most once an hour).

If the server is set to send nothing (`PROTOFLIX_ERROR_REPORTS_URL=off`), only copying remains.

## Overview

The first admin page, **Overview**, sums up the server's state: what is **Playing now**, what **Needs attention** (a source offline, a failed job, a module to set up or in error, titles to identify), storage and libraries. **Scan all libraries** reads them again. The settings themselves are on the other admin pages.
