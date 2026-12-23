// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../lib/api'
import type { QualityFile, QualityFinding, QualityOverview } from './quality'

vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })

const calls: { path: string; method?: string }[] = []
const file: QualityFile = { id: 'fil_1', library_id: 'lib_1', library: 'Films', path: 'Dossier/film.mkv', size_bytes: 5_000_000, title: 'Le Film', year: 2001, item_id: 'itm_1', read_asked: false, read_errors: 0 }
const finding = (id: string, kind: QualityFinding['kind'], evidence: QualityFinding['evidence'], certainty: QualityFinding['certainty'] = 'certain'): QualityFinding => ({
  id, kind, certainty, evidence, file, found_at: '2026-12-22T01:00:00Z',
})
const overview = (v: Partial<QualityOverview> = {}): QualityOverview => ({ files: 10, checked: 10, can_read: true, pass: { running: false }, kinds: [], reads: [], open: 0, ignored: 0, ...v })
let state: QualityOverview | ApiError = overview()
let open: QualityFinding[] = []

vi.mock('../../lib/api', async (real) => ({
  ...(await real<typeof import('../../lib/api')>()),
  api: (path: string, init: { method?: string } = {}) => {
    calls.push({ path, method: init.method })
    if (init.method) return Promise.resolve({ job_id: 'job_1' })
    if (path.includes('/findings?')) return Promise.resolve({ items: path.endsWith('true') ? [] : open })
    if (path.includes('/files?')) return Promise.resolve({ items: [{ ...file, read_at: '2026-12-22T01:00:00Z', read_errors: 0 }] })
    return state instanceof ApiError ? Promise.reject(state) : Promise.resolve(state)
  },
}))

const { QualityPage } = await import('./QualityPage')
const { byKind, fileTitle, findingsResource, headline, qualityResource, said, worthReading } = await import('./quality')
const { invalidate } = await import('../../api/store')
const { setLocale } = await import('../../i18n')
const { qualityText } = await import('./text')

const page = () => render(<MemoryRouter><QualityPage /></MemoryRouter>)

afterEach(cleanup)
beforeEach(async () => {
  await setLocale('fr')
  calls.length = 0
  open = []
  state = overview()
  invalidate(qualityResource)
  invalidate(findingsResource)
})

describe('what a finding says', () => {
  it('gives the measure, and what it was made on', () => {
    expect(said(finding('1', 'truncated', { declared_ms: 7_200_000, end_ms: 4_320_000 })).seen).toBe('S’arrête à 1:12:00, pour 2:00:00 annoncées.')
    expect(said(finding('1', 'truncated', { declared_ms: 7_200_000 })).seen).toContain('Rien dans les 20 dernières secondes')
    expect(said(finding('1', 'damaged', { bad: 1, checked: 3, at_ms: [60_000] })).seen).toBe('Erreurs dans 1 extrait sur 3, vers 1:00.')
    expect(said(finding('1', 'damaged', { whole: true, errors: 1, at_ms: [60_000] })).seen).toBe('Une erreur en lisant tout le fichier, vers 1:00.')
    const track = { index: 2, kind: 'audio' as const, number: 2, title: 'VO' }
    const first = { index: 1, kind: 'audio' as const, number: 1 }
    const late = said(finding('1', 'audio_offset', { track, other_track: first, offset_ms: [217, 199, 215] }))
    expect(late.seen).toBe('La piste audio 2 est en retard de 215 ms sur la piste audio 1.')
    expect(late.proofs).toEqual(['Titre de la piste : VO', 'Mesuré sur plusieurs extraits : 217, 199 et 215 ms.'])
    expect(said(finding('1', 'audio_offset', { track, other_track: first, offset_ms: [-300, -301] })).seen).toContain('en avance de')
    expect(said(finding('1', 'definition', { width: 3840, height: 2160, checked: 6, contrast_db: [1.2, 2.9] })).seen).toContain('au mieux 2,9 dB')
  })

  it('never says « undefined », whatever the server measured', async () => {
    for (const locale of ['fr', 'en'] as const) {
      await setLocale(locale)
      const reasons = ['no_language', 'contradicts_title', 'several_defaults', 'commentary_default', 'forced_not_marked', 'identical_files', 'same_version', undefined] as const
      for (const kind of Object.keys(qualityText().kinds) as QualityFinding['kind'][]) {
        for (const reason of reasons) {
          const { seen, proofs } = said(finding('1', kind, { reason, track: { index: 1, kind: 'subtitle', number: 1, language: 'fre' }, other_track: { index: 0, kind: 'audio', number: 1 }, named_language: 'eng' }))
          expect(`${seen} ${proofs.join(' ')}`).not.toMatch(/undefined|NaN|Infinity/)
          expect(seen.length).toBeGreaterThan(5)
        }
      }
    }
  })

  it('names the episode, the film, or else the file', () => {
    expect(fileTitle(file)).toBe('Le Film (2001)')
    expect(fileTitle({ ...file, title: 'La Série', season: 1, episode: 3 })).toBe('La Série · S01E03')
    expect(fileTitle({ ...file, title: undefined })).toBe('film.mkv')
  })

  it('sums the state up and keeps the server’s order', () => {
    expect(headline(overview({ open: 2 }))).toBe('found')
    expect(headline(overview({ files: 0, checked: 0 }))).toBe('empty')
    expect(headline(overview({ checked: 3 }))).toBe('first')
    expect(headline(overview({ checked: 0, can_read: false }))).toBe('good')
    const l = [finding('1', 'truncated', {}), finding('2', 'duplicate', {}), finding('3', 'truncated', {})]
    expect(byKind(l).map((k) => [k.kind, k.items.length])).toEqual([['truncated', 2], ['duplicate', 1]])
    expect(worthReading(finding('1', 'damaged', {}))).toBe(true)
    expect(worthReading(finding('1', 'damaged', { whole: true }))).toBe(false)
  })
})

