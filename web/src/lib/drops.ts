import { useSyncExternalStore } from 'react'
import { invalidate } from '../api/store'
import { downloadsResource } from '../api/resources/downloads'
import { t } from '../i18n'
import { api, ApiError, csrfToken } from './api'
import { onAccountLeft } from './accountTraces'
import type { ApiDownload } from './downloads'

/*
 * Files dropped on Films, Séries and Musique (ADR 0047). What is dropped is
 * grouped (a file or an archive alone, a folder, each archive of a folder on
 * its own), announced to the server, which makes each group a download, then
 * sent in pieces at their offset, as « Ma bibliothèque » does (ADR 0018).
 * The paths of a folder go with the files but never become paths there.
 * The queue lives outside the page: browsing elsewhere does not stop it.
 */

/** What the site sends: a video, a sound, a ZIP or a RAR. The server decides from the bytes. */
const videoName = /\.(mkv|mp4|m4v|avi|mov|wmv|ts|m2ts|mts|webm|mpe?g|flv|ogv|vob|iso)$/i
const audioName = /\.(flac|mp3|m4a|aac|ogg|oga|opus|wav|aiff?|wma|ape|wv|dsf|alac|mka)$/i
const archiveName = /\.(zip|rar)$/i

export const isSent = (name: string) => videoName.test(name) || audioName.test(name) || archiveName.test(name)
export const isArchive = (name: string) => archiveName.test(name)

/** One file found in what was dropped, with its path from the dropped item (a folder's name first). */
export type Found = { path: string; file: File }

/** One group: what becomes one download. */
export type Group = { name: string; files: Found[] }

/**
 * Groups what was dropped: a file or an archive alone is one group, a folder
 * is one (an album stays one item, one question at most), and an archive
 * inside a folder goes on its own (its extraction follows one download).
 * What is neither video, sound nor archive is left aside.
 */
export function group(found: Found[]): { groups: Group[]; skipped: number } {
  const groups: Group[] = []
  const folders = new Map<string, Found[]>()
  let skipped = 0
  for (const f of found) {
    const name = f.path.split('/').pop() ?? f.path
    if (!isSent(name)) {
      skipped++
      continue
    }
    const slash = f.path.indexOf('/')
    if (slash < 0 || isArchive(name)) {
      groups.push({ name, files: [{ path: name, file: f.file }] })
      continue
    }
    const top = f.path.slice(0, slash)
    const list = folders.get(top) ?? []
    list.push(f)
    folders.set(top, list)
  }
  for (const [top, files] of folders) {
    // At most 500 files a download (the server's bound): a bigger folder goes in parts.
    for (let i = 0; i < files.length; i += 500) groups.push({ name: top, files: files.slice(i, i + 500) })
  }
  return { groups, skipped }
}

export type DropKind = 'movies' | 'series' | 'music'
export type DropTarget = { id: string; name: string }

/** The libraries of a kind this account may drop into: anywhere for an administrator, else where downloads are open. */
export function dropTargets(libs: { id: string; name: string; kind: string; accepts_downloads?: boolean }[], kind: DropKind, isAdmin: boolean): DropTarget[] {
  return libs.filter((l) => l.kind === kind && (isAdmin || l.accepts_downloads)).map((l) => ({ id: l.id, name: l.name }))
}

/* ---------- Reading a drop ---------- */

type Entry = FileSystemEntry
const isFile = (e: Entry): e is FileSystemFileEntry => e.isFile
const isDir = (e: Entry): e is FileSystemDirectoryEntry => e.isDirectory

function readAll(dir: FileSystemDirectoryEntry): Promise<Entry[]> {
  const reader = dir.createReader()
  const out: Entry[] = []
  return new Promise((resolve, reject) => {
    // readEntries answers in batches (100 in Chrome) until an empty one.
    const next = () =>
      reader.readEntries((batch) => {
        if (!batch.length) return resolve(out)
        out.push(...batch)
        next()
      }, reject)
    next()
  })
}

