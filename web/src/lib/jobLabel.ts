import { t } from '../i18n'
import type { ApiJob, ApiLibrary } from './serverAdmin'

/*
 * A job, said in the interface's language: from its key (label_key) and
 * what it names (label_params), the folder replaced by its library's name
 * (the full path stays available, for a tooltip). A job made before the
 * server gave keys, or with a key this client does not know, keeps the
 * server's own label: the same French text as before.
 */

export type JobLabel = {
  /** The whole label: « Scan complet de « Films » ». */
  label: string
  /** The action alone: « Scan complet ». */
  short: string
  /** The folder the job works on, when it names one. */
  path?: string
}

/** The folder of an account's private space: …/private/ and a 32-character hex name. */
const PRIVATE = /[\\/]private[\\/][0-9a-f]{32}[\\/]?$/i

export const lastSegment = (path: string) => path.split(/[\\/]/).filter(Boolean).pop() ?? path

/**
 * The library a job works on: its subject's, else the one whose source is the folder it names
 * (jobs made before the server said their subject, or for a library renamed since).
 */
export function libraryOf(j: ApiJob, libs?: ApiLibrary[] | null) {
  if (!libs) return undefined
  if (j.subject?.library_id) {
    const l = libs.find((x) => x.id === j.subject?.library_id)
    if (l) return l
  }
  if (j.subject?.kind === 'source') {
    const l = libs.find((x) => (x.admin?.sources ?? []).some((s) => s.id === j.subject?.id))
    if (l) return l
  }
  const path = j.label_params?.path ?? j.label.match(/ de (([A-Za-z]:[\\/]|[\\/]).+)$/)?.[1]
  return path ? libs.find((x) => (x.admin?.sources ?? []).some((s) => s.path === path)) : undefined
}

export function jobLabel(j: ApiJob, libs?: ApiLibrary[] | null): JobLabel {
  const tl = t.server.jobLabels
  const known = j.label_key ? tl.keys[j.label_key] : undefined
  const params = j.label_params ?? {}
  if (known) {
    const path = params.path
    const lib = path ? libraryOf(j, libs) : undefined
    // A private space is not among the libraries listed: its folder (a hash) says nothing to a person.
    const subject = path ? (lib ? tl.subject(lib.name) : PRIVATE.test(path) ? tl.privateSpace : tl.subject(lastSegment(path))) : params.library ? tl.subject(params.library) : (params.name ?? '')
    return { label: known.long(subject), short: known.short, path }
  }
  return fromServerLabel(j, libs)
}

/**
 * Older jobs: the server's label names the folder (« Analyse des fichiers de /mnt/films »); the
 * library's name reads better there. The label stays the server's (French) text.
 */
function fromServerLabel(j: ApiJob, libs?: ApiLibrary[] | null): JobLabel {
  const m = j.label.match(/^(.*?) de (([A-Za-z]:[\\/]|[\\/]).+)$/)
  if (!m) return { label: j.label, short: j.label }
  const path = m[2]
  // i18n-ignore: rebuilds the server's own (French) label around the library's name
  const name = `« ${libraryOf(j, libs)?.name ?? lastSegment(path)} »`
  return { label: `${m[1]} de ${name}`, short: m[1], path }
}
