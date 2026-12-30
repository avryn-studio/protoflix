# Changelog

Format inspired by [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). SemVer versions from the first distributed version.

## [Unreleased]

## [1.6.1] — 2026-12-31

Create a folder, or delete an empty one, without leaving the window where you choose a library's folder.

Apps unchanged: TV 1.3.0, phone 1.3.0.

### Added — 2026-12-30

- **Create and delete a folder** where you choose a folder, when adding a library or adding a folder to one. The new folder opens at once, ready to be chosen. Only an empty folder can be deleted: ProtoFlix never erases a file this way, nor a folder a library uses. If it is not allowed to write there, it tells you how to let it.

### Fixed — 2026-12-30

- Where you choose a folder, a long path now shows its end: the folder you are in stays visible.

## [1.6.0] — 2026-12-28

Your books everywhere: on the website, the phone and the TV, at the same page. PDFs open. The computer sends a film to the TV and controls it, and linked servers say when they do not answer.

Apps: TV 1.3.0, phone 1.3.0.

### Fixed — 2026-12-28

- **Apps**: changing the language or the quality while paused no longer starts the film again.
- **TV**: in a book's display settings, left and right stop at the end of the line instead of jumping to another setting.
- A server set to answer its own machine only (behind a proxy, for example) no longer announces itself on the network. The apps offered it, then said it was not answering.

### Added — 2026-12-25

- **Your books on the phone and the TV**: a Books space, a page for each book, and a reader for EPUB and PDF. Start a book on one screen and pick it up at the same page on another. Your bookmarks, highlights and notes follow.
- **Nobody loses their page**: if another device went further, ProtoFlix tells you and offers to go there. It never moves you without asking.
- **Phone**: turn pages with a finger, choose the text size, font and paper colour, highlight, take notes and search inside an EPUB. A book can be kept on the device to read without a network; your page is sent once it is back.
- **TV**: left and right turn the pages, OK opens the contents, the bookmarks and the display settings, with large letters that read well from the sofa. A PDF shows large, and you move down each page.
- The contents of a PDF and searching its text are not available in the apps. On the website, they are.
- **The website opens PDFs**: two pages side by side on a large screen, a single one on a phone, where the page follows your finger and grows with two fingers. The contents, the links and the search work, text can be selected, and pages take the colour of the paper or turn white on black. A PDF locked with a password asks for it. A large scanned book opens without being downloaded whole. Highlighting in a PDF is not possible yet.
- **Website**: on a zoomed screen or a phone, the text of a book no longer slides out of its margin page after page.

### Added — 2026-12-24 (linked servers)

- **A shared title whose server is not answering is greyed out**, on the site, the phone and the TV, and its page says why. Its colours return as soon as the other server is back: ProtoFlix asks again every two minutes, instead of waiting a quarter of an hour.

### Fixed — 2026-12-24 (linked servers)

- **Posters of shared titles no longer go missing when the other server is off.** They were asked for only when first shown; they are now kept here as soon as the other server answers.
- Pictures from a linked server are asked for at the size they are used, no longer at their original size: they arrive faster and take less room.

### Added — 2026-12-23

- **Play on the TV from the computer**: the website now has the **Play on…** button, on the page of a film or a series and in the player. The TV picks up where you were, and a bar at the bottom of the site controls it: pause, skips, tracks, volume, stop.
- Website: each TV says whether it is ready, asleep or off, and what it plays. A paired TV turns on by itself. On someone else's TV, you choose between the TV's profile and your own.

### Fixed — 2026-12-23 (website player)

- **Play** on a series opens the episode the button names. Once the first episode was seen, the website started it again instead of the next one.

### Added — 2026-12-22 (Windows, in preparation)

- **ProtoFlix is getting ready to install as a server on Windows 10 and 11**: an installer with its own window, a service that starts with the PC, one-click updates that can roll back, and conversion isolated as on Linux. **Nothing is published yet**: trials on real installations are still to be done.
- **New files are noticed on Windows too**: the server watches folders on local disks, without stopping you from renaming or moving what they hold. Until now it waited for the daily pass or a scan started by hand.
- **Your folders and your NAS, without a command**: a page, in the setup window and then in the Windows Start menu, opens a folder or a share to ProtoFlix. They come first when you make a library.
- **An icon next to the Windows clock** says whether the server is running, opens ProtoFlix in one click, and lets you restart or stop it without a question from Windows. **Quit ProtoFlix** stops everything; the desktop shortcut starts the server again and opens the page.
- An installation guide for Windows, in French and English: checking the file, Windows' warnings, the firewall, folders and NAS.

## [1.5.0] — 2026-12-23

Books in ProtoFlix, with a real reader; posters and summaries with no key to create; requests, quality checks and off-site backup; the phone as a remote for the whole TV; music redone on the TV, and a fireplace. And many playback and security fixes.

Apps: TV 1.2.0, phone 1.2.0.

### Added — 2026-12-23

- **Music on the TV, redone for the remote**: the player at last shows its keys, with play and pause under your finger as it opens. Left and right on the song's line move within it, and the songs to come are pictured under the keys: OK plays one. Lyrics show beside the cover, hiding nothing.
- **Hold OK on an album or a song** for a short menu: shuffle play, play next, add to the queue, radio, go to the artist. The remote's play key starts an album straight away.
- **The Music page has four sections**: for you, albums, artists and playlists, with a search of the music alone. Your liked songs play in one press.
- **What plays stays within reach**: its cover sits at the bottom of the left menu on every page, and an open album shows the song playing.
- **Translate a book with AI**: a module, off at first, translates an EPUB or the text of a PDF with Claude, OpenAI or an AI at home. An administrator starts it from the book's page, after seeing the volume, the estimated cost and where the text goes. An EPUB keeps its chapters, formatting, pictures, links and notes; a PDF becomes an EPUB book, without its layout. Work that was stopped resumes without paying again for what is done. The original never changes, and the reader goes from one to the other. A scanned PDF can be translated too, if you choose: the AI looks at the picture of each page, leaves out stamps and handwritten notes, and can also just transcribe the text without translating it. The translated or transcribed book can be saved as a PDF from its page.
- Phone: the remote opens at any time, from every main page, even when nothing plays. It fits on one screen, with a large
  ring of arrows that repeat while held. With no TV, it says what to do.
- Phone: an album or a playlist can be sent to the TV with **Play on…**.
- Remote: the volume also works when ProtoFlix is closed on a paired TV.

### Fixed — 2026-12-23 (remote and casting)

- Sending a title to the TV no longer leaves the page. The bar at the bottom shows the sending, and a failure offers to
  try again or to choose another TV.
- Phone: choosing a TV during a film pauses it instead of closing it. Cancelling starts it again.
- Remote: a TV that is asleep is shown as such, with a button to turn it on.
- Remote: keys leave in order, and nothing moves any more once the finger is lifted.
- TV: the music playing sends its cover to the phone, and **Next** is no longer missing there.

### Added — 2026-12-22

- **Posters and summaries with nothing to set**: TMDB is built in and on from the start, with no key to create. Details are in the server's language. The key setting and the TMDB step of the first steps are gone: a key, a language or a trailer choice kept from before is no longer used. A TMDB you had turned off stays off, and is turned back on in Libraries.
- **TMDB's details and posters renew themselves** every five months. What you corrected by hand does not change. TMDB's logo and notice are on the site, the phone and the TV.
- **A title you wanted says when it arrives**: when a film kept in your wishes enters a library you can see, the phone and the site's bell tell you, and lead to its page.
- **The site's bell shows the server's real notifications**, and what is new.
- **Libraries show their own titles**: posters of films and series, album covers, pictures of videos.
- **Books in ProtoFlix**: a separate library for books, with its covers, authors and series, and an EPUB reader in the browser (text size, themes, contents, search, bookmarks). Reading resumes where you left it, from one device to another. Books locked by their seller are recognized, but do not open. PDFs are shelved with the others; their reader is not there yet.
- **A book reader to your taste**: the page follows the finger and goes from one chapter to the next without a break. Six page colors, including a black night and one that follows the device, brightness and a warm light; on a phone, a finger slid along the left edge sets the brightness. The time left in the chapter and in the book is shown, worked out from your reading pace, which never leaves the device.
- **Highlight and annotate your books**: four colors, a note if you like, all gathered in the contents and copied in one go. The book's own notes and pictures open over the page. Your highlights follow you from one device to another, and only you see them.
- **Listen to a book** with a voice of the device: the sentence being read lights up, the page follows, and it can stop by itself for falling asleep. The text is sent to no service.
- **Read another way**: a ruler lights three lines and fades the rest, the text can scroll by itself at your pace, both edges can turn the page forward for one-handed reading, and letters can be spaced out.
- **See before going**: while sliding along the book, the first words found there are shown. The book moves only once you let go, and a button takes you back to where you were.
- **This week's reading time** on the Books page, with a daily goal if you want one. Only you see it.
- **A fireside screen saver, on the TV**: chosen in Settings › Display, next to the pictures and clock, which stay the starting choice. The flames light the hearth, and the time is read by their glow. When music plays, its title shows in small under the hearth. The fire itself is silent.
- **A Christmas fireside, the TV's third screen saver**: the same hearth with a fir garland, small lights that glimmer, glass balls and two parcels. It is chosen in the same place, whenever you like.

### Changed — 2026-12-22

- **The Server page has been redesigned**: the state of the machine at a glance, what needs your attention first, and every setting in its place, found by search.
- **Links between servers are now managed in the Server page**, by administrators, and are no longer in the account menu. Links already made keep working.
- **The Account page has been redesigned**: a header lit in your profile color, a contents list that shows how each setting stands, one section at a time, and proper navigation on phones.
- **AI subtitle translation is a module**: turned on and set in Modules, no longer at the bottom of the Libraries page. Your settings are kept.

### Fixed — 2026-12-22

- **A longer notice no longer spills out of its frame** on a phone screen.
- **Skipping forward several times in a row in a converted film** no longer wrongly shows "An administrator stopped this playback" or "The conversion failed on the server" on the site: one restart at a time, and the film resumes at the last place asked for, even paused. On the phone and the TV, a jump on a slow server no longer goes back to the place before.
- **Remote playback no longer reloads every minute**: in automatic quality, the TV and the phone could climb in quality and drop back to the lowest, over and over, though the connection was good enough. Apps already installed are fixed too, as soon as the server is up to date.
- On the phone, a film's page says “4K UHD”, “Dolby Vision” and “Dolby Atmos” instead of their codes.
- **The TV's music page opens on what plays**: the song stays at the top with previous, pause and next buttons, and the page opens with the pause button selected. You had to go back up the page, then open the player.
- **The remote's pause key stops the music anywhere on the TV**: in the app, on the TV's own home, and over the screen saver, which stays up. It only worked on the music player's own screen. The next and previous keys too.
- **Music has its place on the site's home page**, next to films, series and TV, with your albums' covers. It was missing, even with a music library.
- **Quality climbs back at once** when the connection is well above what is needed, instead of one step a minute.
- When the quality changes, the place kept is no longer wrong for a moment.
- The "ProtoFlix ran into an error" window no longer opens for a request that was simply given up, such as leaving a page before it has loaded.
- **Missing posters on a Windows server**: when two pages asked for the same poster at the same moment, one of them could get an error. Both now get it.
- **The first playback after a start no longer waits for the graphics cards to be examined** when the film plays as it is or its picture is not converted.
- **Nvidia cards**: the examination at startup is much shorter, and no longer leaves out HDR conversion or subtitles drawn by the card for want of time.
- “My library” no longer shows 0 B when the data folder has moved.
- A page opened at the very moment something changes on the server now updates properly.
- In French, a colon, a question mark or a quotation mark no longer ends up alone at the start of a line.
- **A wish is announced only once the film can be played**, no longer while its file is still arriving.
- **The wish list and the requests open quickly** on a large library: with 50,000 films and 400 entries, they took over 30 seconds.
- **A recurring task you cancel comes back at its next time**: it used to come back only when the server restarted.
- **The server stops at once**, even if a page of the website is still open.
- **Quality control no longer marks a file as checked** when the program that reads it could not start.
- Volumes of one series that share a title stay separate books, and large book libraries are sorted much faster.
- **The list of libraries and the filters open at once** on a very large library, except the first time after a change.
- **One person's failed sign-ins no longer lock out the whole home**: devices already known to other accounts carry on, and a TV can still ask for a code.
- **A Windows server stopped abruptly no longer leaves conversions behind**: they kept their files open to the end of the film.
- **The loudness of songs without a ReplayGain tag is measured at last**: the FFmpeg we ship had lacked what it takes since 1.2.0, and each song was noted as unreadable. They are measured again, by themselves, after the update.
- **Book reader**: “coeur” finds “cœur”, older books show their real letters, and a book that does not open says so and offers to try again.

### Security — 2026-12-22

- **A booby-trapped book or archive no longer stops the server**: the memory a PDF or an EPUB can take is limited, and a false ZIP archive ends its own extraction, nothing else.
- **Changing your password also cancels access still waiting**: approved pairing codes, sign-in links and reset codes already given. An administrator who loses that role also loses the invitations and codes they had created.
- **Turning off your own double authentication always asks for the password**, even from an administrator.
- **Links between servers are created and set only by an administrator**: the server checks it itself, whatever the application.
- In shared playback, a title's name is no longer given to an account that may not see it.
- **Phone: Android's download manager no longer receives access to the account**, only an address that opens this file and nothing else, and that stops working once signed out.
- **Your session no longer leaves an HTTPS address without your agreement**: when your server stops answering at its secure address and is announced without encryption on the network, the phone and the TV ask you before going there. Accept at home, not on a public Wi-Fi. The secure address is taken up again by itself as soon as it answers.
- Phone: titles kept offline stay listed when the server changes address.
- Phone: the music stops when you sign out.
- Phone: “Send the TV app” gives an address that opens on the TV without signing in, for one day.
- **Inviting or appointing an administrator, or creating a reset code for one, asks for your password again.**
- **The pairing page says which device is asking** to sign in to your account, and whether it is away from home.
- An account with an age limit no longer sees the films missing from a saga.
- **protoflix.club account**: you choose your password when you open the link received by email. Changing your address also asks for the two-factor code, and changing your password offers to revoke your API tokens.

### Added — 2026-12-22 (requests)

- **Request a film or series that is missing**: the new Requests module, off by default, is turned on in Management, Modules. Look for the title, choose a season if you like, and add a note. The request goes from “Waiting” to “Accepted” or “Refused”, then to “Arrived”. On the website, the TV and the phone. It needs a source of films and series, such as TMDB.
- **The administrator is notified and answers** in Management, Requests. Two people who want the same title share one request, without knowing it. Accepting downloads nothing: a button opens the download search on the title, if that module is on.
- **Whoever asked is notified when the title arrives**, wherever the file comes from, and only if they are allowed to see it. An account with an age limit does not find titles above it, and nothing from a private space is revealed.
- The website's bell shows the notifications about requests and arrivals.

### Added — 2026-12-22 (quality control)

- **A “Quality control” module reports files that are not what they claim, or that will play badly**: files that cannot be read, stop before the end or are damaged, soundtracks shifted against each other, 4K without 4K detail, a language that is missing or contradicted by the track's title, an incoherent default track, a forced subtitle not marked as such, real duplicates (two editions, or a 4K and a 1080p, are not). In Management, Server, Quality control. Off by default, to be turned on in the modules.
- **It only reads**: no file is changed, moved or deleted. Each finding says what was seen, the measure that shows it and what you can do, and keeps what is certain apart from what is only a suspicion. An ignored finding does not come back while the file stays the same.
- The check looks at short excerpts and gives way to playback; reading a file whole is asked for file by file. Private spaces are not examined.

### Added — 2026-12-21 (recommended by someone close)

- **Recommend a title to someone close**: from a film's or series' page, send it to another account on the server, with a note if you like. It appears at the top of their home, with the person's name and note, and can be set aside. A title the account isn't allowed to see is never shown to it, and the sender isn't told. On the website for now.

### Added — 2026-12-21 (off-site backup)

- **The server backs itself up, encrypted, away from the machine** (Management, Server, Off-site backup): to a plugged-in disk, a mounted share or S3-compatible storage, every day or every week. The database, the keys, the modules and their data are included; films, series, music, photos and private files are not. The page shows the last success and how many copies are kept, and a failure that lasts warns the administrator.
- **A recovery key that only you keep**: it is created in the browser and the server does not store it. Without it the backups cannot be read, and nobody can recover it.
- **Restoring on a new machine**: `protoflix backup fetch` gets the copy back from S3 storage, `protoflix backup restore` checks all of it before putting the files in place, and keeps the old ones.

### Added — 2026-12-21 (notifications elsewhere)

- **The server can notify you on Discord, Telegram, ntfy or through a signed webhook**, which Home Assistant can read. In Management, Server, Notifications elsewhere, choose what each destination receives and send a test. Nothing from a private space is sent.

### Added — 2026-12-21 (Android phone)

- **Photo backup**: new photos from the albums you choose are copied to your private space by themselves. Off by default and on Wi-Fi only unless you change it, it resumes after a cut, never sends the same photo twice, and deletes nothing from the phone.

### Fixed — 2026-12-21

- Phone: when an answer to “Film or series?” is refused, the app says why.
- Phone: in the downloads, an archive being extracted no longer shows as “Failed”, and the speed is no longer eight times too low.
- Server: an upload cut by a lost network is no longer logged as a server error.

### Added — 2026-12-17 (folder rights)

- **ProtoFlix says as soon as the folder is chosen when it can't write there**, when creating a library or adding a folder, and gives the command to copy to open it (or the setting to change with Docker). The folder stays usable for watching. Opening to downloads a library where nothing could be filed is refused, with the same explanation.

### Fixed — 2026-12-17 (films not recognised)

- **A file name that carries a web page's code is read properly**: “L&#039;inspecteur Harry” becomes “L'inspecteur Harry” and finds its card. A download is also filed under the right name.
- **“, the movie” no longer gets in the way**: “La Quatrieme Dimension (1983)” finds “La Quatrième Dimension, le film”.
- Films already in a library and left without a card are searched again once, after the update.

### Fixed — 2026-12-17 (downloads)

- **A download no longer runs to its end only to fail when filed**: the folder's rights are checked before it starts. A folder that belongs to another account now gives the right message at once, without eight tries. Once the folder is open, “Resume” files a file already received without downloading it again.

## [1.4.2] — 2026-12-15

The black band of the AI translations comes to the TV and the phone, and the TV app no longer closes when a film starts while music is starting. The Home button now stops playback, even between two episodes.

Apps: TV 1.1.1, phone 1.1.2.

### Added — 2026-12-15 (TV 1.1.1, phone 1.1.2)

- **The black band comes to the TV and the phone**: the AI translation of text burned into the picture shows in place of the English, as on the web.

### Added — 2026-12-15 (links between servers)

- **“Links between servers” is also in the server's management**: its menu and its search. The page, to share with a friend's server, only opened from the account menu.

### Fixed — 2026-12-15 (band of the translations)

- **The English text no longer shows** just before or just after its translation: the band comes exactly on time, and also covers the outline of the letters (for translations made from this version on).

### Fixed — 2026-12-15 (Home button)

- **The next episode no longer starts in the background** when Home is pressed during the countdown at the end of an episode. The sound went on behind the TV's home screen, and the server wrongly believed that the TV did not show the picture. Back in the app, the countdown starts over. The same on the phone, and for a TV channel that is opening.

### Fixed — 2026-12-15 (TV 1.1.1)

- **The TV app no longer closes** when a film starts while music is starting, for instance from the Android TV home.

### Fixed — 2026-12-15 (choosing a library's folder)

- **A folder that holds many others can be chosen again**: the list scrolls, and the “Choose this folder” button stays on screen. It was pushed out of reach.

### Fixed — 2026-12-15 (phone 1.1.2)

- **The play button of a series featured on the home screen** opens the page of the series, as on the TV. It showed an error.

### Changed — 2026-12-15 (TV 1.1.1, phone 1.1.2)

- The apps' FFmpeg sound decoders are rebuilt with the current Android tools. The formats they play do not change.

### Fixed — 2026-12-15 (subtitle translation)

- **The AI translation settings show in English** when the interface is in English, error messages included. Part of them stayed in French.

## [1.4.1] — 2026-12-15

Subtitles are translated by AI, including text burned into the picture. Films and series held twice come together, old AVI files with MP3 sound play in the browser, and the Pixel 6 converts four films at once.

The apps do not change: TV 1.1.0, phone 1.1.1.

### Added — 2026-12-13 (AI subtitle translation)

- **Subtitles can be translated by AI**, from the page of a movie or a series: a text track, a picture track, or English text burned into the picture. In that last case, the translation shows on a black band, in place of the English.
- **The AI of your choice**: Claude, OpenAI, or an AI at home (Ollama, LM Studio, llama.cpp). The key is encrypted and never comes back out. A button tries the settings on a sample line.
- **Nothing leaves without your yes**: the server first finds the lines without sending anything, then says how many there are, what would be sent, where, and the estimated cost. With an AI at home, nothing leaves the house.
- **A movie, an episode or a whole season**, as a background task that gives way to playback. An interrupted translation resumes without paying again for what is done.
- The track is named "Translated by AI", or "Traduit par IA" when it is in French. It is offered to everyone, on the site, the TV and the phone, and is removed like any other. The black band needs the next version of the apps; before it, the line shows without hiding the English.
- Off by default. Set by an administrator in the console, on the Libraries page.

### Fixed — 2026-12-13 (playing old AVI files)

- **A film with MP3 sound plays in the browser when it has to be converted**, like many old AVI files. Before, the player answered that the browser could not read the stream.

### Improved — 2026-12-13 (Pixel: viewers at once)

- **Four films converted at the same time on the Pixel 6, instead of three.** A fifth is refused, without disturbing the others.
- **Whoever starts a film or jumps in it goes before** those already well ahead, whose conversion waits a few seconds without their film stopping. Measured on a Pixel 6 Pro with four 4K films: a jump takes about 3 seconds, against 36 at worst without this priority.

### Fixed — 2026-12-13 (duplicate entries)

- **A season named otherwise joins its series**: a season whose files carry another name of the series ("Lost Les Disparus" next to "Lost") made a second entry. It now joins the one you have, with resume positions, history and list.
- **A film held twice in a library is one entry**: two files of the same film under two names ("L'Odyssée" and "The Odyssey") become two versions of the same entry, to choose from at playback. Two films of too different lengths stay apart.
- Entries already held twice come together on their own after the update. Those corrected by hand stay apart.

