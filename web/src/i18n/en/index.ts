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

/** The console's text (manage, server) is its own chunk, fetched beside this one: see en/console.ts. */
export const en = { common, units, errors, shell, auth, account, catalog, title, player, tv, downloads, ui }
