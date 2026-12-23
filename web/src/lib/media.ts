/**
 * Responsive sources for artwork in public/media.
 *
 * Every asset exists at a 1x and a 2x width (see scripts/fetch-demo-media.mjs);
 * the browser picks one from `srcSet` + `sizes`, so a 4K screen gets the
 * 3840 px backdrop while a laptop downloads the ~100 Ko version.
 * Once the server serves ArtworkAssets, only this module changes.
 */

const widths = {
  backdrop: [1920, 3840],
  still: [800, 1600],
  logo: [760, 1520],
  poster: [400, 800],
} as const

export type MediaKind = keyof typeof widths

/*
 * The public demo (VITE_DEMO=open) draws its pictures from frames of 1080p
 * films (public/open, scripts/open-demo-media.mjs): no wider than the source.
 */
const OPEN = import.meta.env.VITE_DEMO_OPEN === 'true'
const openWidths: Record<MediaKind, readonly [number, number]> = {
  backdrop: [960, 1920],
  still: [800, 1600],
  logo: [760, 1520],
  poster: [400, 720],
}

/** The widths the server makes of its artwork; any other is refused (400). */
const serverWidths = [360, 720, 1440, 2880] as const
/** Without sizes, a sensible width per kind. */
const serverDefault: Record<MediaKind, number> = { backdrop: 1440, still: 720, logo: 720, poster: 360 }

/** The server's images that take ?w=: artwork, people's photos, sagas' artwork, a download's guessed work, a title to request. */
const resizable = /^\/api\/v1\/(artwork\/|people\/[^/]+\/photo|collections\/[^/]+\/artwork\/|downloads\/[^/]+\/image|me\/requests\/titles\/[^/]+\/poster)/

export function mediaSrc(name: string, kind: MediaKind) {
  // Server artwork: the server resizes it (?w=360|720|1440|2880, frontend.md D5); the browser
  // takes the smallest width that fills the space at the screen's density.
  if (resizable.test(name)) {
    const at = (w: number) => `${name}${name.includes('?') ? '&' : '?'}w=${w}`
    return { src: at(serverDefault[kind]), srcSet: serverWidths.map((w) => `${at(w)} ${w}w`).join(', ') }
  }
  // Any other address (an image already sized elsewhere): as is.
  if (name.startsWith('/') || name.startsWith('http')) return { src: name, srcSet: undefined }
  const [w1x, w2x] = OPEN ? openWidths[kind] : widths[kind]
  const dir = `${import.meta.env.BASE_URL}${OPEN ? 'open' : 'media'}`
  return {
    src: `${dir}/${name}-${w1x}.webp`,
    srcSet: `${dir}/${name}-${w1x}.webp ${w1x}w, ${dir}/${name}-${w2x}.webp ${w2x}w`,
  }
}
