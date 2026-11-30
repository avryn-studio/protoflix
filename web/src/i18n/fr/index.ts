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
import type manage from './manage'
import type server from './server'
import type migration from './migration'

/** What every page reads: in the first load. */
export const fr = { common, units, errors, shell, auth, account, catalog, title, player, tv, downloads, ui }

/** The management console's text (manage, server): its own chunk, fetched on entering /admin (dict.ts). */
export type FrConsole = { manage: typeof manage; server: typeof server; migration: typeof migration }
