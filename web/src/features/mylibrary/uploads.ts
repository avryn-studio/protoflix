import { useSyncExternalStore } from 'react'
import { invalidate, resource } from '../../api/store'
import { api, ApiError, csrfToken } from '../../lib/api'
import { bookCountResource } from '../../lib/books'
import type { ApiBook } from '../../lib/books'
import { musicAlbumsResource, musicCountResource } from '../../lib/music'
import type { ApiAlbum } from '../../lib/music'
import { t } from '../../i18n'

/*
 * Uploads to « Ma bibliothèque » (ADR 0018): the core of tus without its
 * library. A file is announced (its size is reserved against the quota
 * before a byte leaves), then sent in pieces at their offset; after a cut,
 * HEAD says where the server stands and the upload goes on from there.
 * The queue lives outside the page: browsing elsewhere does not stop it.
 */

export type ApiUpload = {
  id: string
  filename: string
  size_bytes: number
  offset_bytes: number
  updated_at: string
}
export type Space = {
  library_id?: string
  quota_bytes: number
  used_bytes: number
  reserved_bytes: number
  uploads: ApiUpload[]
}

/** The account's space: its quota, what it holds, the uploads the server keeps open. */
export const spaceResource = resource<[], Space>({
  name: 'me.library',
  fetch: (_, signal) => api('/api/v1/me/library', { signal }), // i18n-ignore: API path
  fresh: 15_000,
})

/** The videos of the space; its music is read through /music with the same library_id. */
type Page<T> = { items: T[]; next_cursor?: string }
export type PrivateVideo = {
  id: string
  title: string
  duration_ms?: number
  artwork?: { kind: string; url: string; dominant_color?: string }[]
}
export const privateVideosResource = resource<[string], PrivateVideo[]>({
  name: 'me.library.videos',
  fetch: async ([lib], signal) => {
    const out: PrivateVideo[] = []
    let cursor: string | undefined
    do {
      const q = `/api/v1/items?library_id=${encodeURIComponent(lib)}&kind=personal_video&limit=200${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}` // i18n-ignore: API path
      const page = await api<Page<PrivateVideo>>(q, { signal })
      out.push(...page.items)
      cursor = page.next_cursor
    } while (cursor && out.length < 2000)
    return out
  },
  fresh: 30_000,
  events: { 'catalog.changed': 'signal' },
})

export const privateBooksResource = resource<[string], ApiBook[]>({
  name: 'me.library.books',
  fetch: ([lib], signal) => api<Page<ApiBook>>(`/api/v1/books?library_id=${encodeURIComponent(lib)}&sort=added&limit=200`, { signal }).then((p) => p.items), // i18n-ignore: API path
  fresh: 15_000,
  events: { 'catalog.changed': 'signal' },
})

export const privateAlbumsResource = resource<[string], ApiAlbum[]>({
  name: 'me.library.albums',
  fetch: ([lib], signal) => api<Page<ApiAlbum>>(`/api/v1/music/albums?library_id=${encodeURIComponent(lib)}&sort=recent&limit=200`, { signal }).then((p) => p.items), // i18n-ignore: API path
  fresh: 30_000,
  events: { 'catalog.changed': 'signal' },
})

/** A photo of the space (schema Photo): its place and camera come from the file, shown to its owner alone. */
export type PrivatePhoto = {
  id: string
  name: string
  content_type: string
  size_bytes: number
  width: number
  height: number
  /** The camera's local time, without a zone: « 2024-07-14T15:30:00 ». */
  taken_at: string | null
  location: { latitude: number; longitude: number } | null
  camera?: string
  /** EXIF orientation of the original; thumbnails are already upright. */
  orientation: number
  url: string
  thumbnail_url: string
  created_at: string
}

/** The photos, newest first. No event says a photo arrived: the end of its upload reads them again. */
export const privatePhotosResource = resource<[], PrivatePhoto[]>({
  name: 'me.library.photos',
  fetch: async (_, signal) => {
    const out: PrivatePhoto[] = []
    let cursor: string | null | undefined
    do {
      const q = `/api/v1/me/library/photos?limit=200${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}` // i18n-ignore: API path
      const page = await api<{ items: PrivatePhoto[]; next_cursor: string | null }>(q, { signal })
      out.push(...page.items)
      cursor = page.next_cursor
    } while (cursor && out.length < 5000)
    return out
  },
  fresh: 30_000,
})

/** What the space shows changed: read it all again. */
export function refreshSpace() {
  invalidate(spaceResource)
  invalidate(privatePhotosResource)
  invalidate(privateVideosResource)
  invalidate(privateAlbumsResource)
  invalidate(privateBooksResource)
  invalidate(bookCountResource)
  invalidate(musicAlbumsResource)
  invalidate(musicCountResource)
}

