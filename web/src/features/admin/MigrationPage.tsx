import { ArrowRightLeft, Check, CircleAlert, Eye, EyeOff, FolderPlus, Plus, ShieldCheck, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { errorText } from '../../api/errors'
import { Button } from '../../design/primitives/Button'
import { Segmented } from '../../design/primitives/Segmented'
import { Switch } from '../../design/primitives/Switch'
import { EmptyState } from '../../design/primitives/EmptyState'
import { Field, Select, TextInput } from '../../design/primitives/Field'
import { formatNumber, t } from '../../i18n'
import { ApiError, api } from '../../lib/api'
import { migrationError, pathMapOf, previewMigration, runMigration } from '../../lib/migration'
import { librariesApi } from '../../lib/serverAdmin'
import type { MigrationReport, MigrationRequest, PathMap } from '../../lib/migration'
import { useServerSession } from '../../lib/serverSession'
import { usePageTitle } from '../../lib/title'
import styles from './MigrationPage.module.css'
import { PageHeader, Panel, Pill, Stat } from './ui'

/** The key's input with its eye; Field's id and descriptions go to the input itself. */
function SecretInput({ value, onChange, shown, onToggle, ...aria }: { value: string; onChange: (v: string) => void; shown: boolean; onToggle: () => void; id?: string; 'aria-describedby'?: string; 'aria-invalid'?: boolean }) {
  const tm = t.migration.source
  return (
    <span className={styles.secret}>
      <TextInput {...aria} type={shown ? 'text' : 'password'} value={value} onChange={(e) => onChange(e.target.value)} spellCheck={false} autoComplete="off" />
      <button type="button" className={styles.eye} onClick={onToggle} aria-label={shown ? tm.hideKey : tm.showKey}>
        {shown ? <EyeOff size={16} /> : <Eye size={16} />}
      </button>
    </span>
  )
}

type AccountRef = { id: string; display_name: string; state: 'active' | 'disabled' }

/** A rewrite row: proposed by the server until the administrator touches it. */
type Row = PathMap & { key: number }

/** The sources open to migration. */
const OPEN = ['jellyfin', 'emby', 'plex'] as const
type Open = (typeof OPEN)[number]

let rowKey = 0
const row = (p: PathMap): Row => ({ ...p, key: ++rowKey })

/**
 * Coming from Jellyfin, Emby or Plex (ADR 0031): the source, a dry run that writes
 * nothing, the folders and accounts to adjust, then the import, which can
 * be run again safely.
 */
export function MigrationPage() {
  const session = useServerSession()
  const admin = session.state === 'signed_in' && session.me.role === 'admin'
  const tm = t.migration
  // Its own tab title: a handle in the route table would weigh on every first load.
  usePageTitle(t.shell.nav.adminPage(tm.title))

  /** The source the administrator chose. */
  const [kind, setKind] = useState<Open>('jellyfin')
  const [url, setUrl] = useState('')
  const [key, setKey] = useState('')
  const [shown, setShown] = useState(false)
  /** Plex: the administrator agrees that plex.tv gives the friends' tokens. */
  const [plexTV, setPlexTV] = useState(false)
  const [rows, setRows] = useState<Row[]>([])
  /** Accounts chosen by the administrator, by source user; '' leaves the user out. */
  const [choices, setChoices] = useState<Record<string, string>>({})
  const [report, setReport] = useState<MigrationReport | null>(null)
  const [busy, setBusy] = useState<'preview' | 'import' | null>(null)
  const [error, setError] = useState('')
  /** The product that actually answered, when it is not the one chosen. */
  const [other, setOther] = useState<Open | null>(null)
  const [accounts, setAccounts] = useState<AccountRef[]>([])
  /** Libraries created from here, by the source library's name: the folders then wait for a scan. */
  const [made, setMade] = useState<Record<string, 'busy' | 'done' | { error: string }>>({})
  /** Source admins given the current account by default, until the administrator chooses. */
  const [proposed, setProposed] = useState<string[]>([])

  // Read again with each preview: an account created meanwhile (an invitation accepted) is offered too.
  const loadAccounts = () =>
    api<AccountRef[]>('/api/v1/accounts')
      .then((a) => setAccounts(a.filter((x) => x.state === 'active')))
      .catch(() => setAccounts([]))
  useEffect(() => {
    if (admin) void loadAccounts()
  }, [admin])

  if (!admin) {
    return (
      <>
        <PageHeader title={tm.title} description={tm.description} />
        <EmptyState icon={ArrowRightLeft} title={tm.title} text={tm.offline} />
      </>
    )
  }

  const request = (source: Open): MigrationRequest => ({
    source,
    url: url.trim(),
    api_key: key.trim(),
    path_map: pathMapOf(rows),
    users: choices,
    ...(source === 'plex' && plexTV ? { plex_tv: true } : {}),
  })

  /** Reads the source; from is given when the source was just switched, before the state follows. */
  const go = (which: 'preview' | 'import', from: Open = kind) => {
    if (busy) return
    setBusy(which)
    setError('')
    setOther(null)
    void loadAccounts()
    ;(which === 'preview' ? previewMigration : runMigration)(request(from))
      .then((r) => {
        setReport(r)
        // The only admin there is most likely the one migrating: their history comes with them.
        const admins = r.users.filter((u) => u.admin && !u.disabled)
        const me = session.state === 'signed_in' ? session.me.id : ''
        if (admins.length === 1 && !admins[0].account_id && me && !(admins[0].id in choices) && !r.users.some((u) => u.account_id === me)) {
          setChoices((c) => ({ ...c, [admins[0].id]: me }))
          setProposed([admins[0].id])
        }
        // The rewrites the server used, its proposals included, become the rows to adjust.
        setRows(r.path_map.map(row))
      })
      .catch((e) => {
        setError(migrationError(e, tm.kinds[from]))
        const code = e instanceof ApiError ? e.code : ''
        setOther(code === 'source_is_jellyfin' ? 'jellyfin' : code === 'source_is_emby' ? 'emby' : null)
      })
      .finally(() => setBusy(null))
  }

  const name = tm.kinds[kind]
  // Another server: what was read from the previous one no longer holds.
  const choose = (k: Open) => {
    if (k === kind || busy) return
    setKind(k)
    setReport(null)
    setRows([])
    setChoices({})
    setProposed([])
    setMade({})
    setError('')
    setOther(null)
    setPlexTV(false)
  }
  const canRead = url.trim() !== '' && key.trim() !== ''
  /** A library for the source's folders ProtoFlix does not have yet, with its name and kind. */
  const createLibrary = (l: MigrationReport['libraries'][number]) => {
    const st = made[l.name]
    if (st === 'busy' || st === 'done' || l.kind === 'other') return
    setMade((m) => ({ ...m, [l.name]: 'busy' }))
    const paths = l.folders.filter((f) => !f.found).map((f) => f.mapped_to)
    librariesApi
      .create({ name: l.name, kind: l.kind, paths })
      .then(() => setMade((m) => ({ ...m, [l.name]: 'done' })))
      .catch((e) => setMade((m) => ({ ...m, [l.name]: { error: errorText(e, 'libraries') } })))
  }
  const mapped = report?.users.filter((u) => u.account_id).length ?? 0

  return (
    <div className={styles.page}>
      <PageHeader title={tm.title} description={tm.description} />

      <Panel title={tm.source.title(name)} order={0}>
        <div className={styles.kinds}>
          <Segmented label={tm.source.kind} value={kind} onChange={choose} options={OPEN.map((k) => ({ id: k, label: tm.kinds[k] }))} />
        </div>
        <form
          className={styles.source}
          onSubmit={(e) => {
            e.preventDefault()
            if (canRead) go('preview')
          }}
        >
          <Field label={tm.source.url} hint={tm.source.urlHint[kind]}>
            <TextInput type="url" value={url} onChange={(e) => setUrl(e.target.value)} placeholder={kind === 'plex' ? 'http://192.168.1.20:32400' : 'http://192.168.1.20:8096'} /* i18n-ignore: example address */ spellCheck={false} autoComplete="url" />
          </Field>
          <Field label={tm.source.key[kind]} hint={tm.source.keyHint[kind]}>
            <SecretInput value={key} onChange={setKey} shown={shown} onToggle={() => setShown((v) => !v)} />
          </Field>
          {kind === 'plex' && (
            <label className={styles.consent}>
              <Switch size="sm" checked={plexTV} onChange={setPlexTV} />
              <span>
                <b>{tm.source.plexTV}</b>
                <small>{tm.source.plexTVHint}</small>
              </span>
            </label>
          )}
          <p className={styles.note}>
            <ShieldCheck size={15} aria-hidden="true" />
            <span>{tm.source.scanFirst}</span>
          </p>
          <div className={styles.actions}>
            <Button type="submit" variant={report ? 'secondary' : 'contrast'} disabled={!canRead} busy={busy === 'preview'}>
              {busy === 'preview' ? tm.source.reading(name) : report ? tm.source.previewAgain : tm.source.preview}
            </Button>
          </div>
          {error && (
            <p className={styles.error} role="alert">
              {error}
            </p>
          )}
          {other && !busy && (
            <div className={styles.actions}>
              <Button
                type="button"
                variant="contrast"
                onClick={() => {
                  choose(other)
                  go('preview', other)
                }}
              >
                {tm.source.switchTo(tm.kinds[other])}
              </Button>
            </div>
          )}
        </form>
      </Panel>

      {report && (
        <>
          <Panel title={report.dry_run ? tm.summary.title : tm.run.done} aside={<span className={styles.server}>{tm.summary.server(report.source.name, name, report.source.version)}</span>} order={1}>
            {report.plex_tv && report.plex_tv !== 'ok' && (
              <p className={styles.warn}>
                <CircleAlert size={15} aria-hidden="true" /> {tm.summary.plexTV[report.plex_tv]}
              </p>
            )}
            <p className={styles.lead} data-done={!report.dry_run || undefined}>
              {report.dry_run ? (
                tm.summary.dryRun(name)
              ) : (
                <>
                  {tm.run.written(report.written.progress, report.written.history, report.written.list, report.written.locked)}
                  {report.written.kept > 0 && <> {tm.run.kept(report.written.kept)}</>}
                </>
              )}
            </p>
            <div className={styles.stats}>
              <Stat label={tm.summary.total} value={formatNumber(report.items.total)} />
              <Stat label={tm.summary.byPath} value={formatNumber(report.items.by_path)} />
              <Stat label={tm.summary.byIDs} value={formatNumber(report.items.by_ids)} />
              <Stat label={tm.summary.byName} value={formatNumber(report.items.by_name)} />
              <Stat label={tm.summary.unmatched} value={formatNumber(report.items.unmatched)} />
              {report.locked.total > 0 && <Stat label={tm.summary.locked} value={tm.users.ratio(report.locked.matched, report.locked.total)} />}
            </div>
          </Panel>

          <Panel title={tm.folders.title} order={2}>
            <p className={styles.hint}>{tm.folders.hint(name)}</p>
            <ul className={styles.folders}>
              {report.libraries.flatMap((l) =>
                l.folders.map((f) => (
                  <li key={`${l.name}:${f.path}`} className={styles.folder}>
                    <span className={styles.lib}>{l.name}</span>
                    <code>{f.path}</code>
                    {f.mapped_to !== f.path && (
                      <>
                        <span aria-hidden="true">→</span>
                        <code>{f.mapped_to}</code>
                      </>
                    )}
                    <Pill tone={f.found ? 'success' : made[l.name] === 'done' ? 'info' : 'warning'} dot>
                      {f.found ? tm.folders.found : made[l.name] === 'done' ? tm.folders.created : tm.folders.notFound}
                    </Pill>
                    {!f.found && made[l.name] !== 'done' && (
                      <span className={styles.folderAction}>
                        {l.kind === 'other' ? (
                          <Link to="/admin/bibliotheques" className={styles.link}>
                            {tm.folders.addElsewhere}
                          </Link>
                        ) : (
                          <Button type="button" variant="secondary" size="sm" icon={<FolderPlus size={15} />} aria-label={tm.folders.createNamed(l.name)} busy={made[l.name] === 'busy'} onClick={() => createLibrary(l)}>
                            {tm.folders.create}
                          </Button>
                        )}
                      </span>
                    )}
                    {typeof made[l.name] === 'object' && (
                      <small className={styles.folderError} role="alert">
                        {(made[l.name] as { error: string }).error}
                      </small>
                    )}
                  </li>
                )),
              )}
            </ul>
            {Object.values(made).includes('done') && (
              <p className={styles.note}>
                <Check size={15} aria-hidden="true" />
                <span>{tm.folders.createdHint}</span>
              </p>
            )}
            <div className={styles.rewrites}>
              {rows.map((r, i) => (
                <div key={r.key} className={styles.rewrite}>
                  <TextInput
                    aria-label={tm.folders.from(name)}
                    placeholder={tm.folders.from(name)}
                    value={r.from}
                    spellCheck={false}
                    onChange={(e) => setRows(rows.map((x, j) => (j === i ? { ...x, from: e.target.value, auto: false } : x)))}
                  />
                  <span aria-hidden="true">→</span>
                  <TextInput
                    aria-label={tm.folders.to}
                    placeholder={tm.folders.to}
                    value={r.to}
                    spellCheck={false}
                    onChange={(e) => setRows(rows.map((x, j) => (j === i ? { ...x, to: e.target.value, auto: false } : x)))}
                  />
                  {r.auto ? <Pill tone="info">{tm.folders.proposed}</Pill> : <span />}
                  <button type="button" className={styles.remove} onClick={() => setRows(rows.filter((_, j) => j !== i))} aria-label={tm.folders.remove}>
                    <X size={15} />
                  </button>
                </div>
              ))}
              <Button type="button" variant="ghost" size="sm" icon={<Plus size={15} />} onClick={() => setRows([...rows, row({ from: '', to: '' })])}>
                {tm.folders.add}
              </Button>
            </div>
          </Panel>

          <Panel title={tm.users.title} order={3}>
            <p className={styles.hint}>
              {tm.users.hint(name)}
              {report.users.some((u) => !(choices[u.id] ?? u.account_id)) && (
                <>
                  {' '}
                  <Link to="/admin/utilisateurs" className={styles.link}>
                    {tm.users.createThem}
                  </Link>
                </>
              )}
            </p>
            <ul className={styles.users}>
              {report.users.map((u) => {
                const value = choices[u.id] ?? u.account_id ?? ''
                return (
                  <li key={u.id} className={styles.user} data-skipped={!value || undefined}>
                    <span className={styles.who}>
                      <b>{u.name}</b>
                      {u.admin && <Pill tone="violet">{tm.users.admin}</Pill>}
                      {u.disabled && <Pill tone="neutral">{tm.users.disabled}</Pill>}
                    </span>
                    <span className={styles.pick}>
                      <Select aria-label={tm.users.account(u.name)} value={value} onChange={(e) => {
                          setChoices({ ...choices, [u.id]: e.target.value })
                          setProposed(proposed.filter((id) => id !== u.id))
                        }}>
                        <option value="">{tm.users.skip}</option>
                        {accounts.map((a) => (
                          <option key={a.id} value={a.id}>
                            {a.display_name}
                          </option>
                        ))}
                      </Select>
                      {u.auto && !(u.id in choices) && <small>{u.auto_by === 'admin' ? tm.users.byAdmin : tm.users.byName}</small>}
                      {proposed.includes(u.id) && value !== '' && <small>{tm.users.you}</small>}
                    </span>
                    {/* Only what this user has: « 0 sur 0 » says nothing. */}
                    {u.played.total + u.in_progress.total + u.favorites.total > 0 ? (
                      <dl className={styles.counts}>
                        {(
                          [
                            [tm.users.played, u.played],
                            [tm.users.inProgress, u.in_progress],
                            [tm.users.favorites, u.favorites],
                          ] as const
                        )
                          .filter(([, c]) => c.total > 0)
                          .map(([label, c]) => (
                            <div key={label}>
                              <dt>{label}</dt>
                              <dd>{tm.users.ratio(c.matched, c.total)}</dd>
                            </div>
                          ))}
                      </dl>
                    ) : (
                      <small className={styles.aside}>{tm.users.nothing}</small>
                    )}
                    {!!u.favorites.not_taken && <small className={styles.aside}>{tm.users.notTaken(u.favorites.not_taken)}</small>}
                    {u.partial && <small className={styles.aside}>{tm.users.partial(name)}</small>}
                  </li>
                )
              })}
            </ul>
          </Panel>

          <Panel title={tm.unmatched.title} aside={<span className={styles.server}>{formatNumber(report.unmatched_total)}</span>} order={4}>
            {report.unmatched.length === 0 ? (
              <p className={styles.hint}>
                <Check size={15} aria-hidden="true" /> {tm.unmatched.none}
              </p>
            ) : (
              <ul className={styles.unmatched}>
                {report.unmatched.map((u, i) => (
                  <li key={i}>
                    <span className={styles.kindTag}>{tm.unmatched.kinds[u.kind]}</span>
                    <b>{u.kind === 'episode' && u.series && u.season != null && u.number != null ? tm.unmatched.episode(u.series, u.season, u.number) : u.title}</b>
                    {u.year ? <span className={styles.year}>{u.year}</span> : null}
                    <code title={u.path}>{u.path}</code>
                    {u.tried && u.tried !== u.path && (
                      <small>
                        {tm.unmatched.tried} <code>{u.tried}</code>
                      </small>
                    )}
                  </li>
                ))}
                {report.unmatched_total > report.unmatched.length && <li className={styles.more}>{tm.unmatched.more(report.unmatched_total - report.unmatched.length)}</li>}
              </ul>
            )}
          </Panel>

          <Panel title={tm.notTaken.title} order={5}>
            <p className={styles.hint}>{kind === 'plex' ? tm.notTaken.plex : tm.notTaken.text(name)}</p>
          </Panel>

          <div className={styles.run}>
            {!report.dry_run ? (
              // Said where the button is too: the summary above may be out of sight.
              <p className={styles.done} role="status">
                <Check size={16} aria-hidden="true" />
                <span>
                  <b>{tm.run.done}</b> {tm.run.written(report.written.progress, report.written.history, report.written.list, report.written.locked)}
                  {report.written.kept > 0 && <> {tm.run.kept(report.written.kept)}</>}
                </span>
              </p>
            ) : mapped === 0 && Object.values(choices).every((v) => !v) ? (
              <p className={styles.warn}>
                <CircleAlert size={15} aria-hidden="true" /> {tm.run.noAccount}
              </p>
            ) : (
              <p className={styles.hint}>{tm.run.again}</p>
            )}
            <Button variant="contrast" size="lg" onClick={() => go('import')} busy={busy === 'import'} disabled={!canRead || busy !== null}>
              {busy === 'import' ? tm.run.importing : tm.run.import}
            </Button>
          </div>
        </>
      )}
    </div>
  )
}

/** The route loads this module as is (react-router lazy). */
export { MigrationPage as Component }
