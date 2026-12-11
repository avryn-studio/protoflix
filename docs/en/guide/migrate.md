<!-- translated from docs/guide/migrate.md sha256:201f392a3587a125447b22f658d60267c9c8a11a38d8f2419fbe76da51374296 -->

# Coming from Jellyfin, Emby or Plex

ProtoFlix can bring over from a Jellyfin, Emby or Plex server what everyone has watched, where they stopped, their favourites and your metadata corrections. The old server is only read: nothing is written to it, and the two can run side by side for as long as needed. You first look at a dry run, which writes nothing, then you import.

## What comes over, and what does not

What comes over, for each user linked to a ProtoFlix account:

- **Films and episodes watched**, and an entry in the history when the old server knows the date of the last viewing.
- **Resume positions** of films and episodes in progress.
- **Favourites**, which become **My list**. A favourite episode has no place there (My list holds films and series): the dry run counts it separately. Plex has no favourites.

And for the whole server, **locked metadata**: the title, original title, sort title, year, synopsis and genres you corrected and locked on the old server become manual corrections here. A field you already corrected in ProtoFlix keeps your correction.

What does not come over: passwords (unreadable in Jellyfin and Emby, kept by plex.tv for Plex), devices and sessions, plugins and their settings, live TV, chosen pictures. The accounts themselves, playlists and collections do not come over yet either.

### Plex accounts other than yours

ProtoFlix reads Plex with its owner's token. The owner gets everything back: watched, positions and dates. The server's other accounts (managed users, friends) get back **what they watched and when**, from the server's history, but **not their resume positions**, which Plex gives only with their own token. An episode marked as watched by hand, without being played, is not in that history either. The dry run says so under each of these accounts.

For **friends** (plex.tv accounts you share the server with), tick **Also ask plex.tv for friends’ positions**. ProtoFlix then makes a single read at plex.tv, with your token: this server's share list, which gives each friend's token. It then reads each friend's state on your server, positions included. Nothing is written at plex.tv, and those tokens are forgotten once the reading is over. It is free: no Plex Pass, no subscription. **Managed users** (Plex Home) are not in it: their token can only be had by switching user at plex.tv, which ProtoFlix does not do. For them, only what they watched. Without the switch, plex.tv is never contacted. If plex.tv refuses (unclaimed server) or does not answer, the dry run says so and the migration goes on without it.

## Before you start

1. **Create your libraries in ProtoFlix and let the scan finish** (see [adding your films and series](library.md)). A file ProtoFlix has not seen yet will find no match. The dry run can also create the missing libraries for you (see below).
2. **Create a ProtoFlix account for each person** whose history you want to bring over: invite them from **Users** (see [the accounts](users.md)). A user without a ProtoFlix account is left out.
3. **Create an API key on the old server**, with an administrator account:
   - in Jellyfin: Dashboard, API Keys, then +;
   - in Emby: Dashboard, then API Keys;
   - in Plex there is no key to create: take the server owner's **token**. In Plex Web, signed in with that account, open a film, **⋯**, **Get Info**, then **View XML**. The address of the page that opens ends with `X-Plex-Token=…`: the token is what follows the `=` sign. It stops working if you change the Plex password or sign out all devices.

The key (or the token) is sent with each read of the old server. ProtoFlix never stores it, nor writes it to its log.

## Reading the old server

1. Account menu, **Server admin**, **Libraries**, then **Coming from Jellyfin, Emby or Plex** at the top of the page. On a server that is still empty, the home page offers the same link.
2. Under **Server software**, choose **Jellyfin**, **Emby** or **Plex**.
3. **Address**: the one you open in the browser, for example `http://192.168.1.20:8096`. For Plex, the server's on your network, port 32400 (`http://192.168.1.20:32400`), not `app.plex.tv`. The ProtoFlix server is the one that contacts it: it must be reachable from its machine.
4. **API key** (or **Plex token**): paste the key or token found above.
5. Click **Dry run**.

![The migration form, with the choice between Jellyfin and Emby, the address and the API key](../../captures/migrer-source.webp "Reading the old server")

