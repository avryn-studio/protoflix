/**
 * Downloads demo artwork from TMDB and converts it to web-sized WebP.
 *
 *   node scripts/fetch-demo-media.mjs <raw-download-dir>
 *
 * Originals land in <raw-download-dir> (keep it outside the repo);
 * optimised files are written to public/media/.
 *
 * These images are for local development and demos only: they are
 * copyrighted by their owners and served through TMDB, whose terms
 * require attribution and restrict commercial use. In the product,
 * artwork comes from the server's ArtworkAssets, not from this folder.
 */
import { mkdir, writeFile, access } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import sharp from 'sharp'

const raw = process.argv[2]
if (!raw) {
  console.error('usage: node scripts/fetch-demo-media.mjs <raw-download-dir>')
  process.exit(1)
}

const root = path.dirname(path.dirname(fileURLToPath(import.meta.url)))
const out = path.join(root, 'public', 'media')
const TMDB = 'https://image.tmdb.org/t/p'

/**
 * Output presets. Sources are always TMDB originals (4K when the
 * uploader provided it); each asset is written at 1x and 2x widths so
 * the browser can pick through srcset: 4K screens get 3840 px backdrops,
 * everyone else downloads the lighter file.
 */
const presets = {
  backdrop: { widths: [1920, 3840], quality: 72 },
  still: { widths: [800, 1600], quality: 74 },
  logo: { widths: [760, 1520], quality: 88 },
  poster: { widths: [400, 800], quality: 76 },
}

/** [output name, preset, TMDB file path] */
const assets = [
  // Featured (hero): textless backdrop + title logo
  ['mandalorian-backdrop', 'backdrop', '/9zcbqSxdsRMZWHYtyCd1nXPr2xq.jpg'],
  ['mandalorian-logo', 'logo', '/lPaux407iZ85GADTeFV2wc5yBxQ.png'],
  ['dune2-backdrop', 'backdrop', '/l6b9YZEokZl1nt7q0pprrur6btG.jpg'],
  ['dune2-logo', 'logo', '/eYvF1LhPKuoBxOAmWjFTAK7EPWl.png'],
  ['br2049-backdrop', 'backdrop', '/mVr0UiqyltcfqxbAUcLl9zWL8ah.jpg'],
  ['br2049-logo', 'logo', '/gUoDt6GggEFXVzdyDTyF8ggrEm8.png'],
  ['interstellar-backdrop', 'backdrop', '/8sNiAPPYU14PUepFNeSNGUTiHW.jpg'],
  ['interstellar-logo', 'logo', '/4Hu4w5p0mwL2Wvyk3gqu2JRDGHl.png'],
  ['arcane-backdrop', 'backdrop', '/5cvnxEHT3e39DvT6ARw4GNCFrB0.jpg'],
  ['arcane-logo', 'logo', '/jXLNOzeEA8AoJy92dJTUUZXTMxK.png'],

  // Continue watching: textless stills
  ['tlou-still', 'still', '/lY2DhbA7Hy44fAKddr06UrXWWaQ.jpg'],
  ['severance-still', 'still', '/ixgFmf1X59PUZam2qbAfskx2gQr.jpg'],
  ['andor-still', 'still', '/quCeAmVQHfsdcYkicbxZWVauCVb.jpg'],
  ['foundation-still', 'still', '/7NNNXo0qG2SqH4JoG7GPvJ2hzes.jpg'],

  // Browse grid: posters
  ['poster-interstellar', 'poster', '/1pnigkWWy8W032o9TKDneBa3eVK.jpg'],
  ['poster-inception', 'poster', '/aej3LRUga5rhgkmRP6XMFw3ejbl.jpg'],
  ['poster-avatar', 'poster', '/7N8L80OaG8EBTDdRBjGqT8PBzCM.jpg'],
  ['poster-matrix', 'poster', '/pEoqbqtLc4CcwDUDqxmEDSWpWTZ.jpg'],
  ['poster-madmax', 'poster', '/oLy2V6AWSEfdPgKOtrSGnwB3Q2R.jpg'],
  ['poster-endgame', 'poster', '/qXekTarZKRrVfnBwhS6xevt6BGU.jpg'],
  ['poster-gotg', 'poster', '/9a6fGeSV5kffyNPPMWCPhLOhLdJ.jpg'],
  ['poster-blackpanther', 'poster', '/g94IcdzPswTYl1ISdgn2EwvaZtt.jpg'],
  ['poster-hungergames', 'poster', '/fWG9Jqqintc8jQj4XzWNMPjIxzf.jpg'],
  ['poster-nowayhome', 'poster', '/jwfDFqzxBkXC5bERBZrCEfK9iii.jpg'],
  ['poster-ironman', 'poster', '/uZrsDJkn0PPnGc51fQhtCqwPPVM.jpg'],
  ['poster-infinitywar', 'poster', '/hSfuKPtyEryeFzapZ8UgZd4aESu.jpg'],
]

await mkdir(raw, { recursive: true })
await mkdir(out, { recursive: true })

const exists = (p) => access(p).then(() => true, () => false)

for (const [name, presetName, file] of assets) {
  const preset = presets[presetName]
  const src = path.join(raw, `${name}${path.extname(file)}`)
  if (!(await exists(src))) {
    const res = await fetch(`${TMDB}/original${file}`)
    if (!res.ok) throw new Error(`${name}: HTTP ${res.status}`)
    const type = res.headers.get('content-type') ?? ''
    if (!type.startsWith('image/')) throw new Error(`${name}: unexpected content-type ${type}`)
    await writeFile(src, Buffer.from(await res.arrayBuffer()))
  }
  const meta = await sharp(src).metadata()
  const sizes = []
  for (const width of preset.widths) {
    const dest = path.join(out, `${name}-${width}.webp`)
    const info = await sharp(src)
      .resize({ width, withoutEnlargement: true })
      .webp({ quality: preset.quality, effort: 5, alphaQuality: 90 })
      .toFile(dest)
    sizes.push(`${info.width}w ${(info.size / 1024).toFixed(0)} Ko`)
  }
  const flag = presetName === 'backdrop' && meta.width < 3840 ? '  <- source < 4K' : ''
  console.log(`${name.padEnd(24)} source ${meta.width}x${meta.height}  ->  ${sizes.join(' | ')}${flag}`)
}
