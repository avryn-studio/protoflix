// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { FolderListing } from '../../lib/serverAdmin'

let listing: FolderListing
const makeFolder = vi.fn()
const removeFolder = vi.fn()

vi.mock('../../lib/serverAdmin', async (real) => ({
  ...(await real<object>()),
  librariesApi: { browse: () => Promise.resolve(listing), makeFolder, removeFolder },
}))

const { FolderPicker } = await import('./FolderPicker')
const { t } = await import('../../i18n')
const { folderText } = await import('./folderText')
const ta = folderText()
const { ApiError } = await import('../../lib/api')

afterEach(cleanup)

describe('the folder picker', () => {
  const here = { path: '/srv/media', parent: '/srv', current: null, truncated: false, entries: [] }

  it('makes a folder and opens it, or says why not', async () => {
    const tf = t.manage.folders
    listing = here
    const onPath = vi.fn()
    render(<FolderPicker path="/srv/media" onPath={onPath} test={null} testing={false} />)
    await screen.findByText(tf.noSubfolder)
    fireEvent.click(screen.getByRole('button', { name: ta.make }))
    const name = screen.getByRole('textbox', { name: ta.makeName })
    expect((screen.getByRole('button', { name: ta.makeSubmit }) as HTMLButtonElement).disabled).toBe(true)
    fireEvent.change(name, { target: { value: ' Films ' } })
    makeFolder.mockRejectedValueOnce(new ApiError(409, 'folder_exists', 'taken'))
    fireEvent.submit(name)
    expect((await screen.findByRole('alert')).textContent).toBe(ta.refused.folder_exists)
    expect(onPath).not.toHaveBeenCalled()
    makeFolder.mockResolvedValueOnce({ path: '/srv/media/Films' })
    fireEvent.submit(name)
    await vi.waitFor(() => expect(onPath).toHaveBeenCalledWith('/srv/media/Films'))
    expect(makeFolder).toHaveBeenLastCalledWith('/srv/media', 'Films')
  })

  it('tells how to open a folder it cannot write in, instead of asking for a name', async () => {
    const tf = t.manage.folders
    listing = { ...here, write_problem: 'read_only', write_fix: 'sudo tee …' }
    render(<FolderPicker path="/srv/media" onPath={() => {}} test={null} testing={false} />)
    await screen.findByText(tf.noSubfolder)
    fireEvent.click(screen.getByRole('button', { name: ta.make }))
    expect(screen.getByRole('note').textContent).toContain(ta.makeClosed)
    expect(screen.getByText('sudo tee …')).toBeTruthy()
    expect(screen.queryByRole('textbox')).toBeNull()
  })

  it('removes an empty folder once asked, and says why another stays', async () => {
    const tf = t.manage.folders
    listing = here
    const onPath = vi.fn()
    removeFolder.mockResolvedValue(undefined)
    const { unmount } = render(<FolderPicker path="/srv/media" onPath={onPath} test={null} testing={false} />)
    await screen.findByText(tf.noSubfolder)
    fireEvent.click(screen.getByRole('button', { name: ta.remove }))
    expect(removeFolder).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: ta.removeSubmit }))
    await vi.waitFor(() => expect(onPath).toHaveBeenCalledWith('/srv'))
    expect(removeFolder).toHaveBeenCalledWith('/srv/media')
    unmount()
    listing = { ...here, remove_problem: 'not_empty' }
    render(<FolderPicker path="/srv/media" onPath={onPath} test={null} testing={false} />)
    await screen.findByText(tf.noSubfolder)
    fireEvent.click(screen.getByRole('button', { name: ta.remove }))
    expect(screen.getByText(ta.keep.not_empty)).toBeTruthy()
    expect(screen.queryByRole('button', { name: ta.removeSubmit })).toBeNull()
  })

  it('says why a folder holding media cannot be chosen, rather than its count', async () => {
    listing = {
      path: '/srv/media',
      parent: '/srv',
      current: null,
      truncated: false,
      entries: [
        { name: 'Films', path: '/srv/media/Films', refused: true, reason_code: 'overlaps_source', browsable: true, media_hint: 10 },
        { name: 'Nouveaux', path: '/srv/media/Nouveaux', refused: false, browsable: true, media_hint: 3 },
      ],
    }
    render(<FolderPicker path="/srv/media" onPath={() => {}} test={null} testing={false} />)
    const covered = await screen.findByRole('button', { name: /^Films/ })
    expect(covered.textContent).toContain(t.errors.folders.overlapsSource)
    expect(covered.textContent).not.toContain(t.manage.folders.media(10, false))
    const free = screen.getByRole('button', { name: /^Nouveaux/ })
    expect(free.textContent).toContain(t.manage.folders.media(3, false))
  })

  it('starts from the disks, by their name and size (V2)', async () => {
    const { formatBytes } = await import('../../i18n')
    const tf = t.manage.folders
    listing = {
      path: '',
      parent: null,
      current: null,
      truncated: false,
      entries: [
        { name: '/', path: '/', refused: true, reason_code: 'whole_drive', browsable: true, disk: { label: '', total_bytes: 5e11, free_bytes: 1e11, system: true } },
        { name: '/mnt/films', path: '/mnt/films', refused: false, browsable: true, disk: { label: 'Films HD', total_bytes: 4e12, free_bytes: 1e12 } },
        { name: '/mnt/nas', path: '/mnt/nas', refused: false, browsable: true, disk: { label: '', total_bytes: 8e12, free_bytes: 2e12, network: true } },
      ],
    }
    render(<FolderPicker path="" onPath={() => {}} test={null} testing={false} />)
    const system = await screen.findByRole('button', { name: new RegExp(`^${tf.systemDisk}`) })
    expect(system.textContent).toContain(tf.diskSpace(formatBytes(1e11), formatBytes(5e11)))
    expect(system.textContent).not.toContain(t.errors.folders.wholeDrive)
    const films = screen.getByRole('button', { name: /^Films HD/ })
    expect(films.textContent).toContain('/mnt/films · ')
    const nas = screen.getByRole('button', { name: /^\/mnt\/nas/ })
    expect(nas.textContent).toContain(tf.filesystems.network)
  })

  it('says a readable folder is closed to downloads, and how to open it', async () => {
    const tf = t.manage.folders
    listing = { path: '/srv/films', parent: '/srv', current: null, truncated: false, entries: [] }
    const test = { path: '/srv/films', usable: true, problem: null, state: 'online' as const, entries_sampled: 3, filesystem: 'local' }
    const { rerender } = render(<FolderPicker path="/srv/films" onPath={() => {}} test={{ ...test, write_problem: 'denied', write_docker: false, write_account: 'protoflix', write_fix: 'sudo setfacl …' }} testing={false} />)
    expect((await screen.findByRole('note')).textContent).toContain(tf.writeTitle)
    expect(screen.getByText('sudo setfacl …')).toBeTruthy()
    rerender(<FolderPicker path="/srv/films" onPath={() => {}} test={{ ...test, write_problem: 'read_only', write_docker: true, write_account: '10001' }} testing={false} />)
    expect(screen.getByRole('note').textContent).toContain(tf.writeDockerReadOnly)
    rerender(<FolderPicker path="/srv/films" onPath={() => {}} test={{ ...test, write_problem: null }} testing={false} />)
    expect(screen.queryByRole('note')).toBeNull()
  })
})