If you picked the wrong software, ProtoFlix says so ("This server is a Jellyfin, not an Emby") and offers **Choose Jellyfin and try again**. With Plex chosen in front of another server, it says "This server is not a Plex Media Server", before sending the token.

## Reading the dry run

The dry run says "nothing was written, neither here nor on" the old server. It shows how many films, series and episodes found their match, and how:

- **By their path**: the same file, in the same place (once the folders are rewritten, see below). This is the surest.
- **By TMDB, IMDb or TVDB**: the work's identifiers, when the file was renamed or moved.
- **By file name**: a name that exists only once in the catalogue (with the same size, when both servers know it).
- **No match**: the list at the bottom of the page gives each title and the path where it was looked for.

When the old server has locked metadata, **Locked metadata** says how many of those works found theirs here (for example "12 of 14").

![The dry run summary, with the number of titles found by path, by identifiers and by name](../../captures/migrer-apercu.webp "What the import would do")

## Folders

Jellyfin or Emby often sees your files under another path than ProtoFlix does: another mount point, a Docker container, another machine. The **Folders** section lists each folder of the old server:

- **Found in a library**: nothing to do.
- **No ProtoFlix library here**: either the path differs, or the library does not exist yet.

For a path that differs, write a rewrite: on the left **Path Jellyfin sees** (or **Path Emby sees**), on the right the **Path ProtoFlix sees**. The server proposes some itself when it is obvious (same last folder name): they carry the word **proposed**. **Add a rewrite** adds a row. Then run the dry run again with **Run the dry run again**.

For a missing library, **Create this library** creates it with the old server's name, kind and folders. Wait for its scan to finish (**Jobs** page), then run the dry run again. A library of a kind ProtoFlix does not know is added by hand, with **Add in Libraries**.

![The Folders section, with a rewritten folder and a library to create](../../captures/migrer-dossiers.webp "Rewriting the folders")

## Accounts

The **Accounts** section lists the users of the old server, with what was found for each: **Watched**, **In progress**, **Favourites** (for example "120 of 134").

- A user with the same name as a ProtoFlix account is linked to it on its own ("found by name").
- If the old server has only one administrator and ProtoFlix only one, they are linked to each other ("the only administrator on both sides"): a Plex owner is often called "Administrator". Otherwise, the dry run proposes your account for the old server's administrator ("proposed: your account").
- For the others, choose the ProtoFlix account in the list, or **Do not bring over**.

An account created in the meantime (an invitation accepted) shows in the list after **Run the dry run again**.

![The Accounts section, with one user linked by name and another left out](../../captures/migrer-comptes.webp "Linking each user to an account")

## Importing

1. When the dry run suits you, click **Import** at the bottom of the page. ProtoFlix reads the old server again and writes what found its match.
2. **Import finished** gives the number of playback states, viewings in the history, works added to My list and locked metadata fields.

You can run the import again safely: it never writes the same thing twice, and keeps what ProtoFlix has that is more recent. This is useful if you keep watching on the old server for a few days, or after adding a library or an account. Each import is recorded in the server's log.

## When it does not work

| Message | What to do |
|---|---|
| Jellyfin refuses this API key | Check the key, or create a new one. |
| This key does not have administration rights | Create the key with an administrator account of the old server. |
| Jellyfin does not answer at this address | Check the address and the port from the ProtoFlix machine. Under Docker, `localhost` means the container, not the machine: give the machine's address on the network. |
| This address does not answer like a Jellyfin server | The address leads to something else (another service, a sign-in page). |
| This server is not a Plex Media Server | The address leads to a Jellyfin, an Emby or something else. For Plex, give the server's port 32400, not `app.plex.tv`. |
| Plex refuses this API key | The token has expired (password changed, devices signed out): take it again with **View XML**. |
| The address must start with http:// or https:// | Add `http://` or `https://` in front of the address. |
| No user has a ProtoFlix account | Invite the people from **Users**, or link at least one user to an account. |
| A migration is already running | Wait for the previous one to finish. |
| Many titles with no match | Check that the scan is over and that each folder is **Found in a library**, then run the dry run again. |
