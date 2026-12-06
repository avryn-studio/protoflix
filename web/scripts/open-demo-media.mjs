// The public demo's pictures (VITE_DEMO=open, protoflix.club/essayer/): frames
// of the Blender Foundation's open movies (CC-BY), taken by
// site/scripts/open-demo/make.sh at full size, made into the sizes
// lib/media.ts asks for (openWidths) in public/open.
//
//   node scripts/open-demo-media.mjs <folder of the frames>
//
// The folder holds <film>/img/<second>.png, as make.sh leaves them.
import { existsSync, mkdirSync } from 'node:fs'
import { join, resolve } from 'node:path'
import sharp from 'sharp'

const src = process.argv[2]
if (!src) throw new Error('usage: node scripts/open-demo-media.mjs <folder of the frames>')
const out = resolve(import.meta.dirname, '../public/open')
mkdirSync(out, { recursive: true })

/* Which frame makes which picture; x: where the poster's 2:3 crop sits across the frame, 0..1. */
const PICK = {
  sintel: { dir: 'sintel', backdrop: 330, still: 315, poster: { at: 315, x: 0.45 } },
  tos: { dir: 'tears-of-steel', backdrop: 390, still: 435, poster: { at: 225, x: 0.5 } },
  bbb: { dir: 'big-buck-bunny', backdrop: 135, still: 75, poster: { at: 180, x: 0.44 } },
  ed: { dir: 'elephants-dream', backdrop: 405, still: 330, poster: { at: 450, x: 0.52 } },
  caminandes: { dir: 'caminandes-gran-dillama', backdrop: 45, still: 30, poster: { at: 30, x: 0.42 } },
}

const webp = (img, width, file) => img.clone().resize({ width }).webp({ quality: 80, effort: 6 }).toFile(join(out, file))

for (const [key, p] of Object.entries(PICK)) {
  if (!existsSync(join(src, p.dir, 'img'))) {
    console.log(`${key} : pas d'images dans ${p.dir}/img, passé`)
    continue
  }
  const frame = (s) => sharp(join(src, p.dir, 'img', `${s}.png`))
  const b = frame(p.backdrop)
  await webp(b, 960, `${key}-backdrop-960.webp`)
  await webp(b, 1920, `${key}-backdrop-1920.webp`)
  const st = frame(p.still)
  await webp(st, 800, `${key}-still-800.webp`)
  await webp(st, 1600, `${key}-still-1600.webp`)
  // the poster: a 2:3 cut of the frame's full height
  const f = frame(p.poster.at)
  const { width, height } = await f.metadata()
  const w = Math.round((height * 2) / 3)
  const left = Math.max(0, Math.min(width - w, Math.round(width * p.poster.x - w / 2)))
  const cut = sharp(await f.extract({ left, top: 0, width: w, height }).toBuffer())
  await webp(cut, 400, `poster-${key}-400.webp`)
  await webp(cut, 720, `poster-${key}-720.webp`)
  console.log(key)
}
