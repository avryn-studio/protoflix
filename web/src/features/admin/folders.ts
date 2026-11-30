import { useEffect, useState } from 'react'
import { librariesApi } from '../../lib/serverAdmin'
import type { PathTest } from '../../lib/serverAdmin'

/* Server folders: their path as steps, and the server's verdict on one. */

const isWindows = (p: string) => /^[a-zA-Z]:/.test(p) || p.startsWith('\\\\')

/** The way up to a folder, one step per segment: D:\ › Médias › Films. */
export function crumbs(path: string): { label: string; path: string }[] {
  if (!path) return []
  if (isWindows(path)) {
    const unc = path.startsWith('\\\\')
    const parts = path.replace(/^\\\\/, '').split('\\').filter(Boolean)
    const out: { label: string; path: string }[] = []
    let acc = unc ? '\\\\' : ''
    parts.forEach((p, i) => {
      if (unc) acc += (i === 0 ? '' : '\\') + p
      else acc = i === 0 ? `${p}\\` : `${acc.replace(/\\$/, '')}\\${p}`
      out.push({ label: p, path: acc })
    })
    return out
  }
  const parts = path.split('/').filter(Boolean)
  return [{ label: '/', path: '/' }, ...parts.map((p, i) => ({ label: p, path: '/' + parts.slice(0, i + 1).join('/') }))]
}

/** The folder's own name, for a library named after it. */
export const folderName = (path: string) => crumbs(path).at(-1)?.label.replace(/\\$/, '') ?? ''

/* ---------- A folder, tested as it is chosen ---------- */

export function usePathTest(path: string) {
  const [test, setTest] = useState<PathTest | null>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    const p = path.trim()
    if (!p) return
    const ctl = new AbortController()
    const t = window.setTimeout(() => {
      setBusy(true)
      librariesApi
        .testPath(p, ctl.signal)
        .then(setTest)
        .catch(() => !ctl.signal.aborted && setTest(null))
        .finally(() => !ctl.signal.aborted && setBusy(false))
    }, 250)
    return () => {
      ctl.abort()
      window.clearTimeout(t)
    }
  }, [path])
  // A verdict counts only for the folder in view.
  const fresh = test && path.trim() && test.path.replace(/[\\/]+$/, '') === path.trim().replace(/[\\/]+$/, '')
  return { test: fresh ? test : null, busy: path.trim() ? busy : false }
}
