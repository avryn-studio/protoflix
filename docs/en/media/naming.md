<!-- translated from docs/media/naming.md sha256:9a9f81d6b3991b0cd13c2136e80b941f1024f2d06d4e852227c9b9396a607220 -->

# File naming and local identification

> Implemented in batch 2d: `internal/catalog/naming` (names and folders), `internal/catalog/nfo` (NFO files) and `internal/catalog` (job `catalog.identify`).

ProtoFlix first identifies a work **without the network**, from file names, folders and the NFO files placed next to them. External providers (ADR 0016) will only come afterwards, to complete or correct.

## 1. When identification takes place

After each completed scan, one `catalog.identify` job per source processes the **new** files (`identify_state = pending`):

- **`linked`**: the file is attached to a version of an edition of a work;
- **`extra`**: trailer, sample or bonus. The file stays out of the catalogue (local trailers will be attached later, `data-model.md`);
- **`unrecognized`**: nothing usable, for example an episode without a number. Music has its own rules, tags first and then the path `Artiste/Album (année)/CD2/01 - Titre.flac` (ADR 0025).

A file that is already attached is never re-attached automatically. It keeps its work when it is moved, renamed or when its content changes. Correcting an attachment will be a matter for the administration (manual correction, to come).

## 2. Films

| Example | Result |
|---|---|
| `Dune (2021)/Dune (2021) - 2160p.mkv` | Dune, 2021 |
| `Dune.Part.Two.2024.MULTi.2160p.WEB-DL.x265-GRP.mkv` | Dune Part Two, 2024 |
| `1917 (2019).mkv` | 1917, 2019 |
| `Blade Runner (1982) {edition-Final Cut}.mkv` | Blade Runner, 1982, edition "Final Cut" |
| `Aliens.1986.Directors.Cut.1080p.mkv` | Aliens, 1986, edition "Director's Cut" |
| `Amélie (2001)/movie.mkv` | Amélie, 2001 (the folder takes precedence over a generic name) |

Rules:

- In a "release"-style name, dots and underscores separate words. The title stops at the first technical marker: resolution, source, codec, language, group.
- The year kept is the **last** year preceded by a title (`2001 A Space Odyssey 1968` gives 1968).
- A folder of the form "Title (Year)" takes precedence, unless the file gives a different year.
- Recognised editions: `{edition-…}` (Plex convention), Director's Cut, Extended and Version longue, Ultimate, Final Cut, Theatrical and Version cinéma, Special Edition, Unrated.
- **Grouping**: same normalised title (case, accents and punctuation ignored) and same year in the library. A TMDB, IMDb or TVDB identifier from an NFO takes precedence over the title.
- **Versions and copies**: each file is a version of its edition. A file identical (same size and same quick fingerprint) to a file already present in the edition becomes a **copy** of it: same version, for redundancy.

## 3. Series

| Example | Result |
|---|---|
| `The Expanse (2015)/Season 02/The Expanse - S02E03 - Static.mkv` | The Expanse (2015) › Saison 2 › episode 3 "Static" |
| `Kaamelott/Livre 1/Kaamelott.1x03.mkv` | Kaamelott › Saison 1 › episode 3 |
| `Friends/S01/Friends.S01E01E02.mkv` | Friends › Saison 1 › episode 1 (double file) |
| `Doctor Who (2005)/Specials/Doctor.Who.S00E01.mkv` | Doctor Who › Épisodes spéciaux › episode 1 |

Rules:

- The numbers come from the file name: `S01E02`, `s1e2`, `1x02`. A file without a number is `unrecognized`.
- The **series folder** is the one above the season folder (`Season`, `Saison`, `Livre`, `S01`, `Specials`…). Otherwise, it is the folder that carries the name of the file's prefix, and failing that the file's own folder.
- Seasons and episodes without a title are called "Saison N" and "Épisode N".

**Current limits**:

- a multi-episode file is attached only to the first episode;
- dated episodes (daily shows) are not recognised;
- "The Office" and "The Office (2005)" make two series if the folders differ.

## 4. Home videos

One work per file, named after the file: `Vacances_Bretagne.mp4` gives "Vacances Bretagne". No external lookup.

## 5. NFO files

The files read are `<file name>.nfo`, then `movie.nfo` for a film, `tvshow.nfo` in the series folder, and `<file name>.nfo` for an episode. The format is that of Kodi, Jellyfin, Emby, tinyMediaManager, Radarr and Sonarr.

What is kept from them:

- the title, the original title and the sort title;
- the year (or `premiered`, `aired`) and the synopsis;
- the rating and the genres;
- the identifiers `uniqueid`, `tmdbid`, `imdbid` and `tvdbid`.

An NFO that contains only an IMDb or TMDB link gives the identifier.

**Security**: an NFO is hostile input.

- It is read through the source's confined root, like the videos.
- Its size is limited to 1 MiB, and external XML entities are not resolved.
- Values are cleaned (control characters, invalid UTF-8) and truncated.

## 5 bis. Images beside the files

Posters, backgrounds, logos and thumbnails stored beside the videos are used, under the Kodi, Jellyfin and Plex names (`.jpg`, `.jpeg`, `.png` or `.webp`, case ignored).

