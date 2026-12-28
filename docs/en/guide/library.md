<!-- translated from docs/guide/library.md sha256:822de6352ee111219b659c12a35d2f5c7e0da35231dc8f47d397c8813d60d3f3 -->

# Adding your films and series

A library is one or more folders that ProtoFlix reads to fill its catalogue: films, series, music or family videos. ProtoFlix reads your files and never changes, moves or renames them. This guide says how to create a library, how new files arrive in it, and how to fix a title that was recognised wrongly. To name your files well, see [naming your files](../media/naming.md).

## What you need

- An administrator account.
- Files on a disk the server can read: internal disk, USB disk, or a network share mounted on the machine.
- The account the server runs under must be allowed to read these folders.

Every page in this guide is in the server admin: account menu, **Server admin**, then **Libraries**, **To identify** or **Jobs** in the left-hand menu.

## Creating a library

1. Open **Libraries**, then **Add a library**. On a new server, the page offers the four kinds straight away: pick one, then **Choose the folder**.
2. Choose what the library will hold: **Movies**, **Series**, **Music** or **Personal videos**.
3. Find the folder. The **Browse** tab shows the server's disks, then their folders: open the disk, then the folder that holds your files. The **Type** tab lets you type a path, for instance for a network share or a mount point.
4. When the folder is right, ProtoFlix says it "is readable", with the kind of disk and the number of items in it. Click **Choose this folder**.
5. Give a name in **Name shown in ProtoFlix** (by default, the name of the kind), then **Create library**.

![The folder step of the wizard, with the browser of the server's disks](../../captures/bibliotheques-dossier.webp "Choosing a library's folder")

A full scan starts right away. The library's card shows its progress, then the number of items, files and the size.

The path is the one the server sees. **Under Docker**, it is the path inside the container (for example `/media/films`), after declaring your folders in `compose.yaml`: see the [installation guide](../operations/deployment.md).

## Kinds of library

- **Movies**: one film per file or per folder, with details, posters and trailers.
- **Series**: sorted by show and season. Watched episodes are tracked, and playback picks up where you left off.
- **Music**: albums and artists, from your files' tags.
- **Personal videos**: memories, recordings, family videos. No details are looked up online.

The kind decides how files are read and sorted: put films and series in separate libraries. The naming rules for each kind are in [naming your files](../media/naming.md).

## How new files arrive

Usually you have nothing to do.

- **On a local disk, on Linux or Windows**, the server watches the folders. A file added, moved or deleted triggers a scan shortly after.
- **On a network share, or on macOS**, there is no watching. The server goes over every library once a day (the "Full reconciliation"), and you can start a scan whenever you like.
- **A file still being copied** does not come in straight away: a file modified less than 2 minutes ago waits. The card then shows "next run at" a time, and a new scan runs on its own.

After the scan come the **File analysis** (tracks, HDR, chapters), then the lookup of details if a metadata source is turned on.

## Scanning by hand

On the library's card:

- **Scan** only looks at what changed. It is the right choice after copying files onto a network share.
- **Full scan** reads every file again and marks as missing the ones it can no longer find. It asks for confirmation: **Run the full scan**.

A file that cannot be found is marked "missing": it leaves the catalogue, but is only deleted after two full scans and 72 hours. If it comes back before then, it gets its history back.

![A library's card, with its sources and the Scan, Full scan and Manage buttons](../../captures/bibliotheques-carte.webp "A library's card")

## Following a scan in Jobs

The **Jobs** page shows everything the server does in the background: scans, analysis, lookups of details.

- The steps of one pass over a library are grouped on one row ("Pass over “Movies”"). Open it to see each step.
- The filters **Recent**, **Active**, **Needs attention** and **Done** sort the list. **Needs attention** gathers the failures.
- **Show details** gives the attempts and the last error. A transient error is retried on its own; a permanent error will not change until its cause is fixed. **Retry** puts the job back in the queue, **Set aside** removes it from the list.
- Jobs the server starts on its own, such as the daily reconciliation, are hidden by default: tick **Automatic jobs** to see them.

![The Jobs page during a library scan](../../captures/bibliotheques-taches.webp "A scan followed in Jobs")

## Metadata sources

Without a metadata source, ProtoFlix already identifies your titles offline, from file names, folders and NFO files. Sources add what your files do not say: overviews, genres, posters, covers. TMDB is built in; MusicBrainz is turned on at the bottom of the **Libraries** page, in the **Metadata sources** section.

- **TMDB (movies and series)** is built into ProtoFlix: nothing to set, no key to give. Details are in the server's language. NFO files still come first. A trailer is loaded from YouTube only once the viewer has accepted it. Its panel shows in the section only when it is off, or in trouble. Only a version built from the sources, which has no key, asks for yours.
- MusicBrainz is free and needs no key. It fills in albums whose files do not say everything (a cover, a year), one album per second at most.

What leaves the server: only information about works (title, year, identifiers), never about accounts or what they watch. Music in "My library" is never sent to MusicBrainz. The server contacts `api.themoviedb.org` and `image.tmdb.org` for TMDB, `musicbrainz.org` and `coverartarchive.org` for MusicBrainz. Images are cached on the server. TMDB's details and images are asked again every five months; what you corrected does not change.

**Forget the settings…** erases a source's settings (turn it off first). Details and images already fetched stay.

![The Metadata sources section with MusicBrainz](../../captures/bibliotheques-sources-metadonnees.webp "Metadata sources")

## Fixing a title recognised wrongly

When TMDB hesitates (below the confidence threshold) or finds nothing, the server applies nothing without you: the title waits in **To identify**. The left-hand menu and the library's card say how many are left.

1. Open **To identify**. Each title shows what ProtoFlix read from the file, and the **Possible records** with their confidence.
2. If the right record is there, click **Choose**.
3. Otherwise, type another title in the search field, then **Search**. Try the original title, or leave out the year.
4. If you know the exact record, paste its `themoviedb.org` link into the same field: the button becomes **Match TMDB** followed by the number.
5. **Leave as it is** keeps the current name and takes the title out of the queue.

![The To identify page with a title and its possible records](../../captures/bibliotheques-identifier.webp "Choosing the right record")

For a title already identified with a wrong value (title, year, genres, overview, minimum age), open its page, then the **Fix details** button. Each value you change is locked: it overrides NFO files and TMDB, and no scan rewrites it. **Go back to automatic** hands it back to the files or the provider.

## Managing a library

**Manage**, on the card, opens the settings:

- **Rename** the library.
- **Add a folder…**: a library can bring together several folders, on several disks. Removing a folder takes its titles out of the catalogue without deleting anything from the disk.
- **Open to downloads**: accounts allowed to download can add files to it.
- **Seek-bar images**: the picture of the scene under the pointer on the seek bar. To make them, the server reads each file in full, in the background: on a large library or a small server this can take hours.
- **Remove library…** removes it from ProtoFlix. No file on the disk is touched.

## When a scan stops

| Message | What to do |
|---|---|
| Source offline | The disk or share is not answering. Its titles stay in the catalogue, marked unavailable, and nothing is deleted. Plug the disk back in or mount it again. |
| Scan stopped to protect the library (the folder no longer lists any files) | The disk is probably not mounted: nothing was changed. If you really emptied it, **Force the scan…**. |
| Scan stopped to protect the library (more than half of the files disappeared) | Check the disk or share. If the files really were removed, **Force the scan…**. |
| The server's account can't read this folder | Give the server's account read access to the folder, then **Scan**. |
| A title is missing after the scan | Check the name of the file and its folder with [naming your files](../media/naming.md), then **Scan**. |