### Added — 2026-12-13 (casting to the TV)

- **"Play on…" is always there**, for series too. Each TV has one line with its state: ready, what it plays, to open or to turn on.
- **Casting as two**: a title sent by someone else counts for the TV's profile, which resumes where they stopped. "With my profile" counts it for them, without changing the TV's profile.
- **"Add a person"** in the TV's settings.
- **Every press gets an answer**: a vibration, "Sending…", then "The TV is not responding" with "Try again".
- **The remote stays at hand**: a bar for as long as the TV is driven, and a notification on Android.
- **The remote opens at any time**, without casting, from the phone's home page.
- **It controls the whole TV**: home screen, Netflix, YouTube, power. The TV is paired once, with a code it shows (Android TV and Google TV).
- **A paired TV plays even with ProtoFlix closed there**: the server opens the app, then starts the title.
- **The phone's keyboard types on the TV**, in text fields and in the searches of ProtoFlix and YouTube. Apps that draw their own keyboard are controlled with the arrows.

### Fixed — 2026-12-13 (casting to the TV)

- **A series sent by someone else** goes on where the TV's profile is, not the phone's.
- **A press is no longer lost or run twice** when the TV's connection to the server drops for a moment.
- **A TV set to the wrong time obeys**: it judged commands too old by its own clock.
- **The TV comes back to the list faster** after a break or a server restart, also when the server changed address.
- **The phone says when the TV could not play a title**, and no longer opens an empty remote after a failed send. "Pause" pressed twice stays paused.

## [1.4.0] — 2026-12-13

Playback comes before downloads, the torrent search is redone, each torrent goes through Mega-Debrid or BitTorrent as you choose, collections file themselves, and many playback and library defects are fixed.

Phone app 1.1.1: the Downloads page says when a download is slowed down because someone is watching, when the source limits connections, until when a host makes you wait, and when Mega-Debrid finds no source. The TV app stays at 1.1.0.

### Added — 2026-12-12 (playback first)

- **A film watched away from home comes before the rest**: downloads, uploads and heavy tasks slow down as soon as playback starts, then gradually take back what the film does not use. At home, they only slow down if playback suffers. Nothing fails: everything returns to full speed after playback, or after a minute of pause.
- **The Downloads page says why**: "Slowed down: someone is watching". A task's detail says so too.
- **A single setting**, "Playback first", on the Server page, on by default.
- For torrents, version 1.1.0 of the BitTorrent module is needed, available from the official repository; before it, they keep their speed.

### Improved — 2026-12-12 (Mega-Debrid)

- **A host's state says what really happens**: "Online" or "Offline" as Mega-Debrid says, "checked" with the time when this server received a file from it, "Refused" with the time when Mega-Debrid had no server for it. Before, the page only showed Mega-Debrid's list, which is sometimes wrong.
- **A refused host no longer stops the download**: it waits and tries again on its own for a day. The card gives the time of the next try, with "Try now". The form says so before the link is added.
- **Quotas are shown** with what this server received during the day (Turbobit: "0 / 80 GB today", for example). The rest of the account's use is not known.
- Quotas need version 1.3.0 of the Mega-Debrid module; the rest works with earlier versions.

### Improved — 2026-12-12 (download speed)

- **A refused connection no longer slows the whole file down**: when a server limits connections, ProtoFlix keeps the number that passed, then tries one more from time to time. Before, a single refusal meant one connection until the end.
- **A single file is as fast as several**: its four connections really went through one, which was the ceiling. Each is now a real connection.
- **Two downloads from the same server share its limit** instead of getting each other refused.
- **The card says when the source is the limit**, and also moves during a slow download: it could stay at 0 for minutes.
- **After the server is cut off abruptly**, a download starts again within seconds instead of waiting a minute or more, and the card no longer shows the old speed.
- **Module store**: just after the server starts, it waits for the check under way instead of answering “busy”.
- **A second download from the same server waits its turn** when the first one holds every connection allowed. Before, its link could be declared dead.

### Added — 2026-12-13 (torrents and search)

- **`.torrent` files are accepted**: chosen from the Downloads page, dropped on it, or found by the search. They go through Mega-Debrid first. If Mega-Debrid refuses a torrent, the BitTorrent module takes over, provided it is installed: your IP address is then visible to the other peers, and the page says so. An expired Mega-Debrid account does not trigger this: the download stops and says why.
- **The search also shows results without a magnet link**, really checks the API key, and says why an indexer did not answer.
- **Backup addresses** for indexers and for trackers, in the search module's settings.
- **A DNS of ProtoFlix's own** (`PROTOFLIX_DNS`), when the router's blocks or diverts a site. The rest of the machine does not change.
- **The search says how reliable each torrent is**, from its number of seeders: no source, risky, fair or reliable. It also shows its date, how many people are downloading it and how many times it has been downloaded, when the indexer says so.
- **Many more results**: 100 per indexer and per page instead of the first 25, with pages, sorting (reliability, date, size) and filters by type, quality and language.
- **A torrent without a source at Mega-Debrid no longer waits in silence.** After 10 minutes without a source, the BitTorrent module takes over if it is installed; otherwise the card says so, and the download stops after 24 hours. This is common with a private site. The size shown during this wait is the right one.
- **A whole collection files itself**: ZIP or RAR archive, or torrent of several films, each film goes into its own folder. A film with no year in its name no longer holds the whole collection, order numbers (“01 - ”) no longer end up in the title, and bonuses and trailers are no longer filed as films.
- **Clearer results**: title and year in plain words, collections marked, and columns for seeders, leechers, size and date. Click a column to sort.
- **Mega-Debrid or BitTorrent, your choice**: when adding a torrent, you say which way it goes. “Automatic” tries Mega-Debrid, then BitTorrent if it fails. “Mega-Debrid” chosen on purpose never goes to BitTorrent.
- **The free space of each library** shows beside its name, where a download's destination is chosen. It turns orange below 20 GB.
- The new module versions are needed: Search 1.2.1, Mega-Debrid 1.4.0, BitTorrent 1.2.0.

### Fixed — 2026-12-13 (now playing)

- **The card of a current playback gets its layout back**: an empty cell appeared at the top left, and the film's picture moved to the right.

### Fixed — 2026-12-13 (server updates)

- **Going back no longer overwrites a database used since**: when a failed update left its mark, a later restart could put the old copy of the database over the current one. If the old version runs, its database stays in place; otherwise, the database replaced is kept beside it.
- **A busy or broken `apt` no longer leaves the server stopped**: the update waits its turn, checks the installation before stopping the server, and starts it again whenever the old version is still there.
- **An update refused before the server stops says why**, instead of staying “under way” until a restart.
- **Docker: an update cut short finishes at the next start**. Before, the server could stay stopped, and the old container blocked later updates.
- **A database migration that fails no longer fills the disk**: a single copy stays, and the tries are spaced out (systemd 254 and later).

### Fixed — 2026-12-13 (playback)

- **Resuming no longer goes back** when another device had stayed paused on the same film, then was closed, nor when a device's clock is wrong: the server's time counts.
- **A conversion interrupted mid-film is no longer taken for the end of the film.** During a download, it also waits longer for the rest (10 minutes instead of 2).
- **A conversion that starts is no longer cut** by the cleaning of abandoned playbacks, with the message “An administrator stopped this playback”.
- **Live TV from the box**: a channel whose picture no longer comes is started again instead of staying frozen, and opening again a channel just closed works.
- **Offline copies**: a copy whose job is gone no longer stays “in preparation” for ever.

### Fixed — 2026-12-13 (website)

- **Music stops when a film opens** or when you sign out. It went on, without a button to stop it.
- **Pause works on every song**, those of YouTube Music played without a download included.
- **After a network cut, the film or the song goes on** at the same place. A converted film stayed on “Loading”. A song also starts again after a long pause.
- **The end screen and the next episode show** even when the file ends a little before its stated length.
- **A playback stopped by an administrator says so.**
- **Pages stay up to date after a server restart**, without reloading them.
- **The music queue comes back** when you sign in after opening the site signed out.

### Fixed — 2026-12-13 (libraries)

- **A folder that cannot be read for a moment no longer makes its films disappear.**
- **A passing disk error no longer marks a file “unreadable” for good**: it is read again later, up to four times.
- **A file not recognised, then renamed, is tried again** with its new name.
- **A file dated in the future enters the library.**
- **An interrupted search for details ends later**: some episodes stayed without a title or a picture.
- **Episodes from number 1000 are recognised** (S21E1015, for example).
- **A finished upload to the private space is no longer thrown away** when its check does not complete.
- On the first pass after the update, unreadable or unrecognised files and incomplete series are taken up again once. Titles may appear.

### Fixed — 2026-12-13 (accounts)

- **An account that becomes a child's** gets its limits at once, including for what it is watching.

### Added — 2026-12-13 (modules)

- **Update the modules from the server's terminal**: `sudo protoflix module update` installs the new official versions while the server runs, without the administration (not with Docker, where the administration remains the way). A version that asks for a new access still waits for your agreement, and the old one comes back on its own if the new one fails its check.

## [1.3.2] — 2026-12-12

Lighter conversion on the processor, for the picture and the sound, AV1 on Pixel phones through the chip, downloads that no longer stop on servers that limit connections.

### Improved — 2026-12-12 (transcoder)

- **Faster conversion on the processor**: a 4K film takes 14 to 16% less time on the film measured (Intel N100 and Ryzen 5 5600H), and the first segment arrives earlier. The picture is equal or better on average at the same bitrate; at 2 Mb/s in 720p, some scenes lose a tenth of a VMAF point.
- **AAC sound encoded with much less processor**: 37 to 42% less than 1.3.1 on the Intel N100, in 5.1 as in stereo. The sound changes very little: the average ViSQOL score is the same within 0.005 points over five films. Its speed on ARM is not measured yet.

### Fixed — 2026-12-12 (media service)

- **The separate media service starts with the project's systemd unit**: it was denied `chown`, which it needs to give its socket to its group (`--group`), and the server waited for it without starting. A normal installation does not use it.
- **Video conversions are no longer refused when a named network exists on the machine** (`ip netns`, for example), on a server set up with `PROTOFLIX_MEDIA_SERVICE`. The program took its own connection to the service for an input file and closed it: "recvmsg: bad file descriptor".

### Fixed — 2026-12-12 (Pixel)

- **AV1 at last goes through the Pixel's chip**: announced in 1.3.0, it stayed on the processor in 1.3.0 and 1.3.1. Conversions run isolated, without the right to open a socket, and the AV1 block is reached through a socket. Only the conversion of an AV1 film gets that right, and for that type of socket only. With the media service, the samples of the startup test were also unreadable for its account: the decoders tried that way (AV1, and on cards MPEG-2 and VP9) were taken for absent.

### Fixed — 2026-12-12 (server)

- **Remote access from the apps and links between servers**: closing a way no longer waits for the other side to answer, and a deadline pushed back during a transfer no longer cuts that transfer.
- **Downloading from a server that limits connections** (403, 429 or 503 answers): a single connection carries on and the others hand it their share. They used to ask again all together, and the download stopped after a few seconds before starting over.

## [1.3.1] — 2026-12-12

Nvidia HEVC fixed, sound encoded with less processor, the start of some films fixed on Pixel phones, a clearer module editor, playback that no longer breaks at the very end of a film.

### Fixed — 2026-12-12 (module editor)

- **The list of a module's problems opens at last**: the "1 problem" pill opened a list the header hid. It now shows above the page, says what is missing and leads to the field to fill in.
- **"Why contact …?" is marked as required** while it is empty, and "Try" and "Install" say on hover why they are off.
- **The home page follows a module installed again**, without reloading the page.

### Improved — 2026-12-12 (module editor)

- **Cards are found by what they do**: "limit" or "first" leads to "Take a part", in the list on the left as in the quick search.
- **A refused link says why**: the type expected, the type received and what to do.
- **After installing**, the message says whether the module is already running, and leads to the home page or to turning it on. Before, the window says which version is replaced.
- **A row of cards on the home page scrolls sideways**, like the others, instead of spreading over several lines; its title is no longer written twice.
- **The engine of the modules made without code** is no longer shown as "Off": it serves as soon as it is installed.

### Fixed — 2026-12-12 (web player)

- **The player says what really converts the picture**: it showed "Software (libx264)" for every conversion, even one made by the graphics card. It now tells the graphics card or video chip from the processor, also when the processor takes over from a card that failed. The hardware's model stays for administrators only.

### Fixed — 2026-12-12 (server)

- **The playback forecast no longer tells the server's encoder**: it gave every account its exact name (`hevc_nvenc`, for example) and other details of the machine. It only says whether the hardware or the processor converts.
- **The conversion bench counts from startup**: with a single card, the number of hybrid conversions the bench measured was ignored after a restart, when the settings came before the card was detected. The server could then accept more of them than the machine can hold.

### Improved — 2026-12-12 (old Nvidia cards)

- **HDR films the Nvidia card cannot decode**: the card now converts the HDR colours, instead of leaving that work to the processor. About 30% less processor on an RTX 3050. Not yet tried on an old card.

### Improved — 2026-12-12 (transcoder)

- **AAC sound encoded faster on Intel and AMD processors**: about 20% less processor for the encoder, measured on the Intel N100. The sound is identical to the bit.
- **AAC sound encoded faster on ARM**: 5 to 9% less processor for the encoder, measured on a Pixel 6 Pro. The sound is identical to the bit.
- **Lighter conversion on Pixel phones**: the video part of a 4K film takes half as much processor in FFmpeg, with the same bytes out, measured on a Pixel 6 Pro. It needs Pixel Server's new `tas-sans-cache` module, not published yet; without it, nothing changes.

### Fixed — 2026-12-12 (Pixel)

- **Damaged pictures at the very start of some HEVC films on Pixel phones**: when a file starts with a keyframe whose next pictures depend on missing ones, the chip returned a few wrong pictures. They are now left out, as the standard requires. Seeking in a converted film was not affected.

### Fixed — 2026-12-12 (Nvidia card HEVC)

- **Better looking HEVC from recent Nvidia cards**: in 8 bits, 1.3.0 sent it without B-frames, sometimes worse looking than H.264 at the same bitrate. With them, it is at least as good on the three films measured (RTX 3050), up to 4.9 VMAF points more on the hardest pictures. The conversion is 6 to 9% shorter than in H.264, against 16 to 17% without these B-frames.
- **HDR films converted faster for devices that play 10-bit HEVC**: 8 to 13% less time on an RTX 3050. The picture is equivalent, slightly below on the hardest film (0.4 VMAF points at most on average).
- A card that refuses these B-frames (the GTX 1080, for example) keeps the careful preset.

### Fixed — 2026-12-12 (playback)

- **Skipping to the very end of a film converted by an Nvidia card** no longer stops playback with an error.

## [1.3.0] — 2026-12-12

Remote access for the apps with no open port, migration from Plex, Chromecast and Android Auto from the phone, conversion during playback on another machine, faster seeks on Nvidia, 1.1.0 apps.

### Changed — 2026-12-12 (the Nvidia card's HEVC)

- **NVENC's 8-bit HEVC is faster to make**: in 8-bit SDR, the server uses the card's fast preset (p1). Measured on an RTX 3050: a conversion 16 to 17 % shorter than our H.264. *Corrected on 2026-12-12: this gain only holds for 8-bit output. An HDR film sent to a device that plays 10-bit HEVC keeps the earlier preset (p4) and is no faster. The quality first announced came from a setting the server does not send. Measured again, at the same bitrate as our H.264, it depends on the film: on the worst 5 % of frames, 0.1 to 1.2 VMAF points less on two films, 0.7 to 3.7 more on the third.* It goes to the clients that play HEVC (TV, phone, Safari, Chrome with hardware decoding).

### Improved — 2026-12-12 (transcoder)

- **AAC sound encoded faster**: 2 to 3% less processor for the encoder on ARM, and 6 to 10% faster on Intel chips made only of small cores, such as the N100. The sound is identical to the bit.

### Added — 2026-12-11 (apps away from home, ADR 0067)

- **The TV and the phone reach their server away from home, with no port open on the box**: when the server has "Rendez-vous protoflix.club" on, an app that cannot reach it directly goes by the meeting point. It announces there a token drawn from its device's secret, changed every hour, then opens an encrypted QUIC way through the boxes, to the one server key it pinned. Films, music, images and the API go that way with nothing else changed. Media never go through protoflix.club, and pfmeet did not change. A line in the Account panel (phone) and in Settings (TV) says where the connection goes, or why it does not.
- **Meeting point**: two registers of the server too close together had the meeting point ignore the second; a new link or device was then introduced only at the next round, 25 s later. Registers are now a second apart.

### Fixed — 2026-12-11 (security, audit V1 6.6)

- **The phone, the TV and the watch prove the server's identity again more often**: after any broken connection to it, and at least every five minutes, no longer only when the network changes. A device that took the server's address while the app was running could receive a request carrying the session's token: seen on the watch's emulator. Just before a request leaves, the app asks for the proof again if the request goes over a new connection, if the connection has just broken or if the last proof has run out; without a proof, nothing leaves. The three apps share this rule, in the core. A test checks it: another server put at the same address receives only the request for a proof.

### Added — 2026-12-11 (downloads, V2)

- **What a download is, from the moment it is added**: the server reads its name and looks for the work before a single file arrives, as the catalogue looks for its files: TMDB for a film or a series, the music library then MusicBrainz for an album. The site's cards, the TV's Downloads page and the phone app show that title and its picture (a backdrop without words first), then the picture of the work the file became once it is filed. A name that changes (the real one given by the debrid service) is looked for again. The picture goes through the server (`GET /downloads/{id}/image`), for whoever sees the download. Nothing is filed by that name: the import still reads the files.
- **"Which album?" filled in**: the form starts from the artist and album the server proposes, read from the tracks' tags and folders, else from the name without the site, the year and the rip notes (`album_hint`).
- **The phone app answers the questions**: "Film or series?" (with the TMDB id or link, optional) and "Which album?" are settled from the download's row, as on the site and the TV.

### Fixed — 2026-12-12 (downloads, V2)

- **A torrent's peers**: the number of peers the BitTorrent module gives never reached the download (`peers` stayed empty); it now shows on the card while the torrent downloads.
- **A filed album's cover**: the card of an album filed without a cover (neither in its files nor yet given by MusicBrainz) pointed to a missing picture. The link is given only once the cover is there; meanwhile the card keeps the picture found from the name. A busy MusicBrainz (503) is asked again at the next pass, as TMDB is for the name.

### Added — 2026-12-11 (migration from Plex, ADR 0031)

- **Coming from Plex**: the migration page reads a Plex Media Server through its local API, with the owner's token (`X-Plex-Token`), as it reads Jellyfin and Emby. The owner gets back what they watched, their resume positions and their dates. The server's other accounts (managed users, friends) get back what they watched, with dates, from the server's history, but not their positions: that would take their own token, which only plex.tv gives. For **friends**, a switch on the page agrees that plex.tv is asked for it: a single read of the server's share list, free, writing nothing there and keeping no token. Their positions then come too. Managed users (Plex Home) stay with what they watched. Without the switch, plex.tv is never contacted. Files are found by their path, then by TMDB, IMDb or TVDB (current and legacy agents), then by their name. A server that is not a Plex says so (`source_not_plex`) before the token is sent. Tried against Plex Media Server 1.43.6 on the N100: films, series and episodes found by their path (19, the 3 others being outside ProtoFlix), 3 watched, 4 in progress and 4 locked fields imported in 0.06 s, a second import writes nothing.
- **The only administrator on both sides is linked on its own**, for every source: a Plex owner is often called "Administrator", and their state came over only when linked by hand.
- **Locked metadata comes over too**, from Plex, Jellyfin and Emby: a title, original title, sort title, year, synopsis and genres locked there become locked manual corrections here. A field already corrected by hand in ProtoFlix is kept. The report counts them (`locked`).

### Changed — 2026-12-11 (signing in a TV, My account)

- **Connect a TV with just a phone**: the camera is enough, without the ProtoFlix app or a computer. The TV says what to do in two steps, shows the address to open in short (`192.168.1.20:8096/appareil`, no `http://`) and reminds that the phone must be on the same Wi-Fi; if the administrator gave a public address (the "Welcoming friends and family" module), the TV shows that one and puts it in its QR code. The QR code leads to "Connect the TV?", the code already filled in, and comes back there after signing in to the site: before, the code got lost on the way and one landed on the home page. The code can also be typed in one large field (any case, spaces and dash optional), and the account menu leads to "Connect a TV". On the TV, "No phone at hand? Sign in with email and password" is in sight.
- **My account redone** (formerly "Account and preferences"): a table of contents (a column on a computer, a scrolling row on a phone), one list per part, and on a phone the choices under their label instead of squeezed beside it. "Saved" shows at the bottom of the screen, wherever one is in the page. The connected devices offer "Connect a TV" next to "Connect a phone".

### Added — 2026-12-11 (server links, ADR 0050)

- **Conversion where it is received**: when a relative's server does not convert for the link, has no engine or no room, or would decode the picture on its processor while yours does it all on its card, your server reads the original film from there and converts it itself (Matroska files). On a bench, a 4K HEVC film goes from 1.1 to 11 times real time. Before, playback was refused in the first two cases. The original only goes if it fits under the link's cap and within the rate measured from that server (20 Mb/s until something is measured). Works with a server of before, both ways. `PROTOFLIX_FEDERATION_CONVERT_HERE=false` turns it off ([study, in French](docs/design/federation/conversion-chez-celui-qui-recoit.md)).

### Added — 2026-12-11 (phone app)