/* ---------- The queue ---------- */

export type JobState = 'sending' | 'waiting' | 'paused' | 'done' | 'failed' | 'lost'
export type Job = {
  /** The server's upload id, once announced. */
  id?: string
  /** Stable for React, before and after the announce. */
  key: string
  name: string
  size: number
  sent: number
  state: JobState
  /** Why it stopped (failed): said to the person. */
  error?: string
  file?: File
}

/** A piece: big enough to keep a link busy, small enough that a cut loses little. */
const PIECE = 16 * 1024 * 1024
const TRIES = 5

let jobs: Job[] = []
const listeners = new Set<() => void>()
const live = new Map<string, XMLHttpRequest>()
let seq = 0

function emit() {
  jobs = [...jobs]
  for (const l of listeners) l()
}
function patch(key: string, change: Partial<Job>) {
  jobs = jobs.map((j) => (j.key === key ? { ...j, ...change } : j))
  for (const l of listeners) l()
}
const find = (key: string) => jobs.find((j) => j.key === key)

/** Why the server refused, in the person's words. */
function reason(e: unknown) {
  const m = t.catalog.myLibrary.errors
  if (e instanceof ApiError) {
    switch (e.code) {
      case 'quota_exceeded':
        return m.quota
      case 'storage_full':
        return m.disk
      case 'unsupported_media_type':
        return m.type
      case 'not_media':
        return m.notMedia
      case 'too_many_uploads':
        return m.tooMany
      case 'private_library_disabled':
        return m.disabled
      case 'photo_too_large':
        return m.photoTooLarge
    }
    if (e.status === 0) return m.network
  }
  return m.failed
}

/** One piece sent, with its progress: fetch says nothing of what has left. */
function sendPiece(job: Job, file: File, offset: number) {
  return new Promise<{ offset: number; complete: boolean }>((resolve, reject) => {
    const x = new XMLHttpRequest()
    live.set(job.key, x)
    x.open('PATCH', `/api/v1/me/library/uploads/${encodeURIComponent(job.id!)}`)
    x.withCredentials = true
    x.setRequestHeader('Content-Type', 'application/offset+octet-stream')
    x.setRequestHeader('Upload-Offset', String(offset))
    x.setRequestHeader('X-CSRF-Token', csrfToken())
    x.upload.onprogress = (e) => patch(job.key, { sent: offset + e.loaded })
    x.onload = () => {
      live.delete(job.key)
      if (x.status === 204) {
        return resolve({
          offset: Number(x.getResponseHeader('Upload-Offset') ?? offset),
          complete: x.getResponseHeader('Upload-Complete') === '1',
        })
      }
      let code = `http_${x.status}`
      try {
        code = (JSON.parse(x.responseText) as { code?: string }).code ?? code
      } catch {
        /* not JSON */
      }
      reject(new ApiError(x.status, code, x.statusText))
    }
    x.onerror = () => {
      live.delete(job.key)
      reject(new ApiError(0, 'network', ''))
    }
    x.onabort = () => {
      live.delete(job.key)
      reject(new DOMException('aborted', 'AbortError'))
    }
    x.send(file.slice(offset, Math.min(file.size, offset + PIECE)))
  })
}

/** Where the server stands for this upload. */
async function where(id: string) {
  const r = await fetch(`/api/v1/me/library/uploads/${encodeURIComponent(id)}`, { method: 'HEAD', credentials: 'include', cache: 'no-store' })
  if (!r.ok) throw new ApiError(r.status, r.status === 404 ? 'not_found' : `http_${r.status}`, '')
  return Number(r.headers.get('Upload-Offset') ?? 0)
}

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms))

/** Sends one job to its end, a pause, or a failure that trying again does not mend. */
async function run(key: string) {
  let job = find(key)
  if (!job?.file || !job.id) return
  const file = job.file
  let offset = job.sent
  let tries = 0
  patch(key, { state: 'sending', error: undefined })
  for (;;) {
    job = find(key)
    if (!job || job.state !== 'sending') return
    try {
      const r = await sendPiece(job, file, offset)
      tries = 0
      offset = r.offset
      patch(key, { sent: offset })
      if (r.complete || offset >= file.size) {
        patch(key, { state: 'done', sent: file.size, file: undefined })
        // The scan reads it a moment later: the space is read again meanwhile.
        refreshSpace()
        for (const ms of [2_000, 6_000, 15_000]) setTimeout(refreshSpace, ms)
        return
      }
    } catch (e) {
      if (e instanceof DOMException && e.name === 'AbortError') return // paused or cancelled
      const status = e instanceof ApiError ? e.status : 0
      // Refusals that a new attempt would meet again.
      if (status === 404 || status === 413 || status === 415 || status === 422 || status === 507 || status === 403) {
        patch(key, {
          state: 'failed',
          error: reason(e),
          file: status === 404 ? undefined : file,
        })
        refreshSpace()
        return
      }
      if (++tries > TRIES) {
        patch(key, { state: 'failed', error: reason(e) })
        return
      }
      await wait(Math.min(15_000, 1000 * 2 ** (tries - 1)))
      try {
        offset = await where(job.id!)
        patch(key, { sent: offset })
      } catch {
        /* the next attempt says */
      }
    }
  }
}