const fileOf = (e: FileSystemFileEntry) => new Promise<File>((resolve, reject) => e.file(resolve, reject))

async function walk(e: Entry, prefix: string, out: Found[], depth: number) {
  const path = prefix ? `${prefix}/${e.name}` : e.name
  if (isFile(e)) {
    out.push({ path, file: await fileOf(e) })
  } else if (isDir(e) && depth < 32 && out.length < 5000) {
    for (const child of await readAll(e)) await walk(child, path, out, depth + 1)
  }
}

/**
 * Reads a drop. The entries must be taken while the drop event runs: the
 * browser empties them after. Folders are read through webkitGetAsEntry,
 * where it exists; otherwise only the files themselves come.
 */
export function readDrop(dt: DataTransfer): Promise<Found[]> {
  const entries: Entry[] = []
  const loose: File[] = []
  for (const item of Array.from(dt.items ?? [])) {
    if (item.kind !== 'file') continue
    const entry = item.webkitGetAsEntry?.()
    if (entry) entries.push(entry)
    else {
      const f = item.getAsFile()
      if (f) loose.push(f)
    }
  }
  if (!entries.length && !loose.length) loose.push(...Array.from(dt.files ?? []))
  return (async () => {
    const out: Found[] = loose.map((file) => ({ path: file.name, file }))
    for (const e of entries) await walk(e, '', out, 0)
    return out
  })()
}

/** Whether a drag carries files (and not text or a card of the page). */
export const carriesFiles = (dt: DataTransfer | null) => !!dt && Array.from(dt.types).includes('Files')

/* ---------- The queue ---------- */

export type DropState = 'announcing' | 'sending' | 'waiting' | 'paused' | 'done' | 'failed'

export type Drop = {
  key: string
  /** The download it became, once announced. */
  id?: string
  name: string
  size: number
  sent: number
  state: DropState
  error?: string
  files: Found[]
  library: string
}

type Destination = { library_id: string } | { private: true }

/** A piece: big enough to keep a link busy, small enough that a cut loses little. */
const PIECE = 16 * 1024 * 1024
const TRIES = 6
/** Drops announced and not finished, by their files: a new drop of the same goes on. */
const MEMORY = 'protoflix.drops' // i18n-ignore: storage key

let drops: Drop[] = []
const listeners = new Set<() => void>()
let seq = 0
const live = new Map<string, XMLHttpRequest>()

function emit() {
  drops = [...drops]
  for (const l of listeners) l()
}
function patch(key: string, change: Partial<Drop>) {
  drops = drops.map((d) => (d.key === key ? { ...d, ...change } : d))
  for (const l of listeners) l()
}
const find = (key: string) => drops.find((d) => d.key === key)

/** The signature of a group: what makes a new drop the same as an earlier one. */
export function signature(library: string, files: Found[]) {
  return JSON.stringify([library, ...files.map((f) => [f.path, f.file.size, f.file.lastModified])])
}

function remembered(): Record<string, string> {
  try {
    return JSON.parse(localStorage.getItem(MEMORY) ?? '{}') as Record<string, string>
  } catch {
    return {}
  }
}
function remember(sig: string, id: string | null) {
  const m = remembered()
  if (id) m[sig] = id
  else delete m[sig]
  // Only the last ones matter: a drop is finished or abandoned long before.
  const keys = Object.keys(m)
  for (const k of keys.slice(0, Math.max(0, keys.length - 50))) delete m[k]
  try {
    localStorage.setItem(MEMORY, JSON.stringify(m))
  } catch {
    /* private browsing: no resumption after a reload */
  }
}

/** Why the server refused, in the person's words. */
export function dropReason(e: unknown) {
  const m = t.downloads.drop.errors
  if (e instanceof ApiError) {
    switch (e.code) {
      case 'upload_unsafe':
        return m.unsafe
      case 'too_large':
        return m.tooLarge
      case 'private_quota_exceeded':
        return m.quota
      case 'disk_full':
        return m.disk
      case 'destination_not_allowed':
        return m.destination
      case 'forbidden':
      case 'download_forbidden':
        return m.forbidden
      case 'library_offline':
        return m.offline
      case 'too_many_downloads':
        return m.tooMany
    }
    if (e.status === 0) return m.network
  }
  return m.failed
}

