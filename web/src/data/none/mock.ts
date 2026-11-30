import type * as Demo from '../mock'

/*
 * The demo catalogue, empty: what the production build uses instead of
 * data/mock.ts (VITE_DEMO=false, vite.config.ts). Same names and types, no
 * content, so no demo title, account or figure ever ships.
 */
export { art } from '../../design/scenes'
export const featured: typeof Demo.featured = []
export const resume: typeof Demo.resume = []
export const browseItems: typeof Demo.browseItems = []
export const categories: readonly (typeof Demo.categories)[number][] = []
export const notifications: typeof Demo.notifications = []
export const profiles: typeof Demo.profiles = []
export const libraries: typeof Demo.libraries = []
export const sessions: typeof Demo.sessions = []
export const jobs: typeof Demo.jobs = []
export const health: typeof Demo.health = {
  version: '',
  build: '',
  uptime: '',
  ffmpeg: '',
  database: '',
  cpu: { model: '', cores: 0, load: 0 },
  memory: { usedGb: 0, totalGb: 0 },
  gpu: null,
  accel: [],
  storage: [],
  dependencies: [],
}
export const activity: typeof Demo.activity = []
export const pendingMatches: typeof Demo.pendingMatches = []
export const libraryArt: typeof Demo.libraryArt = {}
