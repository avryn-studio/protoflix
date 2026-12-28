import common from './common'
import units from './units'
import errors from './errors'
import shell from './shell'
import auth from './auth'
import account from './account'
import catalog from './catalog'
import title from './title'
import player from './player'
import tv from './tv'
import downloads from './downloads'
import ui from './ui'
import type books from './books'
import type myLibrary from './myLibrary'
import type manage from './manage'
import type server from './server'
import type migration from './migration'
import type serverModules from './serverModules'

/** What every page reads: in the first load. */
export const fr = { common, units, errors, shell, auth, account, catalog, title, player, tv, downloads, ui }

/**
 * The management console's text (manage, server): two chunks of their own, fetched together on
 * entering /admin (dict.ts); `server` is server.ts and serverModules.ts (the modules and the studio).
 */
export type FrConsole = { manage: typeof manage; server: typeof server & typeof serverModules; migration: typeof migration }

/** The books' pages and their reader: fetched with them (dict.ts, loadBooksText). */
export type FrBooks = { books: typeof books }

/** The private space: fetched with it (dict.ts, loadMyLibraryText). */
export type FrMyLibrary = { myLibrary: typeof myLibrary }
