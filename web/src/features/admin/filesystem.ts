import { t } from '../../i18n'

/**
 * The server's word for a file system — « local (ssd) », « network (nfs) », « uncertain (9p) »
 * (fsinfo, in English) — said in the language shown. The note in brackets is kept, the kind of
 * disk translated, unless `short`. An unknown word is shown as it came.
 */
export function filesystemLabel(raw: string | null | undefined, short = false): string {
  const tf = t.manage.folders
  if (!raw) return tf.local
  const m = /^(\w+)(?: \((.+)\))?$/.exec(raw.trim())
  if (!m) return raw
  const kind = tf.filesystems[m[1]] ?? m[1]
  if (short || !m[2]) return kind
  return `${kind} (${t.manage.libraries.disks[m[2]] ?? m[2]})`
}
