import type fr from '../fr/migration'
import { count } from '../plural'

const migration: typeof fr = {
  title: 'Coming from Jellyfin, Emby or Plex',
  description: 'Bring over what everyone has watched, where they stopped, their favourites and your metadata corrections. The old server is never changed.',
  kinds: { jellyfin: 'Jellyfin', emby: 'Emby', plex: 'Plex' },
  source: {
    title: (s: string) => `${s} server`,
    kind: 'Server software',
    url: 'Address',
    urlHint: { jellyfin: 'The one you open in the browser, for example http://192.168.1.20:8096', emby: 'The one you open in the browser, for example http://192.168.1.20:8096', plex: 'The server’s on your network, port 32400, for example http://192.168.1.20:32400 (not app.plex.tv)' },
    key: { jellyfin: 'API key', emby: 'API key', plex: 'Plex token (X-Plex-Token)' },
    keyHint: {
      jellyfin: 'In Jellyfin: Dashboard, API Keys, then +. It is never stored here.',
      emby: 'In Emby: Dashboard, then API Keys. It is never stored here.',
      plex: 'The server owner’s. In Plex Web, open a film, ⋯, Get Info, then View XML: the token ends the address, after X-Plex-Token=. It is never stored here, and plex.tv is never contacted.',
    },
    showKey: 'Show the key',
    hideKey: 'Hide the key',
    preview: 'Dry run',
    previewAgain: 'Run the dry run again',
    /** After source_is_jellyfin or source_is_emby: the other source, then the same dry run. */
    switchTo: (s: string) => `Choose ${s} and try again`,
    reading: (s: string) => `Reading ${s}…`,
    /** Plex: one GET to plex.tv for the friends' tokens, only if the administrator agrees. */
    plexTV: 'Also ask plex.tv for friends’ positions',
    plexTVHint: 'A single read at plex.tv, with your token: it gives each friend’s token for this server. Nothing is written there, and those tokens are not kept. Free, no Plex Pass. Managed users (Plex Home) are not in it: for them, only what they watched.',
    scanFirst: 'Scan your ProtoFlix libraries first: a file they have not seen yet will find no match.',
  },
  summary: {
    title: 'What the import would do',
    dryRun: (s: string) => `Dry run: nothing was written, neither here nor on ${s}.`,
    server: (name: string, s: string, version: string) => `${name}, ${s} ${version}`,
    total: 'Films, series and episodes',
    byPath: 'By their path',
    byIDs: 'By TMDB, IMDb or TVDB',
    byName: 'By file name',
    unmatched: 'No match',
    /** Works whose metadata the source locked, found here: they become manual corrections. */
    locked: 'Locked metadata',
    /** How asking plex.tv went, when it did not work: the migration went on without it. */
    plexTV: {
      refused: 'plex.tv refused your token (unclaimed server, or another account’s token): friends only get what they watched.',
      unreachable: 'plex.tv did not answer: friends only get what they watched.',
    },
  },
  folders: {
    title: 'Folders',
    hint: (s: string) => `If ${s} sees your files under another path than ProtoFlix does, say where each folder is here.`,
    found: 'Found in a library',
    notFound: 'No ProtoFlix library here',
    create: 'Create this library',
    createNamed: (name: string) => `Create the “${name}” library`,
    created: 'Library created, scanning',
    createdHint: 'Once the scan is over (Tasks), preview again: the titles will match by their path.',
    addElsewhere: 'Add in Libraries',
    from: (s: string) => `Path ${s} sees`,
    to: 'Path ProtoFlix sees',
    proposed: 'proposed',
    add: 'Add a rewrite',
    remove: 'Remove this rewrite',
  },
  users: {
    title: 'Accounts',
    hint: (s: string) => `Each ${s} user joins a ProtoFlix account. Those without one yet are left out.`,
    admin: 'admin',
    disabled: 'disabled',
    account: (name: string) => `ProtoFlix account for ${name}`,
    skip: 'Do not bring over',
    byName: 'found by name',
    /** The only administrator on both sides: linked without a name in common. */
    byAdmin: 'the only administrator on both sides',
    createThem: 'Invite them from Users, then preview again once their account exists.',
    you: 'proposed: your account',
    played: 'Watched',
    inProgress: 'In progress',
    favorites: 'Favourites',
    nothing: 'Nothing watched, nothing in progress, no favourites',
    ratio: (matched: number, total: number) => `${matched} of ${total}`,
    /** Plex accounts other than the owner: the server's history only. */
    partial: (s: string) => `${s} gives only what they watched and when, not where they stopped.`,
    notTaken: (n: number) => count('en', n, 'favourite episode with no place in My list', 'favourite episodes with no place in My list'),
  },
  unmatched: {
    title: 'No match',
    none: 'Everything found its match.',
    more: (n: number) => `and ${count('en', n, 'other', 'others')}`,
    tried: 'Looked for here:',
    episode: (series: string, season: number, number: number) => `${series}, season ${season}, episode ${number}`,
    kinds: { movie: 'Film', series: 'Series', episode: 'Episode' },
  },
  run: {
    import: 'Import',
    importing: 'Importing…',
    done: 'Import finished',
    written: (progress: number, history: number, list: number, locked = 0) =>
      `${count('en', progress, 'playback state', 'playback states')}, ${count('en', history, 'viewing in the history', 'viewings in the history')}, ${count('en', list, 'work in My list', 'works in My list')}` +
      (locked > 0 ? `, ${count('en', locked, 'locked metadata field', 'locked metadata fields')}.` : '.'),
    kept: (n: number) => `${count('en', n, 'state already up to date in ProtoFlix kept', 'states already up to date in ProtoFlix kept')}.`,
    again: 'You can run the import again safely: it never writes the same thing twice, and keeps what ProtoFlix has that is more recent.',
    noAccount: 'No user has a ProtoFlix account: nothing would be imported.',
  },
  notTaken: {
    title: 'What does not come over',
    text: (s: string) => `Passwords (unreadable in ${s}), devices and sessions, plugins and their settings, live TV, chosen pictures. Accounts themselves are not created: invite everyone first. Playlists and collections will come in a later version.`,
    plex: 'Passwords and plex.tv accounts (invite everyone first), the resume positions of accounts other than the owner’s, the Watchlist and ratings, settings, live TV, chosen pictures. Plex has no favourites. Playlists and collections will come in a later version.',
  },
  errors: {
    source_unauthorized: (s: string) => `${s} refuses this API key.`,
    source_forbidden: (s: string) => `This key does not have ${s}’s administration rights.`,
    source_unreachable: (s: string) => `${s} does not answer at this address.`,
    source_unexpected: (s: string) => `This address does not answer like a ${s} server.`,
    /** The other product answers: said before the key is ever tried (review V1, 6.8). */
    source_is_jellyfin: (s: string) => `This server is a Jellyfin, not an ${s}: choose Jellyfin as the source.`,
    source_is_emby: (s: string) => `This server is an Emby, not a ${s}: choose Emby as the source.`,
    source_not_plex: () => 'This server is not a Plex Media Server. For Jellyfin or Emby, choose them as the source.',
    source_not_supported: () => 'This source is not supported yet.',
    migration_running: () => 'A migration is already running.',
    bad_request: () => 'The address must start with http:// or https://, and the key cannot be empty.',
  },
  offline: 'Migration happens on a ProtoFlix server: sign in with an administrator account.',
}

export default migration
