import { afterEach, beforeAll, describe, expect, it } from 'vitest'
import { loadLocale, setLocale } from '../i18n'
import { jobLabel } from './jobLabel'
import type { ApiJob, ApiLibrary } from './serverAdmin'

beforeAll(() => loadLocale('en'))
afterEach(() => setLocale('fr'))

const job = (j: Partial<ApiJob>) => ({ id: 'job_1', type: 'library.scan', label: '', state: 'running', attempts: 1, max_attempts: 3, created_at: '', run_at: '', ...j }) as ApiJob
const libs = [{ id: 'lib_1', name: 'Films', kind: 'movies', item_count: 0, admin: { file_count: 0, size_bytes: 0, sources: [{ id: 'src_1', path: '/mnt/films' }] } }] as unknown as ApiLibrary[]
const scan = job({ label: 'Scan complet de /mnt/films', label_key: 'library.scan.full', label_params: { path: '/mnt/films' }, subject: { kind: 'source', id: 'src_1', library_id: 'lib_1' } } as Partial<ApiJob>)

describe('job labels', () => {
  it('say the job from its key, naming the library rather than its folder', () => {
    expect(jobLabel(scan, libs)).toEqual({ label: 'Scan complet de « Films »', short: 'Scan complet', path: '/mnt/films' })
  })

  it('in the interface’s language', async () => {
    await setLocale('en')
    expect(jobLabel(scan, libs).label).toBe('Full scan of “Films”')
    expect(jobLabel(job({ label: 'Téléchargement : a.mkv', label_key: 'downloads.fetch', label_params: { name: 'a.mkv' } }), libs).label).toBe('Download: a.mkv')
    expect(jobLabel(job({ label: 'Recherche des fiches TMDB', label_key: 'metadata.match_all' }), libs).label).toBe('Looking up TMDB details')
  })

  it('say an account’s private space in words, not by its folder’s hash', () => {
    const path = '/var/lib/protoflix/private/01a1b13e441c79edaad902c2a47321e3'
    const j = job({ label: 'Scan incrémental de ' + path, label_key: 'library.scan.incremental', label_params: { path }, subject: { kind: 'source', id: 'src_9', library_id: 'lib_9' } } as Partial<ApiJob>)
    expect(jobLabel(j, libs).label).toBe('Scan incrémental de l’espace privé d’un compte')
  })

  it('keep the server’s label for a job without key, or with a key not known here', () => {
    expect(jobLabel(job({ label: 'Analyse des fichiers de /mnt/films', subject: { kind: 'source', id: 'src_1', library_id: 'lib_1' } } as Partial<ApiJob>), libs)).toMatchObject({ label: 'Analyse des fichiers de « Films »', path: '/mnt/films' })
    expect(jobLabel(job({ label: 'Quelque chose de neuf', label_key: 'future.thing' }), libs).label).toBe('Quelque chose de neuf')
  })
})