type Answer = { status: number; code: string; offset: number; complete: boolean }

/** One piece sent, with its progress: fetch says nothing of what has left. */
function sendPiece(d: Drop, n: number, offset: number, base: number) {
  const file = d.files[n].file
  return new Promise<Answer>((resolve, reject) => {
    const x = new XMLHttpRequest()
    live.set(d.key, x)
    x.open('PATCH', `/api/v1/downloads/${encodeURIComponent(d.id!)}/files/${n}`)
    x.withCredentials = true
    x.setRequestHeader('Content-Type', 'application/offset+octet-stream')
    x.setRequestHeader('Upload-Offset', String(offset))
    x.setRequestHeader('X-CSRF-Token', csrfToken())
    x.upload.onprogress = (e) => patch(d.key, { sent: base + offset + e.loaded })
    x.onload = () => {
      live.delete(d.key)
      let code = x.status === 204 ? '' : `http_${x.status}`
      try {
        if (x.responseText) code = (JSON.parse(x.responseText) as { code?: string }).code ?? code
      } catch {
        /* not JSON */
      }
      resolve({ status: x.status, code, offset: Number(x.getResponseHeader('Upload-Offset') ?? offset), complete: x.getResponseHeader('Upload-Complete') === '1' })
    }
    x.onerror = () => {
      live.delete(d.key)
      reject(new ApiError(0, 'network', ''))
    }
    x.onabort = () => {
      live.delete(d.key)
      reject(new DOMException('aborted', 'AbortError'))
    }
    x.send(file.slice(offset, Math.min(file.size, offset + PIECE)))
  })
}

type FileState = { index: number; size_bytes: number; offset_bytes: number }

/** Where the server stands for each file of a drop. */
const where = (id: string) => api<{ files: FileState[] }>(`/api/v1/downloads/${encodeURIComponent(id)}/files`).then((r) => r.files)

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms))

/** Sends a drop to its end, a pause, or a refusal that trying again does not mend. */
async function run(key: string) {
  let d = find(key)
  if (!d?.id) return
  patch(key, { state: 'sending', error: undefined })
  let tries = 0
  for (;;) {
    d = find(key)
    if (!d || d.state !== 'sending') return
    let states: FileState[]
    try {
      states = await where(d.id!)
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) return finish(key, 'failed', t.downloads.drop.errors.failed)
      if (++tries > TRIES) return finish(key, 'failed', dropReason(e))
      await wait(Math.min(15_000, 1000 * 2 ** (tries - 1)))
      continue
    }
    const before = (n: number) => states.slice(0, n).reduce((s, f) => s + f.size_bytes, 0)
    const next = states.find((f) => f.offset_bytes < f.size_bytes)
    if (!next) return finish(key, 'done') // every byte is there: the queue goes on
    patch(key, { sent: states.reduce((s, f) => s + f.offset_bytes, 0) })
    try {
      let offset = next.offset_bytes
      for (;;) {
        const r = await sendPiece(d, next.index, offset, before(next.index))
        if (r.status === 204) {
          tries = 0
          offset = r.offset
          if (r.complete) return finish(key, 'done')
          if (offset >= next.size_bytes) break
          continue
        }
        if (r.code === 'upload_offset_mismatch' || r.code === 'upload_busy') break // ask where it stands
        if (r.code === 'upload_complete') return finish(key, 'done')
        if (r.code === 'download_paused') return patch(key, { state: 'paused' })
        if (r.status === 404 || r.status === 403 || r.status === 413 || r.status === 422 || r.status === 507) {
          return finish(key, 'failed', dropReason(new ApiError(r.status, r.code, '')))
        }
        throw new ApiError(r.status, r.code, '')
      }
    } catch (e) {
      if (e instanceof DOMException && e.name === 'AbortError') return
      if (++tries > TRIES) return finish(key, 'failed', dropReason(e))
      await wait(Math.min(15_000, 1000 * 2 ** (tries - 1)))
    }
  }
}