| For | Names read, in order |
|---|---|
| Film poster | `<file name>-poster`, `<file name>`, then `poster`, `folder`, `cover`, `movie` |
| Film background | `<file name>-fanart`, `-backdrop`, `-background`, then `fanart`, `backdrop`, `background`, `art` |
| Film logo | `<file name>-clearlogo`, `-logo`, then `clearlogo`, `logo` |
| Series (in its folder) | `poster`, `folder`, `cover`, `show`; `fanart`, `backdrop`, `background`, `art`; `clearlogo`, `logo` |
| Season | `season01-poster` (or `season-specials-poster`) in the series folder, else `poster`, `folder`, `cover` in the season folder |
| Episode | `<file name>-thumb`, then `<file name>` |

- A folder name (`poster.jpg`) counts only in a folder that holds a single work; a name tied to the file always counts.
- The library's image comes before the provider's, unless an administrator chose the provider's.
- Images are read again after every scan: a replaced image gets a new address, a removed one disappears.
- It is read through the source's confined root, limited to 16 MiB, and its type comes from its bytes. It is copied once into the image cache, then served as it is, whatever width is asked for.

## 6. Metadata and arbitration

Each field is stored with its source (`metadata_values`). For each field, the value displayed is:

1. the locked value, if there is one;
2. otherwise the one from the most reliable source: manual, then NFO, then provider, then file name;
3. at equal reliability, the most recent.

`match_state` is:

- `unmatched` when everything comes from the file name;
- `auto` as soon as an NFO or an identifier is present;
- `manual` for an administrator's correction. A manual correction is never overwritten.

## 7. Age ratings

Certifications from NFO files are mapped to the levels 0 (all audiences), 10, 12, 16 and 18:

| Certification | Level |
|---|---|
| FR Tous publics, U, G, TV-Y, TV-G | 0 |
| FR -10, PG, TV-PG, FSK 6 | 10 |
| FR -12, PG-13, FSK 12 | 12 |
| FR -16, R, TV-14, FSK 16 | 16 |
| FR -18, NC-17, TV-MA, FSK 18 | 18 |

Between two levels, the age is rounded up, except PG-13, which is mapped to -12, as French distributors do. A work with no known rating is **hidden** under an age limit (`authn-authz.md` §2). A series' rating applies to its seasons and episodes.

## 8. Subtitle files

A `.srt`, `.ass`, `.ssa` or `.vtt` file is a track of the film whose name it carries, case-insensitively, in the same folder or in a `Subs`, `Subtitles`, `Sous-titres` or `ST` subfolder.

| Example for `Film.mkv` | Result |
|---|---|
| `Film.srt` | No language |
| `Film.fr.srt`, `Film.fra.srt`, `Film.VFF.srt`, `Film.french.srt` | French |
| `Film.fr-CA.srt` | French |
| `Film.en.forced.srt` | English, forced |
| `Film.en.sdh.vtt` (or `.hi`, `.cc`) | English, for the hard of hearing |
| `Film.fr.commentaire.srt` | French, labelled "commentaire" |
| `Film 2.srt`, `French.srt` | Ignored: the name must be the film's, followed by a dot |

Rules:

- **Seen without a scan**: the folder is read when a title page is opened or playback starts. Nothing is stored in the database. A session that is already open keeps the list from its start.
- **Shared folder**: `Film.2.srt` goes to `Film.2.mkv` if that file exists, not to `Film.mkv`.
- **Limits**: 16 MiB per file, 32 files per film. Symbolic links never leave the source.
- **Playback**: conversion to WebVTT in the server, without FFmpeg. UTF-8, UTF-16 with a byte order mark, otherwise Windows-1252. ASS position and style are lost (`subtitle_style_lost`).
- **Title page**: if the share is slow, the title page is shown without these tracks after 1 s; playback looks again.

## French download names

Cases covered by `naming/corpus_test.go`, taken from real libraries:

- **Tags**: FRENCH, TRUEFRENCH, SUBFRENCH, VFF, VFQ, VF2, VOSTFR, HDLight, 4KLight and others. Some words are also title words (`french`, `web`, `final`, `internal`…): they only cut the name at the end of the name or before another tag. *The French Connection* stays whole, *Intouchables.FRENCH* becomes *Intouchables*.
- **Site watermarks**: `www.Torrent9.ph - Titre`, `Wawacity.press_Titre`, and `-Wawacity.quelquechose` at the end of the name.
- **Names encoded like a web address**: `Madame+Web+%282024%29`.
- **Seasons**: `Partie N`, `Part N`, `Livre N`, `Épisodes spéciaux`, `Hors saison`. Full-season folders (`The.Mandalorian.S01.MULTi…`) give the name of the series.
- **Without a season, only in a series folder**: `Kaamelott - Episode 7`, `Chernobyl.Part.1`, `One Piece - 1071` (season from the folder, otherwise 1).

Choice of the TMDB page: without a clear decision, the administrator decides. A candidate goes through without them if it is far ahead, if it is the only one to carry exactly that name, or if it is at least twice as well known as its namesake.