describe('Gestion › Contrôle qualité (ADR 0072)', () => {
  it('shows each finding with its proof and its advice, and sets it aside', async () => {
    open = [finding('qcf_1', 'truncated', { declared_ms: 7_200_000, end_ms: 4_320_000 }), finding('qcf_2', 'damaged', { bad: 1, checked: 3, at_ms: [1000], message: 'bad vlc' }, 'suspected')]
    state = overview({ open: 2 })
    page()
    expect(await screen.findByText('S’arrête à 1:12:00, pour 2:00:00 annoncées.')).toBeTruthy()
    expect(screen.getByText(qualityText().kinds.truncated.todo)).toBeTruthy()
    expect(screen.getByText('bad vlc')).toBeTruthy()
    expect(screen.getByText('Certain')).toBeTruthy()
    expect(screen.getByText('Soupçon')).toBeTruthy()
    fireEvent.click(screen.getAllByRole('button', { name: /^Ignorer/ })[0])
    await waitFor(() => expect(calls.some((c) => c.method === 'PUT' && c.path.endsWith('/findings/qcf_1/ignored'))).toBe(true))
    fireEvent.click(await screen.findByRole('button', { name: /^Lire en entier : Le Film/ }))
    await waitFor(() => expect(calls.some((c) => c.method === 'POST' && c.path.endsWith('/files/fil_1/read'))).toBe(true))
  })

  it('shows five findings of a kind, then all of them', async () => {
    open = Array.from({ length: 8 }, (_, i) => finding(`qcf_${i}`, 'unreadable', {}))
    state = overview({ open: 8 })
    page()
    fireEvent.click(await screen.findByRole('button', { name: 'Afficher les 8 constats' }))
    expect(screen.getAllByText('Le fichier ne s’ouvre pas.')).toHaveLength(8)
  })

  it('finds a file and tells what its full read gave', async () => {
    page()
    fireEvent.change(await screen.findByRole('searchbox'), { target: { value: 'film' } })
    expect(await screen.findByText(/^Lu en entier .*sans erreur$/)).toBeTruthy()
  })

  it('says that the module is off, and where to turn it on', async () => {
    state = new ApiError(403, 'module_disabled', 'off')
    page()
    expect(await screen.findByText(qualityText().off, { exact: false })).toBeTruthy()
    expect((await screen.findByRole('link')).getAttribute('href')).toBe('/admin/modules?module=library.quality')
  })
})