- **Downloads set once**: in the account panel, one quality for every copy (or "Ask each time") and "Wi-Fi only", which keeps downloads off mobile data. "Always this quality" can also be ticked when choosing. "Download the season" asks the quality once for every episode not yet on the device.
- **Music in Android Auto**: the app declares itself to Android Auto, which lists it. Albums and playlists show as a grid with their covers, read by the app with its own connection and lent only to the app that browses. Search finds artists, albums and tracks. Voice ("play … on ProtoFlix") starts what the words best name, or with no words the album heard last. Installed outside the Play Store, the app shows in Android Auto only with "Unknown sources" ticked in its developer settings.
- **Play on a Chromecast** from the phone app: a Chromecast, a Google TV or a TV with Google Cast on the same network shows up in "Play on…", next to the TVs that have ProtoFlix. The TV plays the film itself, from the server; the phone becomes its remote (pause, seek, volume, subtitles) and can take the film back where it is. No Google services: the protocol is written into the app. The server knows what a Chromecast plays (profile `chromecast@1`) and converts the rest; its playback addresses can be read from Google's receiver (CORS), the token remaining the only key.
- **A copy's size before choosing it**: each quality says "At most X", a ceiling the copy keeps to (the server caps it at that rate, sound included). "Original quality" gives the file's size, or their total for several titles when it is known.
- **Pictures decoded by FFmpeg kept apart** in the phone app: the films the phone cannot play on its own (MPEG-2, VC-1, 10-bit H.264) are decoded by FFmpeg in a process Android isolates, as the sound has been since audit V1. That process has no network, none of the app's files and not its token: a booby-trapped file aimed at FFmpeg no longer reaches the app. The picture comes back through shared memory, and the app only copies it to the screen. On a Pixel 9 Pro, no extra dropped frames. Android 8.0 has no such shared memory: there, the server converts.
- **Two home-screen widgets**: "Resume" shows up to three titles in progress, with their picture and how far along they are; a touch starts the player where it stopped. "Music" shows the song playing and its cover, with play, pause and next. A widget can sometimes be seen with the phone locked: "Resume" shows nothing from the private space, and nothing for a child's or teen's account, or one behind a quick code. It updates when you leave the app and at the regular notification check.
- **An app for Wear OS watches** (Wear OS 3 and later): a TV remote on the wrist. The watch finds the server on its Wi-Fi, or takes a typed address. It signs in with a code, like the TV, approved on the phone (Account › "Sign in a TV or a watch") or on the web's `/appareil` page, which names watches too. It lists the account's TVs and what they play, then gives play and pause, 10 seconds back or forward, and the volume, by buttons or the crown, one notch per step. Revoked from the account, it goes back to its code. No Google services: the watch speaks to the server itself. Like the phone and the TV, it remembers the server's key at the first contact and sends nothing to an address that no longer proves it: it then offers to choose a server. Tried on a Wear OS 6 emulator, there being no watch in the house. Not to download yet: it is neither on the site nor in the packages.

### Added — 2026-12-11 (logs, ADR 0053)

- **Log on disk**: the log lines are also written to `DATA_DIR/logs`, with rotation (10 MiB or 24 h a file, files compressed), kept 14 days and 200 MiB at most (`PROTOFLIX_LOG_DIR`, `PROTOFLIX_LOG_MAX_MIB`, `PROTOFLIX_LOG_KEEP_DAYS`). The systemd or Docker journal goes on as before.
- **Diagnostic bundle**: in Manage › Server › Recent errors, "Copy" or "Download" gives the version, the system, the conversion chains, the modules, the disks, the recent errors and the last lines of the log. Names, paths, titles, addresses, ids and secrets are taken out, as in an error report.
- **An error that keeps coming back tells the administrator**: 10 times the same error within an hour sends a notification, one per error a day. A request the client gave up does not count.
- **Web source maps**: made at build time, never served, kept by the project to read the stack of a web error (`web/scripts/unmap.mjs`).

### Added — 2026-12-11 (remote workers, ADR 0020, step 3d)

- **Another machine can convert during playback**: a worker with FFmpeg offers its card to the server's playbacks. A playback goes there when the picture is better there, or when the server has no room left. The worker sends each segment to the server, which serves it to the player: the player talks to the server alone. If the worker falls, the server goes on with the playback elsewhere, in the same playlist, without the player having to start again. `PROTOFLIX_WORKER_PLAYBACK=0` keeps a worker out of playbacks.

### Fixed — 2026-12-11 (phone)

- **Account archive on Android 8 and 9**: the app's lint check reported the save to Downloads as Android 10 only. Nothing crashed: Android 8 and 9 already go through the app's own Downloads folder, listed in the Downloads app once the file is finished. The Android 10 path is now marked as such, and lint no longer reports an error.

### Fixed — 2026-12-11 (Docker)

- **First account from the machine that runs Docker**: opening `http://localhost:8097` on that machine, or going through Docker Desktop, refused to create the first administrator, even with the right setup code. The connection arrives through the container's gateway, counted as outside. The right code is now enough through it; for everything else, the gateway still counts as outside.

### Fixed — 2026-12-11 (downloads)

- **A film's folder in a shared library**: with the 1.2.0 package, filing a download into a new folder failed ("Server error during the download") when the library belongs to a group (setgid folder). The systemd unit forbids setting that bit, and the server tried to set it again: it now keeps the folder as the system made it.
- **A host under another address**: a link whose host changed its domain ending (dailyuploads.vip, which Mega-Debrid knows only as .net and .io) goes through Mega-Debrid under the address it knows, instead of being downloaded directly and ending on "the link leads to a web page".
- **Mega-Debrid busy**: "No server available for this hoster" is tried again later instead of stopping the download.
- **Interrupted photos and images**: an image whose page was left halfway is no longer counted as a server error.

### Improved — 2026-12-11 (transcoder)

- **Pixel: AV1 decoded by the chip**: on the Google Tensor, AV1 goes through the BigOcean block when it answers at startup, with the same pictures as the processor's decoder. 30 s of 4K HDR10 to 1080p: 6.2 s instead of 18.7, and 4.7 s of processor instead of 72. *Correction (2026-12-12): measured with FFmpeg on its own; in 1.3.0 and 1.3.1 as installed, AV1 stays on the processor.*
- **Faster DTS on ARM**: DTS-HD MA decodes 19 to 22 % faster on arm64, bit-exact.
- **Faster seeks on Nvidia**: a seek starts 110 to 175 ms sooner. A standby FFmpeg keeps the card open, ready as soon as a title's page opens, and given back after 60 s without playback.
- **HDR too drops in size without a restart**: when the machine can no longer keep up with the conversion, playback moves to a lower definition without restarting FFmpeg, including for an HDR film brought to SDR, whose whole filter chain is rebuilt at the new size. On an N100 (2 cores, another encode started alongside): switch in 3.5 to 6.3 s instead of 6.4 to 8.5, and 2.9 to 3.1 s of waiting over 2 minutes of playback instead of 4.3 to 5.4.
- **Less memory per conversion on AMD and Intel**: in Vulkan, the decoder only reserves the pictures the film needs. A 4K conversion takes 25 to 38 % less memory on a Radeon (Forrest 617 → 416 MB, Odyssey HDR10 690 → 427 MB), with bit-identical pictures, checked on whole films.
- **Previews and offline copies like playback**: previews go through our tone mapping, HLG and Dolby Vision 5 included, twice as fast and with four times less processor. Offline copies are scaled down first, then go through our tone mapping and x264 tuned like playback: in HDR, 2.2 to 3.7 times faster, and better at the same size.
- **An offline copy's announced size is a ceiling**: a copy no longer goes above the rate of the chosen quality (6, 3 or 1.2 Mb/s for the picture). A picture that is already light enough is copied as it is only if its rate stays under that ceiling; before, it could go 25 % above it.
- **Dolby Vision 5 on Nvidia**: CUDA tone mapping reads the same table as Vulkan, 2.5 times cheaper, with an invisible difference.

### Fixed — 2026-12-11 (subtitles)

- **Styled ASS**: an ASS subtitle whose attached font is declared `font/ttf` lost its styles (sent as WebVTT). Libraries are analysed again once with the next version.

### Fixed — 2026-12-11 (systemd units and hard disks, audit V1 10.1 and 3.8)

- **Nvidia cards under the package**: with recent drivers (620), the unit refused the card, and no Nvidia conversion was found. The server and worker units now open the card under both its names.
- **Library read-only for the server**: deleting a film, dropping files or filing a download now say that the folder is read-only (`library_read_only`). Before: "internal error", "no folder online", or eight tries for nothing. The installation guide says how to open the folder (`ReadWritePaths=`).
- **Hard disks**: the optional SMART helper no longer wakes a sleeping disk, and its reads no longer look like I/O errors to the guardian.

### Improved — 2026-12-11 (music)

- **Faster music search**: tracks, albums and artists are found through a trigram index instead of a `LIKE` over the whole collection. On 48,000 tracks, 2 to 40 times faster depending on the text (migration 00074).

### Fixed — 2026-12-10 (remote workers)

- **Worker**: an update that failed is no longer requested again at every worker restart, which ended up blocking the update service. It is requested again after 6 h.

## [1.2.0] — 2026-12-10

Server-to-server links v2, separate compute machines, watching together, HDR in 10-bit HEVC, styled subtitles, richer search, 1.0 apps.

### Added — 2026-12-10 (remote workers, ADR 0020: unit and updates)

- **The worker installs with the package and updates itself**: `protoflix-worker.service` and `/etc/protoflix/worker.env` come with the package (and `install.sh`), without being enabled. The worker follows the version of its coordinator and installs it between two tasks, like the server. An update leaves the server stopped on a machine that is only a worker.

### Added — 2026-12-10 (remote workers, ADR 0020, step 3c)

- **Another machine can make the previews, the credits markers and the loudness**: `protoflix worker` with FFmpeg takes these tasks too. The server checks each result before keeping it (JPEG sheets with the expected layout, markers in the file, plausible measurements). `PROTOFLIX_REMOTE_JOBS` accepts `media.previews`, `media.markers` and `music.loudness`.

### Added — 2026-12-10 (remote workers, ADR 0020, step 3b)

- **Another machine can analyse the files**: `protoflix worker` with ffprobe takes the analysis of the libraries whose folders it can see, and sends each result back to the server, which records it. The server only accepts the files it has handed out, and refuses an analysis made by another version. `PROTOFLIX_REMOTE_JOBS` (`offline.convert`, `media.analyze`) leaves these tasks to the workers: the server no longer does them itself.

### Added — 2026-12-10 (remote workers, ADR 0020, step 3a)

- **Another machine can transcode the offline copies**: `protoflix worker` on a machine that sees the same files, enrolled in the administration (`/api/v1/admin/workers`, token shown once, revocable). The server opens its internal API with `PROTOFLIX_INTERNAL_ADDR`, always over TLS with a certificate made from its installation key, which the worker pins. The worker never opens the database: it sends the file back, and the server records it. Migration 00073.

### Security and added — 2026-12-10 (server-to-server links v2, ADR 0050 and 0052)

- **The secret of an invitation no longer travels**: whoever accepts sends a proof tied to their key and to their link (V1 audit, 6.1). **Breaking change**: a 1.1.x server can no longer accept an invitation from a 1.2 server, nor the reverse (`peer_outdated`, "the other server must be updated"). Links already made keep working.
- **Rendezvous tokens rotating every hour**, drawn for new links from a seed that only the two servers have (V1 audit, 6.2). Both servers must be up to date to find each other through protoflix.club.
- **Rendezvous over IPv6**: one socket for both families, one announcement per family, and the page shows the address seen over IPv6.
- **The server's own HTTPS for links** (`PROTOFLIX_FEDERATION_TLS_ADDR`, `PROTOFLIX_FEDERATION_TLS_PUBLIC`): a certificate made from the installation key, which the other server pins. The direct HTTPS link works without a domain or a proxy, through an open port or over IPv6.
- **Dead link reported**: a link silent for three days, in both directions, says so on its page, and its account receives a single notification (`federation.link_dead`).
- **Security review of the v2 links**: the token seed mixes in an X25519 key from the handshake (the code alone no longer gives it); a server's own HTTPS (`https+pin://`) and IP addresses accept only the pinned key, never an authority's certificate; every response is verified, even on a reused connection. A server from just before (without `meet_key`) must be updated.
- **Punched dead path seen in 20 s** instead of 2 min.
- **Rendezvous: nonce returned in "seen"**: a "seen" forged under the address of the rendezvous point is ignored. `pfmeet` must be updated before the servers.
- **Two punched paths opened at the same time between two servers**: both sides keep the same one (ranked by the connection's TLS), a path opened for one link serves the pending invitation to the same key, and the handshake is redone once if its path has just been replaced. Fixes `TestMeetingPointInvitation`, which failed once in six.
- **Link secrets sealed in the database**: the fingerprint of an invitation's secret and the links' seed go under the secrets key; a copy of the database is no longer enough to accept an invitation.
- **Fuzzing of the server-to-server links**: catalogue of a linked server read down to the database, invitation code, signatures, rendezvous packets, key succession; no input that breaks.
- **A pasted code no longer says whether a home address answers**: a response that does not come from the inviting server counts as an unreachable address, and the acceptance tries the rendezvous point.
- **Signed streamed responses between linked servers** (files, HLS, copies, images): an address that has changed hands can no longer answer in place of the linked server.
- **Links from before v2: agreed seed** at the first synchronisation (X25519 on a signed request); their rendezvous tokens are no longer computed from the plain headers.
- **Installation key rotation** (`protoflix key rotate`, ADR 0066): the old key signs the new one; linked servers and the notification relay follow it, and `/server/info` gives the chain (`key_history`) for the TV and the phone (their part is still to come).
- **More stable rendezvous**: a path punched over IPv6 is no longer replaced every 25 s by an IPv4 path, and a second invitation between two servers already linked goes through the path already open (trial at another household, 2026-12-10).

### Improved — 2026-12-10 (playback)

- **What devices do not show**: a device that receives a picture and shows nothing of it (sound only under the curtain) tells the server, which no longer sends it that picture. It goes through another card, another format or a transcode. Original case: the reference TV and the HEVC of the AMD card. The wait before reporting it goes from 12 s to 4 s once the film is in hand. Visible and erasable in the server's page (ADR 0065, migration 00068).
### Improved — 2026-12-10 (Mega-Debrid)

- **Only the links that Mega-Debrid serves go through it**: a link is unrestricted only if its host is in Mega-Debrid's list and available there; otherwise it is a normal download. Before, the server's fixed list also sent to the debrid service hosts that it does not take (Uptobox, Nitroflare) or that were down on its side. The list and the statuses are read again every hour.
- **The Downloads page shows the hosts that are unavailable** at Mega-Debrid right now, at the top of the page, and the form warns when the pasted link targets one (`GET /downloads/hosters`).
- **The Mega-Debrid module is no longer experimental** (1.2.0). It works with 1.1.1 servers, which simply do not read the hosts' status.

### Added — 2026-12-10 (synchronised playback, ADR 0064)

- **Watch together, each on their own device** (module `playback.together`, off by default): from Info in the web player, "Open a room" gives a code and a `/ensemble/CODE` link; relatives join it from their accounts. Pause, seek, resume and next episode apply to everyone; the room waits for whoever is loading and restarts 0.8 s later. Each player aligns itself on the server's clock: gap measured at around 30 ms locally. Nothing is kept: rooms live in memory, 16 devices at most. Also on the TV and the phone: a "Together" panel in the player, code to enter in Settings › Playback (TV) or Account (phone).

### Improved — 2026-12-10 (catalogue)

- **Search in Movies and Series**: the server searches itself (`GET /items?q=`, also on `/items/facets`), with the same rules as the general search and keeping filters, sorting and pages. The site no longer reads the whole catalogue in pages of 200 to find a title.
- **Richer search**: a fragment of the name finds a person ("ohans" finds Johansson); the search also shows the collections and genres found by their name, with the number of films and series of each genre (migration 00062).
- **Collections: missing films**: on a collection's page, a film that we do not have can be kept in "My wishes" (under My list, private to the account, `GET/PUT/DELETE /me/wishes`); a film that has arrived since leads to its page. For those who can download, a button starts the download search on its title and year (migration 00063).
- **Folder choice: the disks**: when adding a library, the explorer starts from the mounted disks and shares, with their name and size ("Films HD · 1.2 TB free of 4 TB"); on Linux, read from `/proc/self/mountinfo`, and /mnt or /media are no longer offered when a disk is mounted there; on Windows, the drives with their name.
- **Duplicate films: the card's copy**: a film that we have in two libraries is shown by its best picture, and at equal definition Dolby Vision now comes before HDR10 (also in the order of a title's versions). An administrator can choose by hand the copy that the lists show, from the film's page ("Show this one"), then return to the automatic choice (`PUT/DELETE /admin/items/{id}/card`, migration 00064).

## [1.1.1] — 2026-12-10

A corrective version: `.deb` and `.tar.gz` packages (amd64, arm64) and Docker image on `updates.protoflix.club`, signed, built from commit 100ff8c7 with Go 1.27, with the Android TV 0.2.18 and phone 0.3.15 apps.

### Improved — 2026-12-10 (transcodes)

- **Quick bench of the power modes**: the server itself measures what each card and the processor can hold, once and then at each change of hardware, driver or FFmpeg; a card's slots are capped at what it held. "Measure again" button in the administration; a playback that starts interrupts it. On a Pixel 6 (Tensor): 1 min 42 s, 3 4K viewers and 3 at 1080p on the chip.
- **Slots given back**: none is counted in excess on a shared video engine, hybrid transcodes included.

### Fixed — 2026-12-10

- **Old XviD AVI files**: the sound is no longer out of step with the picture on the TV and the phone (remux with the frames put back on time).
- **Automatic quality**: playback no longer restarts in a loop to go up to a quality it cannot hold.
- **A transcode no longer stops at start** because of its size limit.
- **TV 0.2.18 and phone 0.3.15**: the next episode comes at every end, even a transcoded one, and an unreadable file no longer makes one skip; "Continue watching" on the Android home screen follows chained episodes.

### Added — 2026-12-10

- **App updates between two server versions** (ADR 0063): a new signed TV or phone app can arrive through the update channel without waiting for the next server. When installed from the Play Store, the apps let the store update them.

## [1.1.0] — 2026-12-06

The second distributed version: `.deb` and `.tar.gz` packages (amd64, arm64) and Docker image on `updates.protoflix.club`, signed, built from commit 5ecbd73d with Go 1.27.4, with the Android TV 0.2.16 and phone 0.3.14 apps. It includes everything below, down to 1.0.0.

### Security — 2026-12-06 (dependencies, connections and accounts)

- **Go 1.27.4 and gorilla/websocket fixed**: no known vulnerability left in the dependencies (govulncheck).
- **Connections capped**, password verification queue bounded, update manifest signed with an expiry date.
- **Lost secrets key refused**, address headers refused to modules, TV channel logos filtered, history purged every day.
- **Server identity to be pinned by the apps**; the TV's proof holds for the network where it was made.
- **Passwords of at least eight characters**; two-factor authentication in account management.

### Improved — 2026-12-06 (transcodes: card slots, several cards, power modes)

The figures and their conditions are in `engine/ffmpeg/README.md`.

- **A transcode made by the card gives up its slot when it is ahead**, and the lightest one lends it to whoever is waiting: 12 viewers on the 8 slots of a 4 GB RTX 3050, with no waiting (laptop under Ubuntu, 4K films of 36 to 39 min, 20 min of playback each). **Not on Intel chips whose slot is a slice of video engine time, like the N100**: a transcode there keeps its slot to the end, as with 1.0.0. On an N100, lending the slot made viewers wait (670 to 1,150 s in all for 12 arrivals); without lending, 6 are served out of 12, with no waiting, the following ones refused on arrival, as with 1.0.0.
- **Several cards at once** (a dedicated card and the integrated card), each according to its speed; a transcode that is ahead can resume on the other card if it gives the same picture there.
- **Decoding on the processor for some of the films when the card is full** (hybrid), optional.
- **Power modes in the administration**: economy, moderate (the earlier settings, by default), maximum, or custom.
- **Joins between the parts of a transcode without a jump in picture or sound**; a part that does not start is retried instead of stopping playback.
- **Nvidia cards**: AV1, VP9 and MPEG-2 decoding; less card memory per 4K transcode, one more viewer on a 4 GB card.

### Improved — 2026-12-06 (our FFmpeg)

- **Faster tone-mapping filter on processors without AVX2 and on ARM**, same picture to the bit. On Zetta (Samsung 300E, i5-2450M), the server's whole command makes 30 s of Interstellar 4K HDR10 in 32.61 s instead of 34.84 s (−6.4%). On a Pixel 6, the filter alone runs 13% faster, and the 4K to 1080p downscale 23%.
- **10-bit SDR output for HEVC Main 10**, BT.2390 curve optional.
- **Tone mapping on cards places chroma correctly** (`chroma=1`): an intended change of picture. On an N100, the first 30 seconds of two 4K HDR10 films arrive 4 to 5% later: 4.16 to 4.18 s instead of 3.99 to 4.01 s, and 5.35 to 5.40 s instead of 5.08 to 5.12 s. Dolby Vision and SDR do not change, nor does the number of viewers.

### Improved — 2026-12-06 (TV 0.2.16 and phone 0.3.14 apps)

- **TV 0.2.16**: DTS-HD sound played by FFmpeg, immediate resume after a refused renewal.
- **Phone 0.3.14**: update confirmation from the app's screen, resume at the same place.

### Fixed — 2026-12-06

- **Fallback names in each person's language**: a season or an episode that neither the file nor the provider names, an account's own-library content in the administration views and the artist of compilations are no longer shown in French in an app set to English. The server keeps its names ("Saison 2", "Épisode 3", "Contenu privé", "Artistes variés") and says what they are (`untitled`, `private`, `various`); the web, the TV and the phone say them in their own language. Old apps show what they used to show.
- **Playback history (administration)**: the episode played is shown again under the series; the page was reading fields that the server does not send.

### Added — 2026-12-03

- **Images placed next to the files**: posters, backgrounds, logos, season posters and episode thumbnails are taken from the folders, with the names used by Kodi, Jellyfin and Plex (`poster.jpg`, `fanart.jpg`, `<film>-poster.jpg`, `season01-poster.jpg`, `<épisode>-thumb.jpg`…), without TMDB. They come before the provider's images, unless an administrator chooses otherwise, and follow the files at each scan. Details in `docs/media/naming.md` §5 bis.

## [1.0.0] — 2026-11-30

The first distributed version: `.deb` and `.tar.gz` packages (amd64, arm64) and Docker image on `updates.protoflix.club`, signed, with the Android TV 0.2.15 and phone 0.3.10 apps. It includes everything below.

### Improved — 2026-11-30 (transcoder: speed, processor, memory, formats read)

All the figures and their conditions are in `engine/ffmpeg/README.md`. The picture and sound do not change, unless stated: outputs identical to the bit.