/** One at a time: the link is shared, and the others keep their place. */
let pumping = false
async function pump() {
  if (pumping) return
  pumping = true
  try {
    for (;;) {
      const next = jobs.find((j) => j.state === 'waiting' && j.file && j.id)
      if (!next) return
      await run(next.key)
    }
  } finally {
    pumping = false
  }
}

/**
 * Files chosen by the person. A file the server already holds an open
 * upload for (same name, same size: a page reloaded mid-way) goes on from
 * where it stopped; any other is announced, and refused there if it does
 * not fit.
 */
export async function addFiles(files: File[]) {
  for (const file of files) {
    const open = jobs.find((j) => j.id && !j.file && (j.state === 'lost' || j.state === 'failed') && j.size === file.size && j.name === file.name)
    if (open) {
      try {
        const offset = await where(open.id!)
        patch(open.key, {
          file,
          sent: offset,
          state: 'waiting',
          error: undefined,
        })
        continue
      } catch {
        jobs = jobs.filter((j) => j.key !== open.key) // gone on the server: announced again
      }
    }
    const key = `up${++seq}`
    jobs = [
      {
        key,
        name: file.name,
        size: file.size,
        sent: 0,
        state: 'waiting',
        file,
      },
      ...jobs,
    ]
    emit()
    try {
      const u = await api<ApiUpload>('/api/v1/me/library/uploads', {
        method: 'POST',
        body: {
          filename: file.name,
          size_bytes: file.size,
          media_type: file.type || undefined,
        },
      }) // i18n-ignore: API path
      patch(key, { id: u.id, name: u.filename, sent: u.offset_bytes })
    } catch (e) {
      patch(key, { state: 'failed', error: reason(e), file: undefined })
    }
  }
  invalidate(spaceResource)
  void pump()
}

/** The uploads the server keeps open from an earlier visit: they go on once their file is chosen again. */
export function adopt(open: ApiUpload[]) {
  const known = new Set(jobs.map((j) => j.id))
  const lost = open.filter((u) => !known.has(u.id))
  if (!lost.length) return
  jobs = [
    ...jobs,
    ...lost.map((u) => ({
      key: `up${++seq}`,
      id: u.id,
      name: u.filename,
      size: u.size_bytes,
      sent: u.offset_bytes,
      state: 'lost' as const,
    })),
  ]
  emit()
}

export function pause(key: string) {
  patch(key, { state: 'paused' })
  live.get(key)?.abort()
}

export async function resume(key: string) {
  const job = find(key)
  if (!job?.id || !job.file) return
  try {
    patch(key, {
      sent: await where(job.id),
      state: 'waiting',
      error: undefined,
    })
  } catch (e) {
    patch(key, { state: 'failed', error: reason(e) })
    return
  }
  void pump()
}

/** Cancelled: the server forgets what arrived and frees the room it held. */
export async function cancel(key: string) {
  const job = find(key)
  if (!job) return
  patch(key, { state: 'paused' })
  live.get(key)?.abort()
  if (job.id && job.state !== 'done') {
    // The piece being written lets go of the upload a moment after the abort.
    for (let i = 0; i < 4; i++) {
      try {
        await api(`/api/v1/me/library/uploads/${encodeURIComponent(job.id)}`, {
          method: 'DELETE',
        })
        break
      } catch (e) {
        if (!(e instanceof ApiError) || e.code !== 'upload_busy') break
        await wait(500)
      }
    }
  }
  jobs = jobs.filter((j) => j.key !== key)
  emit()
  invalidate(spaceResource)
  void pump()
}

export function clearDone() {
  jobs = jobs.filter((j) => j.state !== 'done')
  emit()
}

export const sending = () => jobs.some((j) => j.state === 'sending' || (j.state === 'waiting' && j.file))

export function useUploads() {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => listeners.delete(l)
    },
    () => jobs,
  )
}

// Leaving the page mid-way: the browser asks first (what arrived is kept, the rest would need the file again).
if (typeof window !== 'undefined') {
  window.addEventListener('beforeunload', (e) => {
    if (sending()) e.preventDefault()
  })
}
