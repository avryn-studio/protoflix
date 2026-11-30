// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from './api'
import { addDrops, dropReason, dropsNow, dropTargets, group, resetDrops, signature } from './drops'
import type { Drop, Found } from './drops'

const file = (name: string, size = 4, lastModified = 1) => new File([new Uint8Array(size)], name, { lastModified })
const found = (path: string, size = 4): Found => ({ path, file: file(path.split('/').pop()!, size) })

describe('what is sent of a drop', () => {
  it('makes a file, an archive and a folder one download each', () => {
    const { groups, skipped } = group([
      found('Le Film (2020).mkv'),
      found('album.rar'),
      found('Mon Album/01 - Intro.flac'),
      found('Mon Album/CD2/02 - Suite.flac'),
      found('Mon Album/cover.jpg'),
      found('Mon Album/bonus.zip'),
      found('lisez-moi.txt'),
    ])
    expect(groups.map((g) => [g.name, g.files.map((f) => f.path)])).toEqual([
      ['Le Film (2020).mkv', ['Le Film (2020).mkv']],
      ['album.rar', ['album.rar']],
      // An archive in a folder goes alone: its extraction follows one download.
      ['bonus.zip', ['bonus.zip']],
      ['Mon Album', ['Mon Album/01 - Intro.flac', 'Mon Album/CD2/02 - Suite.flac']],
    ])
    expect(skipped).toBe(2)
  })

  it('cuts a folder of more than 500 files in parts', () => {
    const many = Array.from({ length: 1001 }, (_, i) => found(`Pack/${i}.mp3`))
    expect(group(many).groups.map((g) => g.files.length)).toEqual([500, 500, 1])
  })

  it('offers the libraries of the page’s kind this account may fill', () => {
    const libs = [
      { id: 'a', name: 'Films', kind: 'movies', accepts_downloads: true },
      { id: 'b', name: 'Films des enfants', kind: 'movies', accepts_downloads: false },
      { id: 'c', name: 'Musique', kind: 'music', accepts_downloads: true },
    ]
    expect(dropTargets(libs, 'movies', false).map((l) => l.id)).toEqual(['a'])
    expect(dropTargets(libs, 'movies', true).map((l) => l.id)).toEqual(['a', 'b'])
    expect(dropTargets(libs, 'series', true)).toEqual([])
  })

  it('says refusals in words', () => {
    expect(dropReason(new ApiError(422, 'upload_unsafe', ''))).toMatch(/chemin|path/i)
    expect(dropReason(new ApiError(507, 'disk_full', ''))).toMatch(/place|room/i)
    expect(dropReason(new ApiError(0, 'network', ''))).toMatch(/connexion|connection/i)
  })

  it('knows the same files again', () => {
    const a = [found('A/1.mp3'), found('A/2.mp3')]
    expect(signature('lib', a)).toBe(signature('lib', [found('A/1.mp3'), found('A/2.mp3')]))
    expect(signature('lib', a)).not.toBe(signature('other', a))
    expect(signature('lib', a)).not.toBe(signature('lib', [found('A/1.mp3'), found('A/2.mp3', 5)]))
  })
})

/* A server in memory: announces, offsets, pieces; the first piece is cut once. */
type Server = { files: { size: number; have: number }[]; announced: unknown[]; cutOnce: boolean; pieces: number }
let server: Server

class FakeXHR {
  status = 0
  responseText = ''
  upload = { onprogress: null as null | ((e: { loaded: number }) => void) }
  onload: null | (() => void) = null
  onerror: null | (() => void) = null
  onabort: null | (() => void) = null
  private url = ''
  private headers: Record<string, string> = {}
  private resHeaders: Record<string, string> = {}
  withCredentials = false
  open(_m: string, url: string) {
    this.url = url
  }
  setRequestHeader(k: string, v: string) {
    this.headers[k] = v
  }
  getResponseHeader(k: string) {
    return this.resHeaders[k] ?? null
  }
  abort() {
    this.onabort?.()
  }
  send(body: Blob) {
    const n = Number(this.url.split('/').pop())
    const f = server.files[n]
    const offset = Number(this.headers['Upload-Offset'])
    setTimeout(() => {
      server.pieces++
      if (server.cutOnce) {
        // Half the piece arrives, then the connection breaks.
        server.cutOnce = false
        f.have += Math.floor(body.size / 2)
        return this.onerror?.()
      }
      if (offset !== f.have) {
        this.status = 409
        this.responseText = JSON.stringify({ code: 'upload_offset_mismatch' })
      } else {
        f.have += body.size
        this.status = 204
        if (server.files.every((x) => x.have >= x.size)) this.resHeaders['Upload-Complete'] = '1'
      }
      this.resHeaders['Upload-Offset'] = String(f.have)
      this.onload?.()
    }, 0)
  }
}