- **AAC sound costs much less during playback**: at playback pace, 35% less processor on a Pixel 6, 44 to 48% on PC. The encoder's helper threads are used only when frames are waiting. The computation of the bands' cost and a filter of the psychoacoustic model move to vector instructions. Same sound to the byte.
- **Faster 10-bit HEVC decoding**: 40 to 47% less on ARM (Pixel 6, motion compensation in NEON), 13 to 19% on an N100 or an old i5, 4 to 10% on a Ryzen.
- **On machines with 4 decoding threads or more, an HEVC film is decoded by rows** when it allows it (WPP, read at analysis): transcode 6 to 7% faster, 11 to 12% less processor, first segment 13 to 17% sooner. Small machines keep the old mode, faster for them. The update reanalyses the libraries once, in the background (migration 00059).
- **x264's worst pictures are better**: it looks 20 frames ahead (`rc-lookahead`), which removes the quality dips in busy scenes.
- **Intel cards (N100 and neighbours)**: a transcode opens only one Vulkan device, no more useless QSV session, and loads only Intel's Vulkan drivers. 62 to 64 MB less per transcode, first segment 13 to 57 ms sooner, same encoded stream.
- **Processors without AVX2**: our HDR → SDR tone mapping has an SSE4.1 path, 21% faster and more precise. The 4K → 1080p downscale is done without zimg, 15 to 34% cheaper, with a very slightly better picture.
- **On a Pixel, sound alone goes on the big cores** when nothing else is running, and a small launcher (`protoflix-engine`) starts each transcode 250 to 300 ms faster.
- **More formats read**: TAK, Shorten, JPEG-LS and Targa return; added are DSD in `.dff`/`.wsd`, Sony ATRAC and MiniDisc, DTS and AC-3 in WAV, TV recordings (WTV, DVR-MS, TiVo, MythTV), RealMedia and RealVideo 6, Bink, Smacker, old QuickTime and AVI codecs, captures (Fraps, Lagarith, MagicYUV, TechSmith), CineForm, Dirac and a few subtitles. The libraries index these extensions, and `.rm`, `.rmvb`, `.vob`, `.asf`, `.divx`, `.ac3` or `.dts` too. The old decoders are fuzzed (93 targets, 4 defects fixed) and run confined.
- **Live television**: the server itself reads the HTTP and HLS streams (AES-128 included) and passes them to FFmpeg through a pipe; FFmpeg runs without a network.
- **FFmpeg built hardened** (stack protection, FORTIFY, CET/BTI, full RELRO), for a cost measured within the noise, and watched every day for its security fixes.

### Added — 2026-11-29 (forgotten password, ADR 0056)

- **A forgotten password is no longer a dead end.** "Forgot password?" on the sign-in page sends members to their administrator and the administrator to the server command, then asks for the code received.
- Management › Users: on an account, "Create a code" gives a single-use code, valid for 24 h, and a message to copy with its link.
- `protoflix account reset-password <email>`, on the server's machine (sudo, or `docker compose exec server`), without stopping it: a code valid for 30 min for the administrator who has forgotten their own.
- The new password closes all the account's sessions and erases its quick codes. Unknown codes count against the address, like a wrong password.
- The error for a wrong installation code says where to find it: the `setup-code` file in the data folder, no longer only the logs.

### Added — 2026-11-28 (rendezvous through protoflix.club and NAT punching, ADR 0052)

- **Two linked servers that neither can reach still connect**: no open port on the routers, or two servers under Docker. Each announces to `meet.protoflix.club` (UDP 7845) rendezvous tokens that say neither who it is nor to whom it is linked. Both learn each other's address, open their routers with a few probes, then connect directly in QUIC, encrypted and pinned by their keys. Films never go through protoflix.club. An invitation can also be accepted this way.
- "protoflix.club rendezvous" feature, off by default, on the links page (administrators). The page says when a link goes through there, and what to do when the routers do not let it through (`punch_failed`) or when the feature is off (`meet_off`).
- `cmd/pfmeet`: the small rendezvous point service, in memory, writing nothing. QUIC comes from `golang.org/x/net`, already a dependency: no new one.

### Fixed — 2026-11-28 (server-to-server links, real-world test on Pixel 6 and Docker, ADR 0050)

- **A copied title resumes where you left off**: started by watching it from the linked server, then copied, it resumes at the same point on this server, episode by episode for a series.
- A copy of an episode or season gets a proper name ("Tulsa King · S03E01"), and a received library shows the best tier of its titles.
- A film without identifiers (a server without TMDB) is recognised as the same film as another that has them, with the same title and year.
- A series button shows its real first episode, not always "S1 Ep. 1".
- Real-world test between the Pixel 6 and a server under Docker on Ubuntu: link, sharing in both directions, direct and transcoded playback, copy, unlinking all work. Results are in ADR 0050.
- Under Docker, a server no longer calls itself by its container name ("ProtoFlix (8d553ef5db71)") to other servers, on the network and in live TV. A `hostname:` set in compose is still honoured.
- A server no longer keeps the 127.0.0.1 address that a server under Docker gives for itself.
- A server that the other can reach only through its reverse connection learns that the link has been removed. It no longer asks for that connection endlessly.
- Refusals between linked servers are in the logs on both sides.
- An invitation that gives only the address of its own machine now advises reversing the roles. Under Docker, the invitation screen says to add the machine's address (local network or VPN).
- The Dockerfile builds FFmpeg again: meson was missing, and it now takes the same packages as the `.deb` packages. The guide says that `docker-buildx` is needed on Debian and Ubuntu.

### Added — 2026-11-28 (update publication, ADR 0027)

- **A real update source**: `https://updates.protoflix.club`, static files on the project's OVH server. The signed manifest of the latest version, its `.deb` and `.tar.gz` packages (amd64, arm64) and the FFmpeg sources will be published there by `deploy/package/publish.sh <version>` (`docs/operations/publishing.md`). No version is published there yet.
- **The Docker image served from the same place**, without a registry daemon: `protoflix-release image` writes the image as files, and Caddy serves them like a read-only registry (`updates.protoflix.club/protoflix:latest`). Tested: pulling by tag and by digest, amd64 and arm64, through the guide's Caddy configuration.
- **A release key certified by the project's root key**, the same one as for modules: the root signs the list of release keys (`keys.json`). The release key can be replaced without a new build, and a stolen key can be revoked, even if a binary carries it. The root service and the agent recheck the list, and refuse a list older than the last one seen.
- **Under Docker, the whole image updates**: given the Docker socket (the line is in `compose.yaml`), the agent pulls the version's image by the digest that the release signs, recreates the server's container on it with everything it had, then its own. The image's system, its VA drivers and the agent therefore change too. If the server does not respond in the new version, the old container returns with the previous database. Without the socket, the agent still installs into the volume, as before. Tested in Docker, capped, with a trial source and registry: from 1.0.0 to 1.1.0 in 10 s after the click, server and agent on the new image; the version holds after a restart and a `docker compose up -d`; a 1.2.0 that does not start rolls back to 1.1.0 in a few seconds, database kept. Also tested on a real Linux (Ubuntu 26.04, Docker 29.1): same result, after one fix. This Docker accepts the API only from 1.44, and the agent now negotiates the version with it.
- Under Docker without the socket, a version that exists only as an image says so (`update_needs_socket`), and the administration screen explains what to do, instead of "nothing for this machine". The agent writes in its log why it cannot use a socket it was given.
- `compose.yaml` now pulls the published image; `compose.build.yaml` builds it from the repository. The Dockerfile builds the interface and the server on the machine's platform (the server cross-compiled), and a release takes the FFmpeg from the packages: an arm64 image builds without compiling FFmpeg under emulation.

### Added — 2026-11-28 (YouTube Music in the Music page, ADR 0051)

