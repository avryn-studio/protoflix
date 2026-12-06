<!-- translated from docs/guide/watching.md sha256:8f8a6bd082f824374d5903740613f0eca5e608f7f2ebb565f7b7ea1dea768a4e -->

# During playback

This guide follows an evening with ProtoFlix in the browser: finding a title, starting or resuming it, choosing the language and subtitles, setting the quality, and understanding why a file plays as it is or gets converted. It ends with My list, history and live TV. The TV and phone apps follow the same rules; their screens are covered in [Watching on the TV, the phone and the browser](screens.md).

## Finding a title

- In the left bar, **Search (shortcut /)** opens a quick search: type, and titles show as you go. **All results for** opens the **Search** page.
- The **Search** page searches by title, original title, genre or a person's name. Accents and capitals don't matter. The **Type** filter separates **Movies**, **Series** and **Home videos**; people found are listed under **People**.
- Before you type anything, the page offers **Browse by genre** and **Recently added**.

![The Search page with results and the Type filter](../../captures/lecture-recherche.webp "Searching for a film, a series or a person · films © Blender Foundation")

## Starting and resuming

ProtoFlix remembers where you stopped, on every device signed in to your account.

- On the home page, the **Continue watching** row shows what you have started, with the time left. For a series, it can offer the **Next episode**.
- On a title's page, **Resume** starts from your position, **Start from the beginning** from the start. A title never started shows **Play**.
- Under these buttons, the **On this browser** line already tells how the title will play: **Original, played as is**, **Original, not re-encoded**, **Original picture, converted sound** or **Converted for this browser**.

For series:

- **Skip intro** appears when the server has found the opening credits. With **Skip intros** on in **Account and preferences**, they are skipped by themselves.
- At the end, the **Next episode** starts after a countdown, if **Autoplay next episode** is on. **Watch credits** stops it.
- The player's **Episodes** button opens the list of seasons without leaving playback.

![The Continue watching row on the home page](../../captures/lecture-reprendre.webp "Picking up where you stopped · films © Blender Foundation")

## The player's controls

The buttons at the bottom: play and pause, **Back 10 seconds**, **Forward 10 seconds**, volume, **Next episode**, **Episodes**, **Audio & subtitles**, **Quality & speed**, **Playback info** and **Full screen**. The timeline shows a picture of the video when you hover over it, and the end time is displayed ("Ends at …").

With the keyboard:

| Key | Effect |
|---|---|
| Space or K | Play / pause |
| ← or J, → or L | Back or forward 10 s |
| ↑ ↓ | Volume |
| M | Mute |
| F | Full screen |
| C | French subtitles on / off |
| N | Next episode |
| I | Playback info |
| ? | The list of these shortcuts |
| Esc | Close the panel |

## Audio and subtitles

1. During playback, open **Audio & subtitles**.
2. Choose the track under **Audio**, and the subtitles under **Subtitles** (or **Off**).
3. To keep this choice for the next titles, tap **Always use this language** under the list. The player answers "Kept for next time".

In the same panel, **Subtitle style** sets the **Size** and the **Background behind text**. It is "Remembered for all your titles".

Good to know:

- If the browser cannot decode the chosen audio track, the server converts it, and the panel says so ("This audio track is converted for this browser").
- Some subtitles cannot be displayed by the browser. The server then burns them into the picture, which means re-encoding the video: the player warns you first ("the video will be re-encoded to show them").

The languages chosen when playback starts are set once and for all in **Account and preferences**, section **Playback**:

- **Audio languages**: in order, the first one the file has is chosen. Empty list: original version.
- **Subtitles**: **None**, **Forced** (only the parts in another language), **Always**, or **Deaf and hard of hearing**, then the order of the **Subtitle languages**.
- **Clearer dialogue**: when the server folds 5.1 or 7.1 sound down to stereo, dialogue comes out louder than the rest.

![The Audio & subtitles panel open during playback](../../captures/lecture-audio-sous-titres.webp "Choosing the language and subtitles · Sintel © Blender Foundation")

## Quality and speed

Open **Quality & speed**:

- **Automatic** (the default): the file as it is when the device can play it, otherwise the best conversion. If the connection weakens, the quality drops during playback, then goes back up when it recovers; the player announces it ("Slower connection: quality lowered to …").
- **Original**: never reduced, converted only if the browser can't play it.
- **1080p**, **720p**, **480p**: the server re-encodes to that size. Useful on a slow connection.
- **Speed**: ×0.75, **Normal**, ×1.25 or ×1.5.

When the server converts, the panel also shows the encoder used.

## Played as is, remuxed or converted

At the top of the player, a pill says what the server does with the file: **Original**, **Converted sound** or **Converted**. Tap it (or press I) to open the **Playback** tab, with the **Playback plan**:

- **Direct play**: the file suits this browser as it is, it plays without any change.
- **Remux**: the browser can't read the container (often MKV). The tracks are put into a compatible stream, without re-encoding the picture or the sound.
- **Audio transcode**: the picture is kept, only the sound is converted.
- **Transcode**: the video is re-encoded.

For video and audio, the plan shows the source, then **Kept** or **Converted** with the format sent. Below, the reasons in plain words, for example: "HDR is converted to SDR (tone mapping) during re-encoding" or "Quality lowered at your request". Last, the **Bitrate** and the **Encoder**.

If the server is not converting fast enough, the player says so: "The server is not converting fast enough: playback waits for it to catch up". Choosing a lower quality helps.

The full rules are in [the playback decision](../media/playback-decision.md), and what each device plays as it is in [the compatibility matrix](../media/compatibility-matrix.md).

![The Playback tab with the playback plan of an HDR film being transcoded](../../captures/lecture-plan.webp "Why this file plays this way · Tears of Steel © Blender Foundation")

## My list

- Add a film or a series with the **+** button (**Add to my list**), on the home page or on the title's page. The same button then serves to **Remove from my list**.
- The **My list** page opens from the account menu. It filters by **Type** (**Movies**, **Series**) and sorts by **Recently added** or **Title**.
- The list follows you on all your devices.

## History

The **History** page, in the account menu, lists the films and episodes watched to the end, dated and grouped by day (**Today**, **Yesterday**, **This week**, **Earlier**). Each line offers **Resume** or **Watch again**.

- **Remove from history** removes one line.
- **Clear history** removes everything, after confirmation. These titles lose their position and their "watched" mark, and also leave the administrator's view. A title started but not finished keeps its place in the resume row.

## Live TV

If the administrator has connected a source of channels (a Freebox over multiposte, or IPTV lists) and opened it to you, the **Live TV** entry appears in the left bar. Otherwise, the page says "Live TV isn't open to this account: ask the administrator".

1. The page shows the selected channel, **Live**, with its programme and what comes next. **Watch** starts it.
2. To find a channel: the **Themes** (**TNT**, **News**, **Sport**, **Kids**…), or **Search for a channel** by name or number. The ↑ ↓ keys change channel.
3. Below, **On now** and the **TV guide**.

In the live player, **Choose a channel** opens the list without leaving the picture. When the picture lags behind live (after a pause, for example), the player shows **Delayed**; **Back to live** catches up. The number of channels watched at once is limited: two by default with a Freebox (see [Setting up live TV](live-tv.md)).

![The Live TV page with the selected channel and the TV guide](../../captures/lecture-tv-direct.webp "Live TV")

## Going further

- [Watching on the TV, the phone and the browser](screens.md): signing in a TV or a phone, controlling the TV, keeping a film offline.
- [The playback decision](../media/playback-decision.md) and [the compatibility matrix](../media/compatibility-matrix.md).