beforeEach(() => {
  server = { files: [], announced: [], cutOnce: false, pieces: 0 }
  vi.stubGlobal('XMLHttpRequest', FakeXHR)
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init: { method?: string; body?: string }) => {
      const json = (status: number, v: unknown) => new Response(JSON.stringify(v), { status, headers: { 'Content-Type': 'application/json' } })
      if (url === '/api/v1/downloads/uploads' && init.method === 'POST') {
        const body = JSON.parse(init.body!) as { files: { path: string; size_bytes: number }[] }
        server.announced.push(body)
        if (body.files.some((f) => f.path.includes('..'))) return json(422, { code: 'upload_unsafe' })
        server.files = body.files.map((f) => ({ size: f.size_bytes, have: 0 }))
        return json(201, { download: { id: 'dl_1' }, files: [] })
      }
      if (url.endsWith('/files')) {
        return json(200, { files: server.files.map((f, i) => ({ index: i, size_bytes: f.size, offset_bytes: Math.min(f.have, f.size) })) })
      }
      return json(200, [])
    }),
  )
})

afterEach(() => {
  resetDrops()
  vi.unstubAllGlobals()
  localStorage.clear()
})

/** Waits until the drop named so is in one of these states. */
async function until(test: (d: Drop | undefined) => boolean) {
  for (let i = 0; i < 400; i++) {
    const d = currentDrops()[0]
    if (test(d)) return d
    await new Promise((r) => setTimeout(r, 5))
  }
  throw new Error(`still ${JSON.stringify(currentDrops()[0]?.state)}`)
}

const currentDrops = dropsNow

describe('sending a drop', () => {
  it('announces the files, then sends every byte, file after file', async () => {
    const refused = await addDrops([{ name: 'Album', files: [found('Album/1.mp3', 10), found('Album/2.mp3', 7)] }], { library_id: 'lib_1' })
    expect(refused).toEqual([])
    expect(server.announced).toEqual([{ destination_library_id: 'lib_1', files: [{ path: 'Album/1.mp3', size_bytes: 10 }, { path: 'Album/2.mp3', size_bytes: 7 }] }])
    const d = await until((x) => x?.state === 'done')
    expect(d?.sent).toBe(17)
    expect(server.files.map((f) => f.have)).toEqual([10, 7])
  })

  it('goes on from where the server stands after a cut', async () => {
    server.cutOnce = true
    await addDrops([{ name: 'Film.mkv', files: [found('Film.mkv', 20)] }], { library_id: 'lib_1' })
    await until((x) => x?.state === 'done')
    expect(server.files[0].have).toBe(20) // the half that arrived is not sent twice
  }, 10_000)

  it('keeps a refused drop out, and says why', async () => {
    const refused = await addDrops([{ name: 'x', files: [found('../x.mkv')] }], { library_id: 'lib_1' })
    expect(refused).toHaveLength(1)
    expect(refused[0].why).toMatch(/chemin|path/i)
    expect(currentDrops()[0].state).toBe('failed')
  })

  it('resumes a drop of the same files without announcing it again', async () => {
    const files = [found('Film.mkv', 20)]
    localStorage.setItem('protoflix.drops', JSON.stringify({ [signature('lib_1', files)]: 'dl_1' }))
    server.files = [{ size: 20, have: 12 }]
    await addDrops([{ name: 'Film.mkv', files }], { library_id: 'lib_1' })
    await until((x) => x?.state === 'done')
    expect(server.announced).toEqual([])
    expect(server.files[0].have).toBe(20)
  })
})