- **A "YouTube Music" tab in Music**, for administrators when the module is running: a search (tracks, albums, artists, playlists) and a home page drawn from what the YouTube account listens to — its history first, then its liked tracks — and from albums played on the server: "For you" (the radios of your artists), "Recently played on YouTube", "New from your artists", "Artists to discover", "The best of …", your playlists and your liked tracks.
- **Album, artist and playlist pages** from YouTube Music, including the account's private playlists.
- **Playing a track downloads it, then plays it as soon as it is there** (6 s with Premium on the Pixel); displaying downloads nothing. "Add to my music" and "Add all" download without playing.
- **Tracks play one after another**: started from a row or a playlist, a track is followed by the next ones, each prepared while the previous one plays. Only the track you start enters the library: the following ones are transient, kept apart and deleted a month after their last play; "Add to my music" keeps one.
- **Never the same track twice**: a track already in the library (the same video, or the same artist, album, number and title) is not filed a second time; the download leads to the one that is there.
- A YouTube video, which has no album, arrives with its thumbnail as cover art, cropped square.
- "From YouTube" in "My music": the albums that arrived through the module. The module's downloads carry `origin: "youtube"`.
- **Proper names for videos**: "Ren X Chinchilla - Chalk Outlines (Official Lyrics Video)" arrives as "Chalk Outlines (feat. Chinchilla)" by Ren. A live version, remix or cover keeps its mention.
- **A live version is no longer taken for a duplicate**: the same artist and title count as the same track only if their durations are within 5 s. The first tracks that came from YouTube, which carried their video only in their comment, are recognised by it.
- **YouTube Music for accounts that can download**, not only administrators (never a child account). They are invited to it: search, public pages, playback and adding, and suggestions drawn from what they listen to here, without seeing anything of the module's YouTube account.
- **No more videos that are not music**: the YouTube account's history, liked tracks and playlists contain all its videos (games, vlogs…). The module (1.0.1) keeps only what YouTube Music recognises as music: a track no longer leads into a game video.
- **More varied and more accurate suggestions** (module 1.0.2): a track now appears only once on the YouTube home page, even under another video (a single and its album track); "For you" starts from six artists rather than four, from one of their tracks picked at random each time, no longer suggests your own tracks or those already in the library, and no more than one track per artist you already listen to (two for the others); "The best of" changes artist from one time to the next; the account's playlists that contain no music (game videos…) are no longer shown.
- **Each user their own YouTube account** (module 1.0.9, ADR 0059): in music, "Link my YouTube account" links your own account, by a code, for suggestions drawn from your history, liked tracks and playlists, which only you see. The sound still goes through the server's account (Premium), and nothing is written to yours. The server's account now gives its tastes only to the administrator who connected it, and no longer to everyone; a "Liked tracks" download takes those of whoever starts it.
- **Link your YouTube account from the phone** (app 0.3.9): in Music → YouTube Music, as on the site; "Open the Google page" opens google.com/device in the phone's browser, and the code stays displayed in the app.
- **And from the TV** (0.2.15): "Link my YouTube account" at the top of YouTube Music shows the code in large type and a QR code to google.com/device, to scan with your phone; the TV updates by itself once the code is entered.
- **Safer YouTube Music** (module 1.0.8, V1 audit zone 4): the module itself refuses this machine and the local network, and follows only https addresses of YouTube and Google; the YouTube account connection is sealed by the server, unreadable by another module; each account has its own home page (a guest no longer sees another's); the decryption of the YouTube player stops after 60 s or 384 MiB; audio addresses no longer appear in errors. The server accepts only images and links from YouTube from the module, and prepares no more than 4 transient tracks at a time.
- **The YouTube Music home page arrives at once** (module 1.0.7): it was redrawn as soon as an album was played here or a track kept, which meant a 14 s wait on the Pixel. The last home page is served immediately, and the next is drawn behind it when it is more than 30 min old or your artists have changed; the module draws one as soon as it starts. "Refresh" redraws it immediately.
- **The YouTube account is no longer in the left bar**: its setting (connection by code) is on the module's page, in the administration. A module can put its settings there (`settings` slot), never in the menu.
- **A module can draw its icons** (ADR 0058): a simple path, checked by the server, which the site draws like its own icons; apps that do not know this yet keep the icon from the list. YouTube Music (module 1.0.6) takes a disc, and is no longer confused with Music in the bar.
- **The account's playlists keep their name** when opened (module 1.0.5): the YouTube page did not always give it.
- **The YouTube radio of a track** for the future music player (module 1.0.4, ADR 0057): what YouTube Music plays after a track, nothing but music, from its video or, for a track from elsewhere, from its artist and title (searched on YouTube Music, within 5 s). The module also says which playlists the account created: they will play on their own, the others will be followed by the radio.
- **Proper names also in "Recently played"**, liked tracks and the account's playlists (module 1.0.3): "The Big Push - Wade in the water" becomes "Wade in the water" there, as in the library.
- **A track played three times joins the library by itself**: a transient track played a third time within the month is downloaded into the music for the person listening, as with "Add to my music". The others stay transient.
- **A transient YouTube track appears in the current plays** in the administration: who is listening, on which device, with its image and artist. It disappears when it ends, at the next track or when the device starts something else; it can be stopped from there.
- **A download whose file has since been deleted is greyed out** in Downloads ("File deleted") and opens nothing; the API says so with `work.gone`.

### Added — 2026-11-28 (server-to-server links, ADR 0050)

- **Two ProtoFlix servers can link up**: from "Server-to-server links" (account menu), you create an invitation code that you give to someone on another server; they paste it on theirs, and the two servers recognise each other by their key. The code works once, for 7 days. No link exists without this, and a server can have as many as it wants.
- **You choose what you share**, by library or by film or series, at three levels: see the entries, play them, copy them. Nothing is shared when the link is created. Administrators make links; they can allow other accounts to.
- **What another server shares arrives in the catalogue** of the one that receives it: search, home page, entries and "Continue watching", for the account that accepted the link. Playback goes through its server; the server that holds the film transcodes it if needed, within the limits it sets (simultaneous plays, transcoding allowed or not).
- **"Copy to my server"** on the page of a received title, when the server that holds it has allowed it: the files arrive in a chosen library, checked, filed as `Title (Year)/`. Otherwise that server refuses the copy.
- Removing a link, from either side, immediately withdraws what it brought; suspending it pauses it. No key or secret passes through an address or a log: every request between servers is signed.
- **Simpler to use**: the invitation is a short message to send as is, and the other person pastes the whole message. Before creating the code, the page says whether your server is reachable from the Internet, and what to do if it is not.
- **You can see where a title comes from**: a badge with the person's name on the poster, a "Shared by …" row per link on the home page, and a "This server / Shared by …" choice on Films and Series.
- **"Share with a linked server"** on the page of a film or series; you also choose which household accounts see a link, and which accounts can create one.
- Copies appear in **Downloads**, with their progress, and a notification says when they have arrived.
- Less traffic: a server rereads what is shared with it without receiving anything when nothing has changed, and transcoded video passes through without waiting to be written to disk.
- **Without an open port on your router**: a server that cannot be reached from outside still shares, as soon as the other is reachable. It keeps connections open towards the other server, which goes through them. It is enough that it is the one that accepts the invitation, which the page advises.
- Server-to-server links: **copy from the phone** a shared title whose copy is allowed ("Copy to my server", then the library); on the TV, the page of a duplicated film offers to go to its other copies ("Also shared by …").
- Server-to-server links: copy **a season or a single episode** of a shared series, not only the whole series.
- Server-to-server links: one address can no longer flood the routes between servers (200 requests per second before any check); the reverse connection no longer exceeds 16 connections per link; a link removed by the other side comes back if the other server recognises it again (after a restored backup), by itself within an hour at most or at once with "Retry".
- **"Linking two servers" guide** (`docs/operations/federation.md`, also on the site): inviting and accepting, who must accept when a router has no open port, VPN and Docker, sharing, receiving, and what to do for each error message.
- **Link security** (continuing the review): removing a share, suspending or removing a link also cuts a file being sent; copies count towards simultaneous plays; a linked server can no longer send an oversized catalogue or start a copy larger than the free space; what a link brings is no longer seen when its owner loses the right to link; copying a received title respects the account's age limit; the reverse connection is signed.
- **Link security** (review): an unknown server can no longer block another's links by filling its nonce cache; an error not signed by the linked server (an address taken over by another device, a third party on the path) no longer removes the link; a skewed clock says so (`clock_skew`); no redirect is followed, and a link address cannot target this machine or link-local (`PROTOFLIX_FEDERATION_LOOPBACK=true` for two servers side by side).
- **Large libraries**: the shared catalogue is split into pages of about 500 titles, each written separately, and a reread writes only what changed. For 10,000 films and 3,000 episodes: a reread in 0.7 s instead of 77 s, and the database is no longer held for more than 3 s at a stretch, instead of 18. Duplicates are searched for in the background, no longer when displaying lists. Migration 00051.
- **Keep a received title on your phone**, when the server that shares it allows copying: it is kept as is, relayed by your server. Playback only: refused, with the reason (`federation_copy_denied`).
- **A link's bitrate cap chooses the quality**: a film heavier than the share of the cap is transcoded by the server that shares it, instead of stuttering. Before, it went out as is and stalled on the cap.
- **A duplicate film is shown only once**: if you already have it, or if two linked servers share it, lists, the home page and search show it once. Yours comes first, otherwise the one from the link that allows the most (copy, then play, then see). Its page says where else it is found ("Also shared by Bruno"), and the list of a specific link shows everything it brings. Two titles are the same film if they have a TMDb or IMDb identifier in common or, without identifiers, the same title and year.
- A copy keeps the original file's date: it enters the library at once, instead of waiting two minutes.
- A received title has its thumbnails in the seek bar, made by the server that shares it: each sheet is fetched once, on first request, then stays in the cache.
- Fixed: a film analysed after a linked server had read the shares never reached it, because the catalogue's fingerprint did not change.
- A received title keeps its chapters and what can be skipped (credits, recap): the player offers them as for your own title. It no longer has subtitle search: its tracks are chosen by the server that shares it (`shared_by_link`).
- **State of each link**: the page says how your server reached the other (its address, or the connection it keeps open), whether it keeps a connection of its own at the other end, and since when the other has not responded.
- An administrator cannot delete on their own server a film that a linked server shares: they remove it over there (`shared_by_link`). The phone no longer offers it. The TV says, on the page of a received title, who shares it.
- **Through VPN and under Docker**: an invitation carries the server's VPN address (Tailscale, WireGuard…), and the page says it is reachable that way. Under Docker, where the host's VPN is not visible, the page says so and offers to add the address to the invitation. An unreachable address now holds up the next one for only 5 s. The deployment guide gives the nginx setting for the reverse connection.
- **Bitrate cap per link**: what the other server can draw from your connection, plays and copies together (no limit by default). Migration 00050.
- On the TV and the phone, a poster received from a linked server carries the name of who shares it, as on the web.
- Copies requested from linked servers are also tracked in the links page, and in the downloads page even when that module is off.

### Fixed — 2026-11-28 (module page buttons, downloads on another disk)

- **Buttons on module pages did nothing in the site**: it did not tell the server which client the action came from, and the server refused it. The TV and phone apps already did.
- Opened over http on the local network, at an address like `http://192.168.1.10:8097`, the site crashed before even sending the action: the browser provides `crypto.randomUUID` only to https pages and localhost.
- **A module download (BitTorrent, YouTube Music) failed when the module's folder and the downloads are on two different disks**: the file is now copied across. A server error while resuming it is retried, instead of being reported as "no readable file".

### Added — 2026-11-27 (YouTube Music module, ADR 0049)

- **A YouTube Music link pasted into downloads** (a track, an album, a playlist), or that of a YouTube video or playlist, becomes music in the library: each track arrives in Opus, tagged (artist, album, number, year) with its album's cover art, filed as `Artist/Album/NN - Title.opus`. It needs the new `downloads.ytmusic` module, from the official repository, experimental.
- **Without an account**, at about 128 kb/s, with a few seconds' wait per track; **with a YouTube Premium account**, at 256 kb/s and no wait. The account is connected from the administrators' "YouTube Music" page, by a code to enter at google.com/device, with no password or file to hand over.
- The module presents itself to YouTube as its TV and web apps, which YouTube's terms forbid: YouTube may block it at any time.
- On the server side, the code that takes over the BitTorrent module's files also serves this one: the same checks on sizes and paths, nothing is trusted from the module.
### Fixed — 2026-11-20 (TV app 0.2.3: a film the TV cannot play, music under a film)

- **A film that a TV says it can play, but does not,** is now requested transcoded from the server, in the same place: on a picture or sound decoder error, and when the TV has received several seconds of film without showing a frame after 12 seconds. Seen at a relative's home: a Xiaomi TV stayed without picture on 4K HEVC 10-bit HDR10 films. What failed is reported to the server (`error` in the playback report), which keeps it in the playback history.
- **Music gives way**: it now takes Android's audio focus, and pauses when a film, YouTube or a cast to the TV takes the sound.
- Version 0.2.3 of the TV app is published by the server: TVs offer it at their next start.

### Added — 2026-11-11 (TV app: a film being downloaded, ADR 0048)

- A film or episode still being downloaded shows a ring on its card that fills up, with the downloaded percentage in the centre and "Downloading" below: grids, home, episodes.
- Its page shows the same ring, and when it can be watched without waiting: "Watch now", "in N min", or paused. It can be started like an available film.
- The "Quality and playback" panel explains playback of a file being downloaded, and a position brought back to what has arrived ("Not downloaded yet: playing at N min").
- The percentage moves on its own: the page updates every 5 seconds and the cards shown every 10, until the film has arrived. Before, you had to leave the page and come back.

### Fixed and improved — 2026-11-11 (TV app: player, exit, music)

- **Leaving the app**: pressing Back twice quits it again. Compose took the key to move the focus, and the app lost track of its activity behind the account-language context.
- **Resuming without fast-forward**: a resume starts under the curtain, on the key frame before it, paused, then plays. The TV no longer runs through the frames at full speed up to the resume point. The curtain waits until playback really starts.
- **Restart from the beginning**: when a film resumes part-way, a bubble offers it for 15 seconds (OK accepts), and a button in the controls allows it.
- **Player controls**: the name of the button that has focus is shown. The current time and the end time are at the top right. Up, down or OK open the controls on Play/Pause; a jump left or right opens them on the timeline.
- **Music**: the app no longer stops a few seconds after a track starts (the remote read the player from the wrong thread). The Music page opens with focus on what is playing or on an album, not on the menu, and the card that has focus is no longer cut off.

### Added — 2026-11-11 (watching a film while it downloads)

- **A film enters the catalogue as soon as its download starts** (ADR 0048): direct or through a debrid service, from its first 8 MB, recognised by its name (or by the TMDB number given), with "Downloading · 34% · watch now" (or "in 6 min") on its page. It can be watched while it arrives: the server reads it as it goes, and a jump beyond what has arrived restarts from the last safe point.
- **At the end, it is the same film**: it moves into its place in the library with its playback resume, with no duplicate. A failed or deleted download removes it.
- Only formats that can be read as a stream (MKV, WebM, MPEG-TS, "faststart" MP4); the others, archives and repositories arrive at the end, as before. The TV and the phone still show these films without their arrival state.

### Added — 2026-11-11 (HDR kept for HDR screens)

- **A transcoded HDR film stays HDR on an HDR screen.** When the picture has to be transcoded, for example to fit a connection's bitrate, a TV, phone or Safari that displays HDR10 and plays 10-bit HEVC now receives HEVC Main 10 in HDR10, and no longer a picture brought down to SDR. Colours, mastering and light levels are kept. For now on a server with an Intel or AMD card (VAAPI), which does the whole chain; elsewhere, tones are mapped as before.
- **HEVC instead of H.264** when the server has an Intel or AMD card that does it and the device plays it (Android TV, phone, Safari). At equal bitrate, the picture is better on every scene measured, up to 1.6 VMAF points on average and 3.5 on the worst frames. On a slow connection, the picture stays larger.
- **On a limited connection, a much sharper picture**: the server keeps 1080p down to a limit of 3 Mb/s, then 720p down to 1.5 Mb/s, instead of dropping to 480p from 4 Mb/s and 360p under 2 Mb/s. Measured in VMAF on 7 scenes: 6 points better on average at 3 Mb/s, 10 at 1.5 Mb/s.
- **"Boosted voice" option** on the Account page: when the server downmixes 5.1 or 7.1 sound to stereo, dialogue is 3 dB louder than the rest. It follows the account from one device to another.
- **Dolby Vision profile 5 films are transcoded**: before, they played only on a Dolby Vision device, and elsewhere they were refused rather than shown green and purple. ProtoFlix's tone filter reshapes them like libplacebo (mpv's engine), for the same picture. On a server that does tone mapping on the processor; not on the Pixel.
- **HDR transcoded to SDR: less dark, more accurate pictures.** White follows each scene's peak, measured on the fly, instead of the peak announced for the whole film. Scenes no longer come out dull, and the picture gets much closer to libplacebo's (mpv's engine): 37 dB PSNR instead of 27. On a server that does tone mapping on the processor; not on the Pixel.
- **HLG films transcoded 3.8 times faster**, for the same picture: ProtoFlix's tone filter now reads HLG, which used to go through a slow filter chain.
- **ProtoFlix's tone filter** is faster than Jellyfin's on Intel (16 to 34%) and on AMD (30 to 36%), for the same picture.

### Added — 2026-11-11 (archives: extraction during download, and much faster)

- **A ZIP or RAR archive is extracted while it downloads** (ADR 0035, §7): each file comes out as soon as its bytes have arrived, and is analysed right away. Nothing is filed before the end: the whole archive has the last word, then everything enters the library at once. A "streamed" ZIP is also handled when it is compressed; 7z is not read.
- **No more copy at the end**: an archive file is extracted into a hidden `.protoflix` folder of its library, then enters it by a simple link. On a server where the arrival folder and the library are two mounts of the same disk, each file used to be copied in full.
- **The modules channel carries bytes in binary** when both sides support it: ten times faster than base64 in JSON. RAR Archives module 1.2.0.
- The server log gives the time of each archive file: extraction, analysis, filing.

### Added — 2026-11-10 (RAR archives)

- **"RAR Archives" module** (`downloads.archives.more`, ADR 0035, §6), to install from the repository, experimental. With the Archives module, a download that arrives as RAR (versions 1.5 to 5) is opened, and only its video and audio files go into the library, checked like those of a ZIP; an album in RAR is filed `Artist/Album` like a ZIP (ADR 0036, §3 bis).
- **The module writes nothing**: with no network, database or key, it reads the archive through the server and hands the files back, which the server writes itself within the ZIP limits (size, number of files, bombs, disk space). A single dependency, `rardecode`, in the module only.
- Refused: encrypted RARs, multi-part RARs (`.part2.rar`, `.r00`). 7z is not supported (too many dependencies for a rare format).

### Added — 2026-11-10 (playing on the TV and controlling it from the phone)

- **"Play on TV"** (ADR 0044): from a film or episode page, or from the phone's player, you choose a TV where ProtoFlix is running and playback starts there. From the page, the TV resumes where its account had stopped; from the player, where the phone had got to, and the phone's player closes. Tried on the reference TV and the Pixel 9 Pro: Interstellar starts on the TV in a few seconds, at the right place.
- **The phone as a remote control**: what the TV is playing, live (title, position, playing or paused); play and pause, ±10/30 s, the progress bar, next and previous episode, audio and subtitle tracks, the TV's volume, and as a fallback the arrows, OK, Back and Home (within ProtoFlix). A bar at the bottom of the app follows the TV being controlled. On the TV, a discreet banner says who is controlling it.
- **Everything goes through the server**, also away from home: the TV announces itself, and commands reach it alone through the event stream (`/api/v1/remote/…`, migration 00044). The account signed in on the TV controls it without asking; another account on the server must be accepted once on the TV ("Accept / Refuse"), and can be removed in its settings.
- **The TV stays reachable with ProtoFlix closed**: a service starts with it. For a cast to open ProtoFlix from Android's home screen, the TV must allow it to "display over other apps" (Settings > ProtoFlix account); without that, the phone says to open ProtoFlix first. From ProtoFlix's screensaver, the cast opens it without permission. No Google Cast.

### Added — 2026-11-10 (TV screensaver, server side)

- **"Screensaver" module** (`screensaver`, ADR 0043), off by default. For each account it renders the scene the TV draws (`GET /api/v1/screensaver/scene?client=tv`): up to 60 background images of the films and series the person may see, age limit included, shuffled and kept in the same order for an hour; the clock and night-sleep settings; and bubbles. Module off: 404 `module_disabled`, and the TV keeps the system screensaver.
- **Bubbles**: "Tonight on ProtoFlix" (the next episode to watch and the latest additions); **weather** from Open-Meteo, with no account: the city is located once, then only coordinates rounded to a tenth of a degree are sent, and the response is kept for 15 minutes; **Home Assistant**: the chosen entities, with a label if wanted, formatted by the server ("1.2 kW", "At home"), and a tasks bubble for each `todo.*` list. Home Assistant is read only while a TV asks for the scene, at most every 30 s; its token is a secret that never leaves the server. The module can reach Home Assistant's address even if local, and that address only. A failing connector removes its bubble, without breaking the scene.
- **Private photos as background**, optional: those of the person signed in on the TV, alone or alternating with the films. Off by default.

### Added — 2026-11-10 (TV screensaver, TV side)

- **Screensaver on the TV** (ADR 0043). The background images of films and series scroll by, heavily darkened, desaturated and vignetted, with a slow fade. In the foreground: an analogue clock, the time in large type and the date, and information bubbles. To avoid burn-in, everything shifts every minute and the clock changes side every hour. At night, it is darker still.
- **Launch**: in the app after a few minutes without a key press, never during a film or a channel; and as the Android TV system screensaver, to be chosen in the TV's settings. A preview is in Settings > Display.
- **Music**: it now lets the screen go to sleep. The screensaver shows what is playing.
- The scene comes from the server's `screensaver` module (`GET /api/v1/screensaver/scene`, contract in `api/screensaver/`). Without this module, the preview and the system screensaver take the library's backgrounds, and the app does not go to sleep on its own.

### Improved — 2026-11-10 (TV: fewer transcodes, sound in sync)

- **Image subtitles drawn by the TV.** A PGS, DVB or DVD subtitle chosen in a film sent as is stays in the file: the TV decodes it and draws it over the picture itself, instead of the server transcoding the whole film to burn it in. Forrest Gump in 4K HDR now plays without transcoding with its Blu-ray subtitles. Only an app that declares it (`capabilities.subtitles`) benefits; an older one keeps the burn-in.
- **The TV's DTS and TrueHD decoders repaired.** The published version of the app did not load FFmpeg's decoders (a function called by the native code was removed at build time): every DTS film was transcoded by the server. Interstellar now plays as is.
- **Sound and picture in sync.** The TV's player switches to tunnel mode when the TV allows it: the TV itself aligns the picture with the sound it actually plays. Measured by filming the TV (flash and beep), the sound moved closer to its picture by 53 to 64 ms. An "Audio sync" setting in the tracks panel, in 25 ms steps and kept by the TV, further compensates for a slow soundbar.

### Changed — 2026-11-10 (the project's domain: protoflix.club)

- The official modules repository is now `https://modules.protoflix.club`. The signed files have not changed; the old address `modules.klarvi.fr` still serves the same repository while installed servers take up this version.
- The notifications relay is online at `https://push.protoflix.club`. A server uses it with `PROTOFLIX_PUSH_RELAY=https://push.protoflix.club`: its phones then receive notifications immediately, through Firebase.
- The modules submission service will take the address `soumettre.modules.protoflix.club`.

### Fixed — 2026-11-09 (TV app icons)

- Four TV app icons were badly drawn: Delete, Checked circle and Image lost part of their drawing outside the frame, and Zap was written in a notation that not all readers understand. "trash-2" now shows a bin, as on the site, and no longer the Delete key.

### Improved — 2026-11-09 (faster transcoding, HDR tone mapping on the Intel iGPU)

- **HDR tone mapping on the Intel iGPU.** With an Intel iGPU, HDR10 tone mapping is now computed on the card, when the film describes its mastering display. On a UHD 750, 30 s of 4K HDR transcode in about 4.5 s instead of 14 to 17 s, with almost no processor use. Start-up drops to 0.5 s and seeks to under a second, twice as good as Jellyfin on the same machine. Brightness is corrected to match that of the processor table.
- **On the processor.** x264 has lighter settings (17% faster, negligible quality difference), the picture is scaled by `zscale` instead of `scale`, and the tone table works in floating point. A 4K to 1080p transcode is about 25% faster than before.
- The measurements against Jellyfin and Emby are in `docs/testing/benchmarks/ovh-protoflix-jellyfin-emby.md`. In HDR without a graphics card, ProtoFlix is still slower than Jellyfin.

### Added — 2026-11-09 (migration from Emby)

- The migration now accepts Emby as a source, besides Jellyfin. It was tried against a real Emby 4.10.2: films found by their path, and for each account, watched films, positions and favourites imported. A second import changes nothing. The web interface still offers only Jellyfin; the API takes `"source": "emby"`.
- The same series of trials validated the migration from Jellyfin 12.4: each account that has its equivalent in ProtoFlix gets back what it had watched, its positions and its favourites. An account with no equivalent is left aside.

### Changed — 2026-11-09 (FFmpeg 5.1 is enough: Debian 12)

- ProtoFlix now works with FFmpeg 5.1, the one in Debian 12, instead of 6.1 minimum. The package accepts this FFmpeg, and the VAAPI chain works there with the distribution's FFmpeg and Intel driver.
- Before FFmpeg 6.0, the engine cannot read the file the server opens for it: it reopens it through `/dev/fd/3`, and only media file formats are allowed. A booby-trapped playlist therefore cannot make it read other files. Under Landlock, the launcher only lets it read that one file again.
- Before FFmpeg 6.1, a transcode does not get a head start at the beginning: it works as fast as it can, and is paused when it is too far ahead of the player.
- The engine's whole test suite passes under FFmpeg 5.1 and 7.1. The package has not yet been installed on a clean Debian 12, and Ubuntu 22.04 (FFmpeg 4.4) is still refused.

### Fixed — 2026-11-09 (oversaturated colours in HDR under FFmpeg 7.1)

- Under FFmpeg 7.1, the one in Debian 13, HDR transcoding without a tone table (HLG, unknown film peak, previews) rendered some very saturated colours wrongly: a vivid blue came out almost black. These colours are now brought back to the edge of the gamut before the last step, as newer versions already did. The chain slows down by about 15%.

### Added — 2026-11-09 (VAAPI acceleration: Intel and AMD graphics)

- The server now uses the graphics part built into Intel and AMD processors, the most common on a home server, through VAAPI. It decodes H.264 and HEVC (10-bit included), scales the picture and encodes it in H.264, with almost no processor use. HDR tone mapping stays on the processor, as with Nvidia, but scaling is done on the card beforehand.
- At start-up, each card found in `/dev/dri` is tried on a few frames. If a trial fails, transcoding stays on the processor. The card's VAAPI driver is needed: `intel-media-va-driver-non-free` for Intel, `mesa-va-drivers` for AMD. The service user must be in the `render` group, which the package already does.
- Measured on an Intel UHD 750: six 4K to 1080p transcodes hold together in real time. The limit is set at four (`docs/testing/benchmarks/vaapi-intel-uhd750.md`). Radeon cards have not yet been tried on real hardware.

### Added — 2026-11-09 (Playback Doctor and Welcome for relatives)

- Two new built-in modules, off by default, in Modules > System (ADR 0040).
- **Playback Doctor**: during playback, Info then "Why is it stuttering?" says whether playback is smooth, how many times and for how long it waited, and where the problem comes from: network too slow, server not transcoding fast enough, device struggling, hardware acceleration that gave up. Each finding has its remedy, and the reasons for the playback plan are added to it. Current playbacks and the administration history also have their diagnosis. When on, the module keeps a summary of each playback's measurements (received bitrate, buffer, transcode speed, waits while the transcode was behind), at most one write per minute.
- **Welcome for relatives**: an invitation is shared with a QR code and a ready-to-send message, using the server's public address and a welcome note, both set in the module. The invitee sees this note, then arrives on `/bienvenue`: there they measure their connection ("Full HD plays without trouble…") and follow a guide for their Android TV, phone, computer or another device. The measured bitrate appears under their name on the accounts page.
- Server: `GET /api/v1/playback/sessions/{id}/diagnosis`, `GET /api/v1/welcome`, `POST /api/v1/me/welcome/speed`, `GET /api/v1/admin/welcome/checks`; viewing an invitation adds `welcome`. Migration 00043 (`playback_health`, `welcome_checks`).
- Neither the TV nor the phone has either of them yet.

### Added — 2026-11-09 (mobile app: music)

- A "Music" tab in the phone app, when the server has music: recently played, account lists, albums, artists. Music continues with the screen off, with its controls in the notification, on the lock screen and on the headset buttons; a bar above the tabs says what is playing. Search also finds artists, albums and tracks. Built and verified on the server side, not yet tried on a phone.

### Added — 2026-11-08 (mobile app: update from the server)

- The phone app updates from its server, like the TV's: the server package carries it, a dot on the account button signals a new version, "Update" downloads it and Android asks for confirmation. App version 0.2.0.
- Server: `GET /api/v1/clients/android-mobile` and `/apk`; `deploy/package/build.sh` adds the phone's APK with `PROTOFLIX_MOBILE_APK_DIR`.
- The optimised version of the app was failing to build again since the QR code scanner was added (fragment 1.0 refused by lint): fixed.

### Added — 2026-11-08 (mobile app: module screens)

- Modules are shown in the phone app as on the TV and the site: a tab in the bottom bar, a row on the home page, a section and a button on a title's page. A module that says nothing about phones shows there what it shows the site; in the module's page, "In the apps" now has a "Phones" line. Tried on the Pixel 9 Pro with the demo module: counter, note written through a form, confirmation before deleting, module images.
- Server: the `mobile` client of surfaces (ADR 0030).
- The phone's player has a button for each module that speaks about the moment being played, like the TV's panel. Verified through the API, not yet on a phone.
### Fixed — 2026-11-08 (module pages after an action)

- After an action, another page of the same module could still show its old content during its refresh delay: a note kept from the "New note" page did not appear straight away on the main page that opened next. An action now clears the cache of every page of its module, on the site, the TV and the phone.

### Added — 2026-11-08 (mobile app: QR code sign-in)

- Connect a phone without typing an address or a password: on the web, account, "Connected devices", "Connect a phone" shows a QR code; in the app, "Scan a QR code" reads it, and the phone ends up signed in to that server with that account. The code is valid for 2 minutes and works once; the web renews it and says which phone connected. An expired or already used code is refused with a message that says to show a new one.
- Server: `POST /api/v1/me/sign-in-links`, `GET /api/v1/me/sign-in-links/{id}`, `POST /api/v1/auth/sign-in-links/redeem`; error codes `sign_in_link_expired` and `sign_in_link_used`.
- Android: the Google Play services scanner (`play-services-code-scanner`), with no camera permission.

### Added — 2026-11-08 (mobile app: offline)

- Keep a film or an episode on the phone to watch it without a network: "Download" on its page, with a choice of the original quality (the file as it is, if the phone can play it) or a 1080p, 720p or 480p transcode, with the expected size. The download goes through Android's download manager and resumes after an interruption. The offline copies are in an "On this device" row on the home page; without a network, the home page shows only those.
- What is watched without a network reaches the server when the network returns: position, episode watched, history.
- Server: `/api/v1/me/offline` (request, follow, download with Range, remove a copy; send progress) and the `offline.convert` task. New right "Keep titles on your phone" in the accounts (web), off by default except for administrators. Migration 42.
- The app's tab bar scrolls when the tabs no longer fit.

### Added — 2026-11-08 (described modules: the screens, ADR 0037)

- Graph format 2: one layout per screen, made of widgets (the blocks of ADR 0030) whose properties are written out or bound to the values the logic provides, and which repeat over a list. "Give the screen's values" card. Format 1 graphs do not change.
- Checks and engine: the layout is checked like the graph, and filled in by the same code as the block cards. The reviewer sheet describes each screen.
- Editor: Screens and Logic tabs, like Unreal's widget editor. Designer with palette, hierarchy, screen rendered for the site or the TV, details; bindings, repetition, actions; one click leads to a screen's logic or creates the starting point of an action.

### Changed — 2026-11-08 (the module editor, ergonomics)

- Header: one main action ("Try", then "Install"), "Publish" for submission and export, a status pill that leads to the faulty card.
- Canvas: grid, zoom, graph map, one card shape per role, one colour per family, typed pins with French names, a layout that runs the links from left to right.
- Cables dragged with the mouse; dropped in empty space, they open a search for the cards that accept them, and the chosen card arrives already linked. Search by right-click, double-click or "/", with the card's sheet alongside.
- Right-click menus on a card or a pin; Ctrl+D, Ctrl+C, Ctrl+V, F, Shift+F, and the list of shortcuts (?).
- Tooltips on pins; the full sheet of a card when the pointer rests on it: what it does, when, how, its pins, an example, the pitfall. All 99 cards, in French and English.
- Right panel with adjustable width; the inspector in the card's colours; the module at a glance when no card is selected; comments on cards.
- Drafts page: each draft with the drawing of its graph, and "Start from an example" (`GET /admin/blueprints/examples`, `POST /admin/blueprints/drafts/{id}/start`), tidied on opening.

### Added — 2026-11-08 (described modules: submission, ADR 0038 batch 7 and ADR 0039)

- Automatic check of a described module for the community catalogue, the same everywhere: refusals, points to look at, information; nothing is contacted except DNS on request; each screen is tried offline and its page passes the server's check.
- Reviewer sheet in Markdown: what the module contacts and why, what it shows and keeps, its logic card by card, the trial of its screens.
- Editor: "Check to submit", with export of the module and its sheet. `pfrepo review` for the reviewer.
- Submission service `pfsubmit` (ADR 0039), not deployed. Authors sign up through a link sent by email, send their module, follow the review and exchange messages with the reviewer; a module refused by the automatic check goes no further.
- `pfrepo community` for the reviewer: the queue, the sheet, the verified download, the decisions and the messages.
- Drafts of the authors' terms and of the privacy policy, in `docs/legal/`, to be reviewed before opening.

### Added — 2026-11-08 (described modules: screens and settings, ADR 0038 batch 6)

- Settings designer: help text, default value, bounds, choices, order; with "What the administrator will see", drawn by the components of a module's sheet.
- Images of a draft (PNG, JPEG or WebP checked on their bytes, 512 KiB, 32 at most), offered to the "Module image" card and put in the package. Routes `/admin/blueprints/drafts/{id}/assets`.
- Preview of the screens, web and TV, in both languages: the response of a trial goes through the server's check (`surfaces.Preview`) and then through the site's blocks; actions can be tried there.
- The TV has no rendering in the site: its preview gives only the proportions and the text size.

### Added — 2026-11-08 (described modules: the editor, ADR 0038 batch 5)

- **Modules → Create a module**: a no-code module editor in the administration, in SVG and React, with no dependency. Drafts kept by the server; canvas of linked cards, palette with search, typed links, functions and variables, undo, tidying, keyboard and screen reader support.
- Live check: the pins of each card, the reason for a refusal and the card responsible, and what the module will ask for; the manifest's capabilities follow the graph.
- Step-by-step trial of an event: each card with its values on the canvas, the log, the requests, the response; secrets are never shown.
- Installation on this server as an unsigned file, with the warning for an unofficial module; `.pfmod` export.
- Routes `/api/v1/admin/blueprints`: card catalogue, check, trial, drafts, package, installation preparation.

### Added — 2026-11-08 (described modules: network, ADR 0038 batch 4)

- HTTP Request, Read XML and Read an RSS or Atom feed cards. A request's host is written in its address (`https`, a public name, port 443) or read from the setting that the administrator enters; the values of the placeholders are escaped. A secret goes only in a header or the body.
- Example module `x.rss_accueil`: an RSS feed in a home page row and on a page, made without code.

### Added — 2026-11-08 (described modules: installation, ADR 0038 batch 3)

- A manifest can carry `"engine": { "id": "engine.blueprint", "format": 1 }` instead of a program. The server then reads `graph.json`, recomputes the graph's capabilities and refuses a manifest that declares others, at loading, at installation and in `pfrepo`.
- The `engine.blueprint` engine installs from the official repository like a module (`"kind": "engine"`), with no process of its own; a described module finds it at every start, and its files are checked before launch.
- Module archives can carry `graph.json` and `assets/` images; only `bin/` is executable.
- `deploy/package/dev-modules.sh` also puts a described module and the engine in the development folder.

### Added — 2026-11-08 (described modules: engine, ADR 0038 batch 2)

- Official engine for described modules, `engine.blueprint` (`server/modules/blueprint`): it presents itself as an engine, receives the module's graph from the server, checks it again and serves `module.configure`, `module.check`, `surface.render` and `surface.action`, with its timers.
- Budgeted interpreter (`internal/blueprint/engine`): 10,000 cards per event, 1.8 s for a surface, 32 MiB of values, 20 requests, 8 nested calls. Exceeding a budget stops the thread without writing anything and is not caught by "Try". Kept values, per person or for the module, are written at the end of a successful run, with a quota.
- The module protocol gains `engine` in `module.hello` and `described` in its response.
- The `exemple-surfaces` graph rebuilds `exemple.surfaces`, response for response.

### Added — 2026-11-08 (described modules: format, ADR 0038 batch 1)

- ADR 0038: a fourth family of modules, made without code. A graph of cards (`graph.json`, format 1) run by a confined official engine; capabilities deduced from the graph; budgets; distribution channels and the principle of submission.
- `api/blueprints/`: the graph schema, the catalogue of the 99 cards of version 1 (`cards.json`), examples, and 25 hostile graphs refused with their reason (loops, recursion, secret in an address or in the log, hidden host, IP address…).
- `internal/blueprint`: reading, checking and analysing a graph, shared by the server and the engine.
### Added — 2026-11-08 (notifications, batch 2: the relay)

- `relay/`: the project's notification relay (ADR 0034), a Go program with no dependency. A phone exchanges its FCM token there for a handle; a server sends it notifications encrypted for the phone and signed by its installation key; the relay passes them to FCM without being able to read them. The first installation that writes to a handle is the only one that will be able to write to it. Unit `deploy/systemd/protoflix-relay.service`, operation in `docs/operations/push-relay.md`.
- Server: `PUT` and `DELETE /api/v1/me/devices/current/push` (handle and phone key, the key sealed); with `PROTOFLIX_PUSH_RELAY`, each notification goes out at once to the phones concerned, at most one per kind and per phone every 10 minutes.
- Tried end to end on this PC: server, relay and fake FCM; the phone opens what the relay could not read.

### Added — 2026-11-08 (notifications, batch 1)

- Server: it keeps for 30 days what an account should know without looking (ADR 0034): guardian alert, abandoned task, new version for administrators; end or failure of its downloads for everyone. `GET /api/v1/me/notifications`. A kind and its parameters, never a sentence; the same event is never told twice. Migration 41 (39 and 40 are on the downloads branch).
- Android app: it asks the server what is new every 15 minutes at best, without Google, and shows it as system notifications; a tap opens the page concerned.

### Added — 2026-11-08 (mobile app: administration)

- "Server" tab for administrators: guardian alerts and disks, current playbacks with their plan, updates, libraries to scan, tasks to restart or cancel, accounts and invitations (sent through the share sheet), devices to disconnect. Actions that cannot be undone ask for confirmation.
- Downloads from the phone: the server's queue, adding a link or a magnet, pause, resume, removal; "Share" a link to ProtoFlix from another app.
- Server: `DELETE /api/v1/admin/sessions/{id}` stops someone's playback. Their player receives `session_stopped` and stops instead of opening a new session; the TV and the mobile app respect it.

### Fixed — 2026-11-08 (audio ahead after a seek)

- In Chrome, after a seek or a resume partway through an episode, the audio could start up to 10 s ahead of the picture when the video was copied and the audio transcoded (AC-3 to AAC, for example). The copied video restarts from the previous keyframe, the audio from the requested point, and FFmpeg put that gap in an edit list that Chrome ignores. The segments now carry the gap in their own timestamps (`use_editlist=0`). Found by the web session on a real playback of Lost. This first fix was not enough: without an edit list, FFmpeg stretched the first audio sample over the whole gap, and Chrome, which counts samples, still played the audio ahead. The transcoded audio now restarts from the same keyframe as the video (`-noaccurate_seek`), so there is no gap at all. Found by the TV session on Interstellar (6.5 s ahead). A small gap remained, up to a few hundredths of a second depending on the file's interleaving (60 ms ahead measured on Interstellar): the audio is now cut or padded with silence to the exact sample so that it starts exactly with the picture (`-copyts`, `aresample`), and the offset announced to the client is the decode time of the keyframe.

### Added — 2026-11-08 (slow disks: detection and read-ahead)

- The server recognises the disk of each source: SSD, mechanical disk, USB or network share. The API gives it in `disk` (ADR 0029).
- On a slow disk, opening the page of a film or a series wakes the disk in the background, while the summary is being read.
- Read-ahead on slow disks: one thread per disk reads in 16 MiB blocks ahead of each direct playback and each transcode, at low disk priority. The disk does long reads instead of jumping from file to file. At most 256 MiB of memory in all, adjustable with `PROTOFLIX_READAHEAD_MIB` (`0` stops it).
- Not yet measured on a real mechanical or USB disk: that is the next step, before the SSD buffer.

### Added — 2026-11-08 (mobile app: playback)

- Playback on Android: resume where you stopped or from the start, episodes, full-screen landscape, touch controls (±10 s, double tap, playback bar), audio and subtitles, "About this playback" with the mode and the server's reasons, next episode, picture-in-picture when leaving the app.
- Server: `android-mobile@1` profile, the rules of the TV's Media3 player under its own name.
- `apps/core`: the shared playback logic (`Playback`) on a player interface (`MediaPlayer`), with `Media3Player` and the detection of decoders (`DeviceCaps`, from the TV) for Android. The TV still keeps its own controller for now.
- Tried on a Pixel 9 Pro: 10-bit HEVC in Matroska played as it is, MPEG-2 transcoded with its reasons; optimised APK of 2.3 MB, cold start in 243 ms.

### Added — 2026-11-08 (mobile app, Android)

- `apps/mobile` (screens in Compose Multiplatform, for Android and then iOS) and `apps/mobile-android` (the Android app): server choice, with the servers on the network found by mDNS; sign-in by password or by a code entered on the site's `/appareil` page; home (featured title, Continue, recent films and series, My list); Films and Series in grids that load as you scroll; page with seasons, episodes and cast; search as you type. The tokens, the font and the icons are those of the web; the French text is the reference. Playback is not there yet (step 4 of `docs/mobile/plan.md`).
- Tried on a Pixel 9 Pro against a throwaway local server: optimised APK of 1.6 MB, cold start in 363 ms.
- Server discovery on the network moves from the TV to `core`, for both apps.

### Changed — 2026-11-08 (shared code of the apps)

- `apps/core`: Kotlin Multiplatform module (Android, iOS, and native Windows for tests) that carries the API shapes, its client, the module surfaces, track selection and WebVTT. The TV uses it; the mobile app will use it. The API client no longer depends on OkHttp: each platform gives it its transport, and it tells the server which client it is (`tv`, later `mobile`).
- TV: nothing changes on screen. The same 53 tests (22 passed in `core`), plus 6 on the API client; the baseline profile also covers `core`.

### Changed — 2026-11-08 (native apps)

- `android-tv/` becomes `apps/`, a Gradle project that will also host the shared code and the mobile app (ADR 0033, ADR 0034 for notifications). The TV app is the `:tv` module there: the same APK, equal to the byte in size, the same 53 tests. The package now takes `tv-release.apk` (`PROTOFLIX_TV_APK_DIR=apps/tv/build/outputs/apk/release`).

### Fixed — 2026-11-08 (surfaces)

- The live feed asks to reload the page when a row leaves after an action (forgetting a download): the kept page was erased along with the cache, and nothing made the change visible any more.
- The contract says that the actions route requires `client` (and accepts `blocks`), as the server demands.

### Added — 2026-11-08 (surfaces, version 2 blocks served)

- The server serves version 2 of the blocks: header, large card, tabs, search, single-line field, curve, and in the rows their actions, their details and a poster. It removes what a client must not see (a block reserved for the site, what a version 1 app cannot draw) and checks the new rules: a destructive action asks its question, the id of a live item is unique.
- The live feed: `GET /surfaces/{module}/{surface}/live` returns the state of the live items, re-read at most every 2 s for all screens, and asks to reload the page when a row arrives or leaves.
- A file (a `.torrent`) can accompany an action: 2 MiB at most, body of 3 MiB; 30 actions per minute and per account.
- A work named by a module is shown with its poster or its background image, if the account can see it.
- Surfaces speak the account's language, otherwise the server's: the Downloads page is no longer in English on the site.
- The surfaces' Downloads page moves to version 2, with pause, resume, cancel, retry and "pause everything"; it is off by default everywhere, as the site keeps its own page.

### Changed — 2026-11-08

- Module images are served under `/api/v1/surface-assets/{module}/{fichier}`: the old address was confused with the live feed of a surface named `assets`.

### Added — 2026-11-08 (library guardian, ADR 0032)

- The library guardian, built into the server. It computes the SHA-256 of each file in the background (`guardian.checksum`, every hour), at 25 MiB/s at most (`PROTOFLIX_GUARDIAN_RATE_MIB`, `0` stops it), with `idle` I/O priority and nice 19 on Linux, without evicting from the cache what you are watching. It pauses during a playback, a transcode or a TV channel. Each file is re-read every 90 days (`PROTOFLIX_GUARDIAN_VERIFY_DAYS`).
- A file whose size or date changes is "replaced": new reference, no alert. Same size, same date and different content, read twice: "corrupted", a serious alert and a `WARN` line in the log. If Linux shows a write (`ctime`), the file is "rewritten", a simple warning. An unreadable file, or two reads that differ, also trigger an alert.
- Disk health, every 10 minutes (`guardian.disks`), without root rights. It links each source and the server's data to their disk through `/proc/self/mountinfo`, `/sys/block` and `/dev/disk/by-id` (partitions, LVM, software RAID). It watches free space, absence, read-only state, I/O errors and SMART. SMART reports are dropped by an optional root timer (`deploy/smart/`, `PROTOFLIX_SMART_DIR`): the server never runs `smartctl`.
- What would be lost if a disk died: works lost, works that would lose a version, works that have a copy elsewhere (same version or same SHA-256), files outside the catalogue. A RAID 1, 5, 6 or 10 volume loses nothing. The link between source and disk stays in the database: an absent disk still says what it carried.
- Routes `GET /admin/guardian`, `GET /admin/guardian/disks/{id}/loss`, `GET /admin/guardian/files`, `POST /admin/guardian/verify`, `POST /admin/guardian/files/{id}/accept`, `POST /admin/guardian/alerts/{id}/acknowledge`, and `GET /admin/guardian/sources/{id}/sha256sums` in the format of `sha256sum -c`. Event `guardian.updated` (administrators). Migration `00038_guardian.sql`.
- Web: Management › Server › Library guardian page (`/admin/serveur/gardien`), opened from the Server page and the console search. It gives the state in one sentence, the alerts with what to do, the checksums and the disks. No route or entry of its own in the rail: the first load is 24 bytes from its budget.
### Added — 2026-11-08 (migration from Jellyfin, ADR 0031)

- ADR 0031: how ProtoFlix takes over a household coming from Jellyfin, Emby or Plex. It says what is imported and what is not, how each source is read (API or offline database, verified formats), how files and titles are matched, how the administrator runs the operation, and why the tool is built into the server.
- `/admin/migration` page "Coming from Jellyfin", opened from the Libraries page: a dry-run preview, then the import.
  - **What is imported**: for each Jellyfin user linked to a ProtoFlix account, what they have watched (with the date, in the history), where they stopped and their favourites, which go into "My list".
  - **What is left untouched**: Jellyfin only receives read requests. A more recent state in ProtoFlix is kept. Running the import again never writes anything twice.
  - **Matching**: by file path, after folders are rewritten (proposed automatically when the folder name is the same), then by TMDB, IMDb or TVDB identifiers, then by a unique file name. The page lists what found no match.
- API `POST /api/v1/admin/migration/preview` and `POST /api/v1/admin/migration/import` (administrators only). The Jellyfin API key comes with each request: it is never stored. New error codes: `source_unauthorized`, `source_forbidden`, `source_unreachable`, `source_unexpected`, `source_not_supported`, `migration_running`. The import is recorded in the audit log.
- Not yet: Emby (reader written, to be tried on a real server), Plex, creation of accounts and libraries, playlists, collections and locked metadata. Tried only against a fake Jellyfin, not yet against the one on the Pixel.

### Added — 2026-11-08 (surface blocks, version 2, ADR 0030)

- The version 2 block contract, for surfaces as rich as a hand-made page: header, large card, tabs, search, single-line field (with file upload on the site), curve; in rows and cards, their actions, their details, a poster; blocks reserved for one client; live updates through `GET /surfaces/{module}/{surface}/live`. Shared examples: `downloads-v2.json`, `search.json`, `live.json`. Not served yet.
- TV app: version 2 of the blocks, announced by `blocks=2`.
  - Header, large card, tabs, curve.
  - Search: the remote's keyboard, results alongside.
  - Rows and cards: details, poster, progress text, action panel.
  - Live: re-read through `/live`, changes made in place.
  - Blocks reserved for the site are discarded.
  - The tests read the three new examples. Not yet tried on the TV, for lack of a server that serves version 2.

### Added — 2026-11-08 (surfaces: deleted accounts)

- A deleted account is forgotten by the modules: its pseudonym joins the waiting list of each module that has one, and the module receives it through `subject.forget`, at its start or on its next surface call. The demonstration module then erases the person's notes.

### Added — 2026-11-08 (module surfaces, ADR 0030)

- The core of surfaces: `/surfaces`, a surface (with `ETag` and `refresh_s`), its actions, module images, and `/admin/surfaces` to choose, surface by surface and client by client, what is shown and to whom. What a module returns is checked against the vocabulary before it reaches a client: text truncated, lists bounded, no external address or unknown field; a slow, wrong or missing response becomes its last valid response, or a warning. A module only receives a pseudonym of the account. `surface.updated` event.
- First surface: the Downloads page (a person's own, or all accounts for an administrator, in progress and 30 days of history). Shown on the site, disabled on the TV until the administrator enables it.

### Added — 2026-11-08 (external module surfaces, ADR 0030)

- An external module can declare `surfaces` in its manifest: their location, default clients, audience, freshness, `fr`/`en` labels and icon. The server queries it through `surface.render` and `surface.action`, with 2 s at most, 256 KiB for a page and 64 KiB for an action.
- The module never receives the account: `subject` is a pseudonym specific to it (HMAC with a per-module key, sealed, erased by the purge).
- Its images come from the `assets/` folder of its package, signed with it: PNG, JPEG or WebP checked on their bytes, 512 KiB at most.
- Demonstration module `exemple.surfaces`, which uses every block and every location, and `deploy/package/dev-modules.sh` to place it in a development folder.

### Added — 2026-11-08 (surface contract, ADR 0030)

- The vocabulary of blocks that modules display in the TV and the site: `api/surfaces/schema.json` (version 1), with its examples shared by the server, the site and the TV (`api/surfaces/examples/`). The routes `/surfaces`, `/surfaces/{module}/{surface}`, its actions, and `/admin/surfaces` are in the contract, not yet served.

### Added — 2026-11-08 (subtitles: episodes, clean-up, languages)

- On a series page, search for and add subtitles for the chosen episode.
- Subtitles kept for a file that has left the libraries are removed once a day: file gone from the database, or deleted for 30 days.
- OpenSubtitles module 1.1.1: its refusals carry their cause.
- Refusals from the subtitle service have their own codes: `subtitles_quota` and `subtitles_busy` (429, with `Retry-After`), `subtitles_login` (422). The web writes them in the account's language. The module protocol gains `reason` and `retry_after` on an error; an older server keeps the module's text.

### Added — 2026-11-08 (HEIC photos)

- "My library" also reads the date, camera and location of HEIC photos, as it does for JPEG.

### Removed — 2026-11-08 (contract)

- `GET/PUT /admin/downloads/settings`, never served: these settings belong to the Downloads module and the BitTorrent module.

### Changed — 2026-11-08 (modules: publication and the OpenSubtitles free tier)

- qBittorrent and Transmission are published on the official repository `modules.klarvi.fr`, signed from the current code.
- OpenSubtitles module 1.1.0, tuned for the free tier. It sends at most 4 requests per second (the service allows 5 per IP address) and retries once when the service answers "too many requests". It does not log in again until the configured account changes.
- The downloads remaining for the day are shown after a search and after an addition: 5 without an account, 20 with a free account. The `quota` field of the API gives them with the renewal time. Once the quota is used up, the message gives that time and recommends an account.
- A result already added for a file is marked `saved` and refused before being downloaded: each download counts against the quota.
- Legal notice for the repository: text ready in `docs/operations/mentions-legales-depot.md`, without the publisher's identity, to be filled in before publication on the showcase site.

### Changed — 2026-11-08 (server features, ADR 0022)

- Updates, TMDB and MusicBrainz are no longer catalogue modules but server features, set where they are used: `PATCH /admin/updates` (and `feature` in its response), `GET /admin/metadata-sources` and `PATCH /admin/metadata-sources/{id}`. Their guarantees do not change: disabled until the administrator says yes, contacted hosts shown, key encrypted. Existing settings are kept as they are, without migration. `/admin/modules` and `/modules` no longer list them.

### Security — 2026-11-07 (media service, ADR 0028)

- Without Landlock, FFmpeg can run under a separate account: `protoflix media-service`, with `PROTOFLIX_MEDIA_SERVICE`. The server only passes it descriptors (the file, the task folder, the outputs). This account has no database, no key, no library and no network. Unit `deploy/systemd/protoflix-media.service`, to be enabled by hand.

### Fixed — 2026-11-07

- The hardware tests at start-up write in their own folder using relative names.
- The engines' temporary folder is specific to each process.

### Added — 2026-11-07 (BitTorrent module)

- The `downloads.bittorrent` module, to be installed and disabled by default, fetches magnet links without a debrid service, in a confined process. Only audio and video files are taken, then re-read by the server. By default: no upload to other peers, no incoming port, no local network address and no sharing once the file has arrived.

### Security — 2026-11-07 (isolated FFmpeg, ADR 0028)

- FFmpeg and ffprobe go through the server's confined launcher: no database, no key and no network for a file, and only the task folder writable. Without Landlock, as on the Pixel 6, the filter stays but the account's files remain readable: the log says so at start-up. `PROTOFLIX_ISOLATE_MEDIA=false` turns it off.

### Added — 2026-11-07 (photos in "My library")

- Upload accepts JPEG, PNG, GIF, WebP and HEIC. `/api/v1/me/library/photos` lists them by date taken and serves the file and its thumbnails. Date, camera and location are read from the file and shown to its owner alone; thumbnails keep no metadata.

### Added — 2026-11-07 (MusicBrainz)

- The "MusicBrainz" module, disabled by default, finds a cover and a year for albums whose files say nothing about them. What the files say keeps priority, an album with a doubtful name is left as it is, and music from "My library" is never sent.

### Added — 2026-11-07 (playlists)

- `/api/v1/music/playlists`: each account creates its playlists, adds tracks to them, including from its private space, orders them and renames them. No other account has access, administrator included. A track whose right has been withdrawn disappears from the view without leaving a trace.

### Added — 2026-11-07 (modules, batch 8)

- OpenSubtitles module: search for subtitles for a film or an episode from its page, then add them. They are kept by the server, outside the libraries, and offered to everyone at playback. Reserved for administrators and for accounts that can download.

### Added — 2026-11-07 (modules, batch 7)

- qBittorrent and Transmission modules: a magnet is handed to the administrator's client, then its finished audio and video files are copied into the chosen library. The server still does not join the peer-to-peer network.
- Search module: `POST /api/v1/downloads/search` and a search on the downloads page, across the Torznab indexers the administrator adds. None is supplied.
- `network_configured` capability: a module only reaches the addresses entered by the administrator, local network included.

### Changed — 2026-11-07 (modules, batch 5)

- **Mega-Debrid becomes a module to install**, signed and confined, and leaves the server binary. An account already linked stays linked, but the module must be installed and then enabled. Without it, host links and torrents are refused, and direct links work.
- The "Updates" module also covers modules: a daily check and, in automatic mode, installation at the set times of official versions that ask for no new right.
- The server knows the official repository, `https://modules.klarvi.fr`, and its root key. It only contacts it at the administrator's request, or if the "Updates" module is enabled.

### Added — 2026-11-07 (account deletion)

- `DELETE /api/v1/accounts/{id}` deletes an account and everything it owns, private space included, after confirmation. Disabling an account remains the way to keep everything.
- `PROTOFLIX_PRIVATE_MAX_GIB` caps all private spaces together.

### Fixed — 2026-11-07

- Deleting a library also erases its titles from the search index.

### Changed — 2026-11-07 (Android TV app: staging)

- Opening of films and channels taken from the site: curtain, logo coming into focus, loading line, and an image already in its final shape when the curtain rises. The play symbol is gone. An episode shows its series logo, its name, its season and its number.
- Pause screen: title, summary, time remaining and end time.
- TV page redone: the programme in large, an "on now" strip, themes, channel number typed on the remote, here and in the player.
- New "Staging" effect, active in Cinema. The Light preset keeps a plain opening, without animation.
- A title added to the server appears by itself on the home screen and in the grids, without moving the cursor.
- Automatic quality: the app measures its throughput and applies the server's advice. A manually chosen quality is never touched.
- Trailer on the page: a file kept with the film plays in the app, a YouTube video opens in the YouTube app.
- Page: the episode under the remote shows its image, season, number and summary; the cast in photos, the saga and the same genre follow. A person opens what they have done.
- Search: recent additions before the first letter.
- Online subtitles from the player, for an administrator or an account that can download: those made for this file first, kept by the server and shown at once.
- Module surfaces on the TV (ADR 0030): pages in the rail, home screen tiers, sections and buttons on the page, player rows, drawn from the contract's blocks; a module that sticks to them appears without a new app version.
- The TV app follows the server's active modules: live TV, recordings and online subtitles appear only if their module is running, and follow a change in under a minute.
- History in My list, and music playlists.
- Music on the TV: recently played, albums, tracks and now playing, one session per track as for a film. Music carries on while browsing the app, behind the screensaver; artist pages; artists, albums and tracks in search.
- Box recordings in live TV, when the administrator has enabled them: newest to oldest, played full screen with forward and back. Trailers kept with the film go through the same player, which gains a time bar.
- My library on the TV: the videos and photos of the account's private space, photos by month, full screen and as a slideshow.
- End of an episode: at the credits, a card offers the next one with a countdown ring, or to stay for the credits. End of a film: "Watch again" or "Back to the page", instead of a return without warning.
- App updates from its server: `GET /api/v1/clients/android-tv` and its file, carried by the package next to the web interface. The TV offers the newer version in Settings › About, one press then Android's confirmation. The app is signed with its final key: moving from the old version requires an uninstall, once.

### Added — 2026-11-07 (downloads to "My library")

- `POST /api/v1/downloads` accepts `destination: "private"`: the file arrives in the account's space, counts against its quota and stays invisible to others, administrator included.

### Added — 2026-11-07 (updates, ADR 0027)

- The "Updates" module, disabled by default, checks every day for a signed version of the server and its web interface. It installs in one click (`POST /api/v1/admin/updates/apply`) or by itself at night, waits for playback to end, and returns to the previous version, database included, if the new one does not respond.
- `protoflix-release` signs the published versions. Without a key in the binary, or in a Docker image, the module explains why it can do nothing.

### Added — 2026-11-07 (trailers)

- The page of a film or series finally fills in `trailers`: library files (`Dune-trailer.mp4`, `trailers/` folder), served with the title's rights, and the YouTube videos known to TMDB, sorted by the viewer's languages.
- The TMDB module gains the "YouTube trailers" setting, active by default. The server never contacts YouTube: the client does, after the viewer's agreement.

### Added — 2026-11-07 (My library, ADR 0018)

- Each account that has a quota can upload its videos and music: upload resumable after an interruption, quota and space checked before the first byte, real type checked at the end. `GET /api/v1/me/library`, `/me/library/uploads`, `DELETE /me/library/items/{id}`. No photos for now.
- No other account has access, administrator included: they see "Private content" in playback. The space stays out of its owner's home screen and search unless they ask for it.

### Added — 2026-11-07 (installing modules, ADR 0024)

- Management installs, updates and removes external modules, from a signed repository or from a file: `/api/v1/admin/module-store`, the "Install modules" screen, and `protoflix module install` with the server stopped. No repository is contacted without the administrator's request.
- Each installation first shows what the module will be able to do, and what an update asks for in addition. An update that fails its check returns by itself to the previous version, data included; `POST /api/v1/admin/modules/{id}/rollback` returns to it on request.
- Modules outside the official repository, third-party repositories or unsigned files, are possible after accepting the risk. Their identifier starts with `x.`, and they carry the mention "Unofficial".
- `cmd/pfrepo` signs and publishes a repository (guide: `docs/operations/module-repository.md`). **The official repository does not exist yet**: no official key is shipped, so no module is official.
- systemd unit: Landlock calls are allowed and `PrivateIPC` is enabled. Compose: `init: true`.

### Fixed — 2026-11-07 (modules)

- Turning an external module off and straight back on wrongly showed it in error: the server was still querying the old process.

### Added — 2026-11-07 (external modules, ADR 0024)

- A module can run as a separate, confined program: it talks to the server through a protocol described in `docs/api/module-protocol.md`, and reaches the network only through declared hosts. For now, these modules load only from `PROTOFLIX_MODULES_DEV_DIR`, unsigned, to develop them. Download and updates remain to be done.
- The catalogue gives notices per module (`notices`), shown on its page: development module, and machine without Landlock, where the module can read and modify the server account's files.

### Added — 2026-11-07 (modules)

- TV enters the module catalogue: `livetv.freebox` and `livetv.iptv`, disabled on a new server. A server that already has a Freebox or a list keeps them enabled on update. When disabled, a source has no streams or channels any more, and contacts nothing; its data stays.
- `POST /api/v1/admin/modules/{id}/purge` erases the data and settings of a disabled module, with confirmation and an audit line. Libraries are never touched.
### Added — 2026-11-07 (automatic quality during playback, ADR 0026)

- In `auto` quality, the playback signal accepts `throughput_bps` and `buffer_ms` and can answer `adapt`: the client reopens a session under the new limit. Immediate step down, slow step up, slower and slower after each failure. A manually chosen quality never changes.
- A throughput limit also lowers the resolution: 720p under 6.4 Mb/s, 480p under 3.2, 360p under 1.6.

### Added — 2026-11-07 (music, ADR 0025)

- A music library is read: file tags, otherwise the path `Artist/Album (year)/01 - Title.flac`; albums, artists, tracks, compilations, covers from the folder or the file. `/api/v1/music/*` API.
- Direct playback of the formats the client reads (MP3, FLAC, AAC, Opus, Vorbis, WAV), otherwise transcode to AAC. A track starts through the usual playback session.
- All files are analysed again once (`ParserVersion` 5). The migration rebuilds `media_items`: a backup is taken first.

### Security — 2026-11-07 (full review, `docs/security/review-2026-11-07.md`)

- A request forwarded by an undeclared proxy, or by a declared proxy that does not name its client, counts as remote: a stranger can no longer create the first administrator this way. All `X-Forwarded-For` lines count.
- Quick code and login: the attempts in a burst are counted before verification. A stranger no longer blocks an account's owner (limit per address and account, cap of 50 per account alone). Changing the password deletes quick codes.
- Playback tokens stop with the account, the device or the rights. An account holds at most 2 transcodes: the oldest from the same device gives up its place.
- TV: 8 streams in all, 30 starts per minute and per account; logos judged on their bytes; a guide named by a list no longer targets the local network.
- `PROTOFLIX_TRANSCODE_DIR` only erases session folders now, and can no longer contain the data.
- Creating the first administrator requires a code written in the server logs (`setup_token`, `PROTOFLIX_SETUP_TOKEN` to set it).
- A session opened by quick code does not administer until the password is given again (`POST /api/v1/auth/confirm-password`, `admin_password_required`).
- `live_tv_allowed` right per account, disabled for children, existing accounts included.
- Clearing one's history also clears the finished playbacks that the administrator sees.
- CSP on the web interface and TV images. Database in mode 0600. Previews, file tags, logo cache and guide bounded. Event stream: rights re-read every 25 s. A child account always has an age limit.

### Added — 2026-11-07 (Android TV client)

- `android-tv/`: native client for the remote control (Kotlin, Compose, Media3). "Les étages" home screen, detail page, grids, search, live TV, player, explained playback plan, effects settings, French and English. Plans and measurements in `docs/tv/`, decision in ADR 0023.
- Live TV player: programme, schedule, channel zapping, channel list, pause and return to live, as on the web.
- Episode recap (`recap`, migration 30): one more marker, found in the file's full subtitles when they announce "Previously on…". Button on the TV; the API already gives it to the web, which does not show it yet.
- TV client, V1.1: sign-in by code or QR with no password, server found on its own on the network, programme guide, editable languages, "Continue" row on the Android home screen.
- Server: sign-in of a device by a code shown on it (`/api/v1/auth/pairings`, `/api/v1/me/pairings`, page `/appareil`). mDNS announcement on private networks (`PROTOFLIX_DISCOVERY=off` turns it off).
- Smoother TV home screen: no more 4K image decoded and sent to the GPU in one block for each title; a single strip is reused from one row to the next and scrolled per layer, with preloading but no decoding. Worst main-thread stall from 99 to 33-49 ms, background threads from 9.6 to 1.4 s over a 16 s walk. The `gfxinfo` counter stays at about 20%, like Jellyfin on the same TV: the 5% target is not reached.
- Server: playback profile `androidtv@1`. The native player opens the Matroska and the original audio: the app restricts it to what the TV declares. A native player picks its own audio track in the file: changing language needs no transcode (`SelectsAudio`).
- Live TV: the stream is requested from the Freebox at its local address when the machine's gateway is indeed the box. By its name, the box sends the picture from a public address, which a firewall limited to the local network refuses: no picture arrived (`tv_stream_no_data`).

### Fixed — 2026-11-07 (search)

- A two-letter search returned a 500 error (`bm25` in a query flattened by SQLite), web included.

### Fixed — 2026-11-07 (Nvidia)

- Segments coming out of NVENC lasted 10.4 s instead of 2 (`-forced-idr`).
- The Nvidia doc presented a test pattern as a film: measurements redone on real films, the claimed advantage of NVENC at 12 Mb/s over x264 medium at 8 Mb/s does not exist (a tie).

### Added — 2026-11-07 (for the design plan)

- HDR transcoding nearly twice as fast: tone mapping comes from a table made for the film's peak, read during analysis (`hdr_peak_nits`; all files are reanalysed once). On an Nvidia card, the image is downscaled on the card beforehand.
- TV guide: programme images go through the server (`image`, `GET /tv/programmes/{id}/image`); the viewer's address no longer goes to the guide's host.
- Playback history: kept without limit by default, duration adjustable by the administrator (`/admin/sessions/history/settings`), and a button to clear it (`DELETE /admin/sessions/history`). Resume and each account's watched titles do not depend on it.
- Images give their dominant colour and a point of interest (`dominant_color`, `focus_x`), computed once when they are downloaded.
- `GET /admin/sessions/history`: finished playbacks, with their mode and reasons. `GET /admin/sessions/{id}/events`: the timeline of a playback.
- Images say whether they carry text (`has_text`, `language`).
- Genres and roles that TMDB leaves in English, translated into French ("Action & Aventure", "(voix)"). Identified titles are requested again once.

### Added — 2026-11-07 (Nvidia)

- Nvidia chain: NVDEC decoding, scaling on the card, NVENC encoding, detected at startup by using them, up to four transcodes at once. Measured on a GTX 1080 through the Windows driver in Docker, not yet on a real Linux. HDR tone mapping stays on the CPU.
- The systemd service and the compose file give access to the graphics cards, and to nothing else in `/dev`.

### Added — 2026-11-07 (Linux installation)

- `.deb` package and archive with `install.sh`, built by `deploy/package/build.sh` and tried on clean systems by `deploy/package/test/run.sh`: installation, first account, library, playback, update, removal.
- The Docker image now contains the web interface and FFmpeg. The default port of the package and the image is 8097, to run alongside Jellyfin.
- FFmpeg 6.1 is the minimum. With an older version, the server reports it and no longer analyses anything, instead of declaring every file unreadable.

### Fixed — 2026-11-07 (playback plan)

- An HDR track converted to SDR no longer gives two reasons for the same thing: `hdr_tone_mapped` alone remains.

### Fixed — 2026-11-07 (file names)

- French names recognised: FRENCH, VFF, HDLight and other tags, site watermarks at the start or end, names encoded like an address, folders "Partie N", "Épisodes spéciaux", "Hors saison", "Épisode 7" with no season, full-season folder.
- Words from real titles no longer cut the name: *The French Connection* no longer becomes "The", nor *Charlottes Web* "Charlottes".
- TMDB: second try in English if the name is not found, empty records discarded, brand prefixes ignored ("Marvel's").
- Faced with two titles of the same name, the one that is at least twice as well known goes through without arbitration. If they are close, the administrator still decides.

### Added — 2026-11-07 (credits, simultaneous playbacks)

- Opening and closing credits of series are found by comparing the audio of the episodes of a season, and given on the detail page of each version (`markers`).
- On the Pixel, three transcodes can run together instead of one.

### Fixed — 2026-11-07 (software fallback)

- If the hardware chain fails when a transcode starts, the CPU takes over instead of refusing playback. The film plays, more slowly, and the session says so (`software_fallback`).

### Added — 2026-11-07 (sustainable size and bitrate)

- Without suitable hardware, the server times its encoder at startup and does not accept a size it could not sustain in real time. The playback plan says so (`output_limited_by_server`).
- A hardware encoder gets one and a half times more bitrate (1080p at 12 Mb/s), at measured quality equivalent to x264 at 8 Mb/s.
- `GET /playback/bandwidth-test`: the client measures its link, and the result bounds the playback plan in automatic quality.

### Added — 2026-11-07 (HDR)

- A server without suitable hardware now plays HDR10, HLG and base-layer Dolby Vision films, converted to SDR by the CPU, instead of refusing them. Dolby Vision profile 5 is still refused.
- A client that proves its decoder plays HEVC receives the original picture, 4K and HDR included, with no transcode.

### Changed — 2026-11-06 (startup and seeking)

- Segments of 2 s instead of 6, fast AAC, and a seek no longer waits for the end of the old transcode. Transcode startup and seeks are shorter. Transcoded stereo audio goes from 128 to 192 kb/s.
- A transcode stops working when it is 60 s ahead of the player and resumes at 30 s, even when playback is paused: less computation and heat for a part of the film that may never be reached.

### Added — 2026-11-06 (previews)

- Seek bar images, one every 10 s, on the detail page of each version. To be enabled per library (`previews_enabled`, off by default): each file is read once, at low priority and one at a time, within a limit of 2 GiB.

### Added — 2026-11-06 (actors, directors, sagas)

- A title's detail page gives its creators, directors, writers and actors, and its saga. Titles already identified are requested again once from TMDB; corrected values stay locked.
- `GET /items` filters by person (`person_id`) and by saga (`collection_id`). New routes `/people/{id}` and `/collections`, within the account's rights.
- Search finds a title by the name of a person or of its saga.

### Added — 2026-11-06 (chapters)

- A title's detail page gives the chapters of each version: start, end and title.

### Added — 2026-11-06 (task labels)

- Tasks carry `label_key` and `label_params`: the interface can show them in its own language. `label` stays in French for other clients and older tasks.

### Added — 2026-11-06 (real time)

- `sessions.updated` and `sessions.ended`: administrators follow current playbacks without polling the server.
- `catalog.changed`: any account that sees a library learns that what it lists has changed, with no detail about the titles. At most one event every 5 s per library.
- `libraries.updated` is also sent when a scan or an identification changes the counters.

### Added — 2026-11-06 (catalogue filters)

- `GET /items` also filters by years (`year_min`, `year_max`) and by quality (`quality=2160p` or `hdr`, on any file present for the title). Its first page gives the total number of titles (`total`).
- `GET /items/facets` gives the genres, years and qualities that lead to at least one title, with their count, within the account's rights.

### Added — 2026-11-06 (languages)

- `GET` and `PUT /me/preferences`: audio and subtitle languages, subtitle mode and maximum quality follow the account from one device to another.
- Server default language: `default_locale` in `/server/info`, readable before sign-in, adjustable by `PUT /admin/server/default-locale`. New accounts take it; existing accounts keep theirs.

### Added — 2026-11-06 (automatic detection)

- On Linux, a film added, moved or deleted on a local disk is noticed on its own, about twenty seconds after the change, without starting a scan. Network shares and other systems stay on the daily or manual scan.

### Fixed — 2026-11-06 (scan)

- A film deleted from the disk stayed in the lists, search and counters until the deletion was confirmed, that is 72 h at least. It now leaves them at the scan. Nothing is erased: if it comes back, it gets its page and history back.
- The date of the last scan only followed full scans: it seemed frozen after a quick scan. It now follows any scan that completes.

### Added — 2026-11-06 (images and search at the provider)

- `/api/v1/artwork/{id}?w=`: 360, 720, 1440 or 2880; image cache limited to 2 GiB.
- Administration: `GET /admin/metadata/search` to look for a title under another name, poster and summary of the candidates in the validation queue, `DELETE /admin/catalog/review/{id}` to leave a title as it is.
- Administration: `GET /admin/items/{id}/images` and `PUT`, `DELETE /admin/items/{id}/artwork/{kind}` to choose an image. A chosen image stays, even after a new matching.
- The detail page carries `admin` (matching state, hand-corrected fields, external identifiers) for administrators.

### Fixed — 2026-11-06 (images)

- An image replaced at the provider kept its URL, declared immutable: the client and the cache could keep the old one. It now gets a new URL.

### Added — 2026-11-06 (interface served by the server)

- `PROTOFLIX_WEB_DIR`: the server itself serves the built web interface, with no second program. `/api/`, `/livez` and `/readyz` keep their responses.

### Added — 2026-11-06 (Pixel 6 hardware chain)

- With the Pixel Server ffmpeg: decoding and encoding on the video block, scaling and tone mapping on the G2D. HDR10 and HDR10-based Dolby Vision films play in SDR, including with burned-in PGS subtitles. Tried at startup; without it, nothing changes.
- Safer HDR detection: the first frame is read when the stream says nothing about its colours. Files are reanalysed once.

### Fixed — 2026-11-06 (disk during a transcode)

- Free space was only checked when a transcode started, and it could then take up 40 GiB. It now stops under 2 GiB free, with `seek_to_continue`; what has been produced stays playable.

### Fixed — 2026-11-06 (deferred scan)

- A file modified less than 2 minutes ago is considered to be still copying: the scan leaves it aside and a second scan follows 2 min 30 later. The label of that second scan now says so, instead of looking like a stuck scan.

### Fixed — 2026-11-06 (end of the batches in progress)

- Downloads: the real type of the file is read by ffprobe before import (`not_media`). Two imports of the same name can no longer overwrite each other where the file system has hard links.
- Detail page of a series or a season: `next_episode_id` is filled in, by the same rule as "Continue".
- Contract: routes not yet served are marked "planned" (`/me/preferences`, `/admin/downloads/settings`, `/me/library/uploads`).

### Added — 2026-11-06 (image subtitles)

- PGS, VobSub and DVB subtitles are burned into the picture when chosen (`subtitle_track_id`, `subtitle_delivery: burn_in`). The video is re-encoded: it costs more, and changing them needs a new session. Without an encoder, or on an HDR video without a hardware chain, playback continues without them (`subtitle_burn_in_unavailable`).

### Fixed — 2026-11-06 (libraries event)

- The real-time event `libraries.updated` sent all its counters as 0 (`item_count`, `file_count`, `size_bytes`, `pending_matches`). It now carries the same values as `GET /api/v1/libraries`. It is sent when a library changes, not for each file scanned.

### Added — 2026-11-06 (My list, Continue, History)

- `GET`, `PUT` and `DELETE /api/v1/me/list`, `GET /api/v1/me/continue`, `GET` and `DELETE /api/v1/me/history`.
  - Private to the account, administrators included. Rights are applied at read time: a title that has become invisible is hidden, not erased.
  - "Continue" gives one entry per title. For a series: the last episode played if it is not finished, otherwise the next unfinished one present on the disk (`up_next`), including in the next season. A series that has been fully watched leaves the list.
  - Clearing the history keeps the position in each title and marks it "watched".

### Security — 2026-11-06 (download destinations)

- A non-admin account can only download to the libraries the administrator has opened (`accepts_downloads`, `PATCH /api/v1/libraries/{id}`), otherwise `403 destination_not_allowed`. **Closed by default, existing libraries included**: queued non-admin downloads to a closed library stop at their next start.

### Security — 2026-11-06 (download review)

- **Disk**: a maximum size per file and space to keep free, adjustable in the module (200 GiB and 10 GiB by default). Nothing limited them, and a compressed response of 411 KB could become 200 MB: compressed responses are now refused. At most 100 unfinished downloads per non-admin account.
- **Rights**: a withdrawn right prevents resuming and stops what was queued. An unrestriction route switched off by the admin can no longer be requested by the client.
- **Paths**: errors read by the owner of a download or of its job no longer contain a server path.
- **Network egress** (all modules): special ranges refused in addition (including `192.0.0.0/24`, `198.18.0.0/15`, `240.0.0.0/4`, `fec0::/10`, `168.63.129.16`). NAT64 and 6to4 are judged on the IPv4 address they carry. The link is no longer sent as `Referer` on a redirect.

### Fixed — 2026-11-06 (downloads)

- After a redirect, the file takes the name from the last address if the one from the first is not a media file.

### Fixed — 2026-11-06 (library counters)

- `item_count` and `admin.pending_matches` were always 0 in `GET /api/v1/libraries`. `item_count` now gives the number of titles the account can open, with the list's rules: the account's age limit included, a series counts as one.

### Added — 2026-11-06 (current playbacks)

- `GET /api/v1/admin/sessions` (admin): who is playing what, on which device, with the track-by-track plan, the reasons, the encoder and the transcode speed.
  - No media URL, no token, no path: the list is for understanding, not for watching.
  - The title of private libraries will have to be hidden there once they exist (`authn-authz.md`): they do not exist yet.

### Added — 2026-11-06 (subtitle files)

- `.srt`, `.ass`, `.ssa` and `.vtt` files placed next to a film (`Film.fr.srt`, `Film.en.forced.srt`, `Subs` folder): listed in the detail page (`external`) and in `delivery.subtitles`.
  - Seen as soon as they are placed, without a new scan. A session already open only sees those present when it started.
  - Converted to WebVTT by the server itself: no process is launched on these files, and they work without FFmpeg.
  - UTF-8, UTF-16 and Windows-1252 (old French subtitles) are recognised. Markup other than bold, italic and underline is removed.

### Added — 2026-11-06 (text subtitles)

- Subtitles embedded in the file (SRT, ASS, mov_text, WebVTT…) served as WebVTT: `delivery.subtitles` and `GET /api/v1/media/s/{jeton}/subtitles/s3.vtt`.
  - Picture and sound do not change: direct playback stays direct. Changing subtitles needs neither a new session nor a restart.
  - First extraction: the whole file is read, 2 at a time, with the lines already known served meanwhile (`X-Subtitles-Complete`). Result kept between two startups, 1 GiB at most.
  - Plan reasons: `subtitle_converted`, `subtitle_style_lost` (ASS).
  - Bitmap subtitles (PGS, VobSub) remain undelivered: `subtitle_not_yet_supported`.

### Fixed — 2026-11-06

- `timeline_offset_ms` after a seek in video copy: it equalled the seek target whereas the video restarts from the previous key frame, up to a GOP length of difference (wrong position, and subtitles shifted by as much). It now equals the real start.

### Added — 2026-11-05 (folder picker)

- `GET /api/v1/libraries/browse` (admin): browses the server's folders to choose a source instead of typing a path.
  - Without a path: the drives on Windows; on Linux, `/` and the usual locations that exist here.
  - Folders only, never a file; hidden folders and NAS technical folders masked.
  - System areas and server data never listed, including through a symbolic link.
  - Same refusals as `test-path`, with the reason and its stable code (`reason_code`, `problem_code` for `test-path`); `media_hint` gives the number of media files at the first level, with limits so that a huge folder or a slow share does not block.

### Added — 2026-11-05 (batch 4b, software video encoding)

- Files the browser cannot decode are played: HEVC outside Safari, MPEG-2, videos too large for the client, quality reduced on request or by the remote policy. Output is H.264 High 8-bit in HLS fMP4, at the original definition within the client's limit, with the audio copied or converted.
- **Interlaced TV recordings**: deinterlaced (`yadif`), then encoded.
- **Colours**: the original SDR signalling is kept (tested). An **HDR** film that the client cannot display remains refused (`hdr_tonemap_unavailable`): no wrong colours until tone mapping is validated (phase 5).
- **Startup test** of the encoder (a few frames actually encoded); on failure, only the files that need it are refused.
- **Resources**: at most one encode per slice of 4 cores (at least 1), immediate refusal beyond that (`resources_exhausted`), never a queue. `conversion_speed` in the session: below 1, the player will wait.
- **Verified in real conditions** in the container (16 cores), on synthetic files: 1080p HEVC ready in 1.6 s, decoded from the URL, produced at 4.9 times real time; interlaced recording played; HDR10 refused with its reason. **Not yet in a real browser.** Speeds on real films and on a small machine remain to be measured.

### Added — 2026-11-05 (batch 4a, remux and audio conversion)

- **MKV** files and files whose sound the browser does not decode (AC-3, DTS, TrueHD…) are played, **without re-encoding the picture**: HLS fMP4 (`GET /api/v1/media/s/{jeton}/hls/{nom}`), video copied, audio copied or converted to AAC (channels kept within the client's limit). `internal/transcoding` supervises, `internal/transcoding/ffmpeg` alone knows the syntax.
- **Audio track choice**: a track other than the default goes through the remux (reason `audio_track_selection`), because a player given the file plays the default track. Before, the plan wrongly promised that track in direct playback.
- **Seek** `PATCH /api/v1/playback/sessions/{id}`: restarts the transcode at the requested position; `timeline_offset_ms` gives the film time at the start of the playlist.
- **Security**: ffmpeg receives the file by descriptor and sees no path; the names served are a fixed list; minimal environment; no engine detail in responses.
- **Resources**: 4 transcodes at most, never a queue (`resources_exhausted`); free space checked; disk budget per transcode; stop if no progress at all.
- **Failures**: when a session stops, expires or is abandoned, the process and its files disappear. After a `kill -9` of the server, ffmpeg dies with it (Linux); at restart, the directories are emptied and the sessions become `failed`: the client creates a new one at the saved position.
- **Interlaced video**: analysis now records `field_order` (migration 00014, normaliser at version 2, automatic reanalysis at the next scan). The plan refuses to copy these files (reason `video_interlaced`), because Chromium then produces random decoding errors. They will be playable with video encoding (batch 4b).
- `PROTOFLIX_TRANSCODE_DIR` (default `CACHE_DIR/transcode`, emptied at each startup).
- **Verified in real conditions** in the container, on a 10-minute H.264 + AC-3 MKV:
  - session ready in 378 ms, H.264 + AAC 5.1 output decoded by FFmpeg from the URL;
  - seek to 300 s in 475 ms;
  - ffmpeg with no path on its command line;
  - names outside the list refused (404);
  - no process or file left after the stop or a `kill -9`.

  **Not yet tried in a real browser**: the web player is not connected. These times come from a synthetic file on a local disk: to be measured on real films and on a NAS.

### Added — 2026-11-05 (batch 3a, direct playback)

- **Decision engine** `internal/playback.Decide` (`docs/media/playback-decision.md`): a pure function that produces a deterministic plan (direct play, remux or transcode) with all the reasons.
  - Profiles `web-chromium@1` (alias chrome, edge), `web-firefox@1`, `web-safari@1` and `conservative@1`; an unknown profile falls back to the conservative profile. The client's declaration can only restrict.
  - The requested quality limits and the remote policy limits apply.
  - Tested with a table of cases and with properties checked on 3,000 random inputs: determinism, a reason for everything that is not direct, no declaration can widen the profile.
- **Playback sessions** (migration 00013): `POST /api/v1/playback/plan-preview`, `POST /api/v1/playback/sessions`, `GET` (which renews the token) and `DELETE`.
  - Only direct play is run. A plan that would need a remux or a transcode answers `503 transcoder_unavailable` until phase 4.
- **File** `GET /api/v1/media/s/{jeton}/file`:
  - HMAC token tied to the session, valid for 4 h, which stops serving as soon as the session ends or expires;
  - Range, `ETag`, `If-Range`;
  - file opened through the source's confined root;
  - never a token in the logs.
- **Progress** `PUT …/progress`: idempotent (old events are ignored); resume per account (`ItemSummary.progress`, the last write wins across devices); watched at 90% (history). A session with no heartbeat becomes `stalled` after 30 s, then `expired` after 5 min.
- `PROTOFLIX_PLAYBACK_EXPERIMENTAL` (`true` by default): compatibility rules not yet measured decide, for lack of a bench. The plan says so (`support: experimental`).

### Fixed — 2026-11-05

- Real trial of TMDB with a real key (`docs/adr/0016-fournisseur-metadonnees.md`). It revealed three defects, now fixed:
  - a title written without an apostrophe in the file name ("d Amelie") went to validation instead of being recognised;
  - SVG logos, which the server refuses to serve, were being kept: only servable images are kept now;
  - **job queue**: a one-off job of a recurring type (`metadata.match_all`, launched when the module is enabled) rescheduled the type by colliding with the occurrence already planned, its result was not recorded and it restarted after its lease expired. Only the recurring occurrence reschedules itself now.
- Sort by title: "Alien", "Annie Hall" or "Amélie" were filed without their first letter, as if "A" were an article. Existing sort keys are recalculated once at start-up.

### Verified in real conditions (batch 3a)

In the container, with a real H.264/AAC MP4 file:
- file served identical byte for byte;
- `206 Partial Content` with `Content-Range`;
- ffprobe reads the film through the playback URL (20 s);
- forged token refused (403);
- resume position recorded at 7 s;
- URL refused after the stop (409);
- token absent from the logs;
- an MKV is refused with the reason `container_unsupported`.

### Added — 2026-11-05 (batch 2f, search and corrections)

- **Search** `GET /api/v1/search` (ADR 0015, accepted), with SQLite FTS5 (migration 00011):
  - by title, original title and genre; accents and case ignored;
  - all words required, the last one as a prefix ("dun par" finds "Dune: Part Two");
  - fragments of at least 3 characters inside titles ("xpans" finds "The Expanse");
  - permissions (libraries, age limit) applied in the query; operators typed in are ordinary text;
  - stable order and cursor pagination.
- **Measurement** on 50,000 titles, on the development machine: P50 14 ms, P95 103 ms (`docs/testing/benchmarks/search/`).
- **Manual corrections** `PATCH /api/v1/admin/items/{id}`: title, original title, sort title, year, synopsis, rating and genres.
  - Each correction becomes a locked value, taking priority over NFO files, TMDB and the file name.
  - A field sent as `null` hands control back to the other sources.
  - It also applies to seasons and episodes.
- A title awaiting validation stays that way until a choice or a correction is made, even if new files arrive.

### Changed — 2026-11-05 (project owner's request)

- Password: the minimum length goes from 12 to **8 characters**, with no composition rule. Very common passwords (local list), repeated characters, sequences (`12345678`), keyboard rows (`azertyuiop`) and the local part of the email address are now refused. Contract updated (`minLength: 8`).

### Added — 2026-11-05 (batch 2e, modules and TMDB)

- **Switchable modules** (ADR 0022, accepted):
  - catalogue, states (disabled, to configure, error, unavailable, active) and dependencies;
  - typed and validated settings, secrets encrypted at rest and never read back; `null` clears;
  - immediate check after a change, `modules.updated` event;
  - API `/api/v1/modules` and `/api/v1/admin/modules`.
- Shared **outbound client** (`internal/platform/outbound`): declared hosts only, private addresses refused after DNS (SSRF), no environment proxy, controlled redirects, HTTPS only, limited responses, spaced-out requests, key never written into errors.
- **Module `metadata.tmdb`** (ADR 0016), with the administrator's key:
  - search and title-and-year scoring; NFO identifiers used directly, IMDb and TVDB resolved;
  - ambiguous cases go into a validation queue (`GET /api/v1/admin/catalog/review`, choice by `POST /api/v1/admin/items/{id}/match`);
  - titles, summaries, genres and rating (country of the chosen language), for seasons and episodes too;
  - a new episode makes the series be requested again;
  - NFO files and manual corrections still take priority.
- **Images**: posters, backdrops, logos and episode thumbnails, served by `GET /api/v1/artwork/{id}` after a permission check. Downloaded on first use and cached in `PROTOFLIX_CACHE_DIR` (`DATA_DIR/cache` by default). SVG is refused.
- Age ratings move into a shared package (`internal/catalog/rating`).
- **Verified in real conditions** from the container: a fake key is refused by the real TMDB ("API key refused by TMDB"), and the key does not appear in clear text in the database. The rest of the TMDB flow is tested against a fake TMDB server. **Not yet validated with a real key.**

### Added — 2026-11-05 (batch 2d, catalogue)

- Layered catalogue (ADR 0014, accepted), migration 00009:
  - a title (film, series › season › episode, personal video) has editions, each edition has versions, each version has files;
  - metadata is kept per field, with its source (`metadata_values`);
  - TMDB, IMDb and TVDB identifiers are kept.
- Local identification (`docs/media/naming.md`), by the `catalog.identify` job queued after each scan:
  - **films**: title, year and edition taken from release names and "Title (Year)" folders;
  - **series**: `S01E02` and `1x02`, season folders;
  - **extras** (trailers, samples) kept out of the catalogue;
  - **NFO** files from Kodi, Jellyfin, Radarr and Sonarr, treated as hostile input;
  - **identical copies** grouped into a single version.
- Metadata arbitration: a locked value wins, then manual, then NFO, then provider, then file name.
- Age ratings (FR, MPA, TV, FSK) brought down to the levels 0, 10, 12, 16 and 18. A title with no rating is hidden under an age limit.
- API `GET /api/v1/items`, `/items/{id}` and `/items/{id}/children`:
  - filtered by the libraries visible to the account and its age limit; an invisible title answers 404;
  - sorts `added_desc`, `title_asc` (without the article) and `year_desc`, with a cursor tied to the sort;
  - availability `available`, `source_offline` or `missing`;
  - versions sorted from best to worst; labels and badges (2160p, HDR10, Dolby Vision, Atmos, 5.1, 7.1) taken from the analysis only;
  - detailed tracks, without any path.
- Verified in real conditions in the container, with 2 libraries:
  - Dune: 2 versions and the rating "12" taken from the NFO;
  - the trailer is left out;
  - the series is filed into seasons;
  - an unknown identifier answers 404.

### Changed — 2026-11-05 (front-end requests)

- Jobs expose `subject`: what they act on, in public identifiers only. For a scan or an analysis, it is `{kind: "source", id, library_id}`; for a global job, `null`. The front end no longer has to guess the library from the label. Migration 00008.
- `force` also lifts the `empty_root` protection, for the case of a folder that has really been emptied. Even when forced, nothing is deleted straight away: the files become missing and regain their identity if the folder comes back (tested).

### Added — 2026-11-05 (batch 2c, media analysis)

- `internal/mediaanalysis`: a technical description of a file, independent of ffprobe. It covers:
  - the container, duration and bitrate;
  - video tracks: codec, profile, resolution, exact frame rate (`24000/1001`), depth, colours, HDR (`hdr10`, `hlg`, `dolby_vision` with profile);
  - audio tracks: channels, layout, sample rate;
  - subtitles: text or image, forced, for the hard of hearing;
  - the language and title of the tracks, chapters.

  What is not found stays empty, never guessed. Embedded cover art is not counted as a video track.
- Confined ffprobe adapter: the file is passed as a descriptor, ffprobe sees no path and cannot open anything else. Timeout and outputs bounded.
- `media.analyze` job per source, queued after each completed scan:
  - results go into `media_analyses`, `media_streams` and `media_chapters` (migration 00007);
  - an unreadable file is marked `unreadable` and is not retried until it changes;
  - a result is ignored if the file changed during the analysis;
  - a new version of the normaliser restarts the analysis.
- `PROTOFLIX_FFPROBE_PATH` (by default the ffprobe next to ffmpeg, otherwise the one in `PATH`). Without ffprobe, files are indexed without analysis.
- Test image `deploy/docker/test.Dockerfile` (Go 1.27 and pinned FFmpeg 7.1.5). It is used by `check.sh --full` for tests on a generated corpus: h264/aac, 10-bit HEVC HDR10 and HLG, multi-track MKV with forced subtitles and chapters, corrupted and truncated files, a link outside the source. The Dolby Vision profile is checked on a hand-written ffprobe output (no free encoder).
- Verified in real conditions in the container: creating a library starts the scan and then the analysis. Two files are analysed in 191 ms; the corrupted file is marked unreadable.

### Added — 2026-11-05 (batch 2b, scanner)

- Source scanner (`internal/scanner`):
  - confined walk; only video and audio files are indexed;
  - ignored: temporary files (`.part`, `.!qB`, `.crdownload`…), hidden files, NAS technical folders (`@eaDir`, `#recycle`, `$RECYCLE.BIN`…).
- Files still being copied are put on hold ("settling"), then picked up by a follow-up scan.
- Renames and moves recognised by size and quick fingerprint: the file keeps its identity. Identical copies are never guessed.
- A missing file becomes "missing" and is deleted only after two full scans **and** 72 h of absence. An offline source is never scanned. A root that suddenly becomes empty or a mass disappearance stops the scan without changing anything, unless the scan is forced.
- Jobs `library.scan` (automatic when a library is created and when a folder is added) and `library.scan_all` (full daily reconciliation); `POST /api/v1/libraries/{id}/scan` with `kind` and `force`.
- Real file and byte counters in the administration view of the libraries. History of runs in `scan_runs`.

### Added — 2026-11-05 (batch 2a, libraries)

- `internal/storage`: read-only access confined to the root of each source by `os.Root`. `..` paths, absolute paths and outgoing symbolic links are refused. Roots are validated: absolute path, outside system areas, no overlap with `DATA_DIR` or with another source.
- Shared libraries (films, series, music, personal videos) and their sources. API `/api/v1/libraries`: list, detail, creation, rename, confirmed deletion (`X-Confirm-Delete`), adding and removing folders, testing a folder. An account only sees the libraries in its policy, without any path.
- Source probe every 2 minutes (job `library.probe_sources`): `online`, `unavailable`, `permission_denied` or `io_error`, with timestamp, detail and file system type. A source that goes down causes nothing to be deleted (verified in real conditions).
- Per-library permissions are now recorded (`policy_libraries`) and validated.
- `internal/platform/fsinfo`: file system detection, shared by the database and the libraries.

### Added — 2026-11-05 (batch 1f, checks)

- `server/scripts/check.sh`: gofmt, go vet, staticcheck v0.8.2, tests, govulncheck v1.9.0; with `--full`, also `-race` tests, sqlc drift detection and OpenAPI contract validation.
- Architecture test (`internal/archtest`): the rules of `domains.md` checked on the real import graph.
- Contract coverage test: every served route must appear in `api/openapi.yaml`.
- GitHub Actions workflow (`.github/workflows/server.yml`), written but not yet run (no remote repository).

### Security — 2026-11-05

- Go toolchain pinned to go1.27.3: govulncheck reported 13 standard library vulnerabilities (net/http, HTTP/2, crypto/tls, crypto/x509, html/template, mime/multipart) in go1.27.0, some of them reachable by the server.
- `golang.org/x/net` v0.62.0. One reported vulnerability remains in `golang.org/x/crypto` v0.58.0, not reachable by our code, fixed only in an unreleased version: to be updated at the next release.

### Added — 2026-11-05 (batch 1e, jobs)

- Durable job queue (ADR 0006, accepted): idempotent queueing, priorities, atomic acquisition, leases with heartbeat, retries with backoff and jitter, `failed` / `dead_letter`, cancellation (including while running), clean release on shutdown, recovery of expired leases, purge.
- Worker runner through the `jobs.Source` interface (ADR 0020): concurrency per type, timeouts, progress, panics recovered.
- Recurring maintenance `maintenance.purge_jobs` (daily).
- API `/api/v1/jobs` (paginated list, detail, attempts, retry, cancellation): the administrator sees everything, an account only its own jobs.
- SSE stream `/api/v1/events` filtered by account, with resume through `Last-Event-ID`, `resync` and a duration limited to 15 min.
- Measurements: 1,625 jobs/s; `kill -9` of a worker with no job lost (tested with a real process).
- Optional `Retry-After` for domain errors from other packages.

### Added — 2026-11-05 (batch 1d, identity)

- Individual accounts (ADR 0009): creation of the first administrator from the local network, single-use invitations (7 days), roles admin/adult/child, per-account permissions (age limit, remote access and maximum remote quality, quick code, private quota, downloads).
- Remembered devices and accounts: one session per account and device, locking of the other accounts on a shared device, unlocking by password or 4-digit quick code. The quick code is tied to the device, deleted after 5 failures and refused remotely by default.
- Opaque session tokens with rotation at each login or unlock; only their SHA-256 fingerprint is stored. `cookie` mode for browsers (`__Host-` prefix over HTTPS) and `token` mode for native clients.
- CSRF protection (allowed origin and double submit), in-memory attempt limiting with `Retry-After`, Argon2id with OWASP parameters and at most 4 simultaneous hashes.
- Audit log of administration actions.
- Endpoints: `/api/v1/setup`, `/auth/login`, `/auth/logout`, `/devices/current/accounts…`, `/me` (profile, password, quick code, devices), `/accounts` (admin), `/invitations` (admin) and `/invitations/by-code/{code}` (public).
- Configuration: `PROTOFLIX_LOCAL_NETWORKS`, `PROTOFLIX_ALLOWED_ORIGINS`.
- Generic domain errors (`httpapi.CodedError`) for future packages.

### Changed — 2026-11-05 (contract)

- Public invitations under `/api/v1/invitations/by-code/{code}`; revocation by `inv_…` identifier. Added `session_mode`, `PUT /me/password` and new error codes (`invalid_credentials`, `session_locked`, `setup_done`, `email_taken`, `device_unknown`, `csrf_rejected`).

### Decided — 2026-11-05

- ADR 0017 accepted: BitTorrent and debrid included. Torrents (`torrents_enabled`, enabled by default once the module is open), sharing (`seeding_enabled`, disabled by default, with ratio and duration limits) and the incoming port (`incoming_port_enabled`, disabled by default) are administration settings. New error code `torrents_disabled`.

### Added — 2026-11-05 (batch 1c, observability)

- OpenTelemetry v1.47.0: metrics in Prometheus format and traces exportable over OTLP/HTTP (`PROTOFLIX_OTLP_ENDPOINT`, disabled by default; with no destination, no span is recorded).
- Administration listener `PROTOFLIX_ADMIN_ADDR` (disabled by default): `/metrics` and `/debug/pprof/`. Warning if it is not on loopback.
- Metrics: HTTP request duration by route pattern (bounded labels, tested), requests in flight, SQLite writer wait and duration, transaction outcomes, connections per pool, `protoflix_build_info`, Go and process metrics.
- Server span per API request, named by route pattern; `traceparent` accepted only from a trusted proxy.
- Logs: `trace_id` and `span_id` added automatically; the access log writes the **route** and no longer the raw path (future playback tokens will not appear in it); duration in `duration_ms`.

### Added — 2026-11-05 (batch 1b, persistence)

- Embedded SQLite database (`modernc.org/sqlite` v1.61.1, SQLite 3.54.1): WAL, a single writer (`BEGIN IMMEDIATE`), a `query_only` read pool, `STRICT` tables.
- Instance lock `DATA_DIR/protoflix.lock`: a single coordinator per data directory, released by the system even after a hard stop.
- Refuses to start if `DATA_DIR` is on a network file system (Linux: NFS, SMB, CIFS, Ceph…; Windows: network drives and UNC paths).
- Embedded `goose` v3.29.0 migrations. First migration: `server_instance`, `settings`. A new database is initialised automatically; an existing database is migrated only by `protoflix migrate up` or with `PROTOFLIX_AUTO_MIGRATE=true`, after a verified backup. A database newer than the binary is refused.
- Commands `migrate up|status` and `backup create|verify|restore` (restore keeps the old database).
- `/readyz` checks the database.
- UUIDv7 identifiers and prefixed public form (ADR 0008).
- Typed queries generated by `sqlc` 1.31.1 (`server/scripts/sqlc.sh`).
- Pilot bench, pure Go against cgo (`docs/testing/benchmarks/sqlite-drivers/`).

### Changed — 2026-11-05

- Docker image: `PROTOFLIX_AUTO_MIGRATE=true`; the data directory is created in the image with the `nonroot` owner (without this, a named volume was not writable).
- At start-up the server checks that it can write to `DATA_DIR`, with an explicit message.
- Contract: debrid route for downloads (`route`, `caching` state, Mega-Debrid account on the admin side, global settings, pause/resume of a whole queue) and trailers (`trailers` in a title's detail). ADR 0017 completed: the debrid connector is subject to human validation.

- **Database: embedded SQLite instead of PostgreSQL** (ADR 0019, replaces 0004), for an installation and updates with no database to administer. ADR 0002, 0005, 0006, 0008, 0013 and 0015 revised.
- Architecture of a coordinator plus optional remote workers through an internal API (ADR 0020).
- Contract: `has_quick_code`, `last_device_name`, technical sheet per version, `next_episode_id`, `POST /api/v1/playback/plan-preview`.

### Added — 2026-11-05

- Architecture file (phase 0): overview, domains, data model, flows, roadmap, risks (`docs/architecture/`).
- ADR 0001 to 0018 (`docs/adr/`), including the individual accounts model (0009), the Downloads module (0017, human validation required) and the private library (0018).
- Preliminary OpenAPI 3.1 contract (`api/openapi.yaml`) and API conventions (`docs/api/`).
- Media, security, operations and testing documentation (`docs/media/`, `docs/security/`, `docs/operations/`, `docs/testing/`).
- Go server skeleton (`server/`): subcommands `serve`, `migrate` (not implemented), `config check` and `version`; validated `PROTOFLIX_*` configuration; JSON logs; `problem+json` errors; `/livez`, `/readyz`, `/api/v1/server/info`; graceful shutdown.
- Deployment: hardened systemd unit and distroless Dockerfile with `compose.yaml` (`deploy/`), not tested in real conditions.