function finish(key: string, state: 'done' | 'failed', error?: string) {
  const d = find(key)
  patch(key, { state, error, ...(state === 'done' && d ? { sent: d.size } : {}) })
  if (d && state === 'done') remember(signature(d.library, d.files), null)
  invalidate(downloadsResource)
}

/** One at a time: the link is shared, and the others keep their place. */
let pumping = false
async function pump() {
  if (pumping) return
  pumping = true
  try {
    for (;;) {
      const next = drops.find((d) => d.state === 'waiting' && d.id)
      if (!next) return
      await run(next.key)
    }
  } finally {
    pumping = false
  }
}

/** The drop of an earlier visit, if the server still has it with the same files. */
async function earlier(sig: string, files: Found[]): Promise<string | null> {
  const id = remembered()[sig]
  if (!id) return null
  try {
    const states = await where(id)
    if (states.length === files.length && states.every((s, i) => s.size_bytes === files[i].file.size)) return id
  } catch {
    /* gone: announced again */
  }
  remember(sig, null)
  return null
}

/**
 * Sends groups to a library (or the caller's own space). Each is announced
 * on its own: one refused does not stop the others. Returns what was refused.
 */
export async function addDrops(groups: Group[], dest: Destination): Promise<{ name: string; why: string }[]> {
  const library = 'library_id' in dest ? dest.library_id : 'private' // i18n-ignore: API word
  const refused: { name: string; why: string }[] = []
  for (const g of groups) {
    const key = `drop${++seq}`
    const size = g.files.reduce((s, f) => s + f.file.size, 0)
    drops = [{ key, name: g.name, size, sent: 0, state: 'announcing', files: g.files, library }, ...drops]
    emit()
    const sig = signature(library, g.files)
    let id = await earlier(sig, g.files)
    if (!id) {
      try {
        const body = {
          ...('library_id' in dest ? { destination_library_id: dest.library_id } : { destination: 'private' }), // i18n-ignore: API word
          files: g.files.map((f) => ({ path: f.path, size_bytes: f.file.size })),
        }
        const r = await api<{ download: ApiDownload }>('/api/v1/downloads/uploads', { method: 'POST', body })
        id = r.download.id
        remember(sig, id)
      } catch (e) {
        const why = dropReason(e)
        refused.push({ name: g.name, why })
        patch(key, { state: 'failed', error: why })
        continue
      }
    }
    patch(key, { id, state: 'waiting' })
    invalidate(downloadsResource)
  }
  void pump()
  return refused
}

/** Goes on with a drop resumed from the queue, if this page still holds its files. */
export function resumeDrop(downloadId: string) {
  const d = drops.find((x) => x.id === downloadId && (x.state === 'paused' || x.state === 'failed'))
  if (!d) return false
  patch(d.key, { state: 'waiting', error: undefined })
  void pump()
  return true
}

/** Stops sending a drop paused or removed from the queue. */
export function stopDrop(downloadId: string, removed = false) {
  const d = drops.find((x) => x.id === downloadId)
  if (!d) return
  live.get(d.key)?.abort()
  if (removed) {
    remember(signature(d.library, d.files), null)
    drops = drops.filter((x) => x.key !== d.key)
    emit()
  } else patch(d.key, { state: 'paused' })
}

/** Whether this page holds the files of a drop (it can then resume it). */
export const holdsDrop = (downloadId: string) => drops.some((d) => d.id === downloadId && d.state !== 'done')

export function useDrops() {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    () => drops,
  )
}

/** The queue as it is now (outside React). */
export const dropsNow = () => drops

/** Forgets the queue: another account, or none (audit V1, zone 7), and the tests. Sends under way stop. */
export function resetDrops() {
  for (const x of live.values()) x.abort()
  live.clear()
  drops = []
  seq = 0
  emit()
}

// The files one account was sending, by their local names, are not the next one's.
onAccountLeft(resetDrops)
