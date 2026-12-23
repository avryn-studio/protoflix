import { readFileSync, writeFileSync } from 'node:fs'
import { createServer } from 'node:http'
import type { Server } from 'node:http'
import { join, resolve } from 'node:path'
import { STATE_DIR } from './env.ts'

/*
 * A film database for the scenarios, in place of TMDB: a few invented works, answered by
 * this computer. The server of the scenarios is built with its TMDB client pointed here
 * (`go build -overlay`: the sources, and every other build, keep the real addresses).
 * Nothing leaves the machine, and no real key is used.
 */

export const FILMS_PORT = Number(process.env.E2E_FILMS_PORT ?? 8199)

/** What the server takes as a key; the database here accepts any. */
export const FILMS_KEY = '0123456789abcdef'.repeat(2)

/** The `-overlay` file of `go build`: the TMDB client of the scenarios. */
export function overlay(): string {
  const source = resolve(import.meta.dirname, '..', '..', 'server', 'internal', 'metadata', 'tmdb', 'tmdb.go')
  const mark = '\tif o.APIBase == "" {'
  const code = readFileSync(source, 'utf8')
  if (code.split(mark).length !== 2) throw new Error('e2e: the TMDB client changed, e2e/films.ts no longer knows where to point it')
  const here = `http://127.0.0.1:${FILMS_PORT}`
  const changed = join(STATE_DIR, 'tmdb.go')
  writeFileSync(changed, code.replace(mark, `\to.APIBase, o.ImageBase = "${here}/3", "${here}/img"\n\to.HTTP = outbound.New(outbound.Options{Hosts: []string{"127.0.0.1"}, AllowPrivate: true, AllowHTTP: true, MaxBody: 8 << 20})\n${mark}`))
  const file = join(STATE_DIR, 'overlay.json')
  writeFileSync(file, JSON.stringify({ Replace: { [source]: changed } }))
  return file
}

type Work = { id: number; name: string; year: number; overview: string; seasons?: number }

export const works: Work[] = [
  { id: 910001, name: 'La Traversée du sel', year: 2022, overview: 'Une caravane suit une route que plus aucune carte ne montre.' },
  { id: 910002, name: 'La Traversée', year: 1987, overview: 'Deux sœurs passent la frontière de nuit. Un titre au résumé volontairement long, pour voir comment la page le coupe : elles marchent, se perdent, se retrouvent, et comprennent au matin que la frontière avait été déplacée pendant leur voyage, sans que personne ne pense à les prévenir.' },
  { id: 920001, name: 'Les Traversées ordinaires de Marguerite Vandenbroucke-Saint-Aubin', year: 2019, overview: 'Une série au titre très long.', seasons: 3 },
]

const isSeries = (w: Work) => w.seasons !== undefined
const date = (y: number) => `${y}-03-04`
const entry = (w: Work) => ({
  id: w.id,
  overview: w.overview,
  popularity: 10,
  poster_path: `/${w.id}.jpg`,
  ...(isSeries(w) ? { name: w.name, original_name: w.name, first_air_date: date(w.year) } : { title: w.name, original_title: w.name, release_date: date(w.year) }),
})

/** Answers what the server's TMDB client asks, until closed. [poster] is any picture. */
export async function filmDatabase(poster: Buffer): Promise<Server> {
  const plain = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
  const server = createServer((req, res) => {
    const url = new URL(req.url ?? '/', 'http://x')
    const json = (body: unknown, status = 200) => res.writeHead(status, { 'Content-Type': 'application/json' }).end(JSON.stringify(body))
    if (url.pathname.startsWith('/img/')) return res.writeHead(200, { 'Content-Type': 'image/jpeg' }).end(poster)
    const [, , part, second, third] = url.pathname.split('/')
    if (part === 'configuration') return json({ images: {} })
    if (part === 'search') {
      const q = plain(url.searchParams.get('query') ?? '')
      return json({ results: works.filter((w) => isSeries(w) === (second === 'tv') && plain(w.name).includes(q)).map(entry) })
    }
    const w = works.find((x) => String(x.id) === second && isSeries(x) === (part === 'tv'))
    if (!w) return json({ status_code: 34 }, 404)
    if (third) return json({ results: [], titles: [], posters: [], backdrops: [], logos: [], episodes: [] })
    return json({
      ...entry(w),
      genres: [{ name: 'Drame' }],
      images: {},
      external_ids: {},
      ...(isSeries(w) && { seasons: Array.from({ length: w.seasons! }, (_, i) => ({ season_number: i + 1, name: `Saison ${i + 1}`, episode_count: 8, air_date: date(w.year + i) })) }),
    })
  })
  await new Promise<void>((done, fail) => server.once('error', fail).listen(FILMS_PORT, '127.0.0.1', done))
  return server
}
