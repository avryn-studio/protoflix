import { useEffect, useMemo, useState } from 'react'
import { t } from '../../../i18n'
import { errorText } from '../../../api/errors'
import { Dialog } from '../../../design/primitives/Dialog'
import { Button } from '../../../design/primitives/Button'
import { studioApi } from './api'
import type { Review } from './api'
import styles from './Studio.module.css'

/*
 * Before submitting to the community catalogue: the same automatic review as the
 * submission service and pfrepo, on the module's package, and the sheet the
 * reviewer will read. Until the submission service exists, the file and its sheet
 * are sent by hand.
 */

export function SubmitDialog({ draft, onClose }: { draft: string; onClose: () => void }) {
  const ts = t.server.studio.submit
  const [res, setRes] = useState<Review | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    studioApi
      .review(draft)
      .then(setRes)
      .catch((e) => setError(errorText(e, 'modules')))
  }, [draft])
  const sheetUrl = useMemo(() => (res ? URL.createObjectURL(new Blob([res.sheet], { type: 'text/markdown;charset=utf-8' })) : ''), [res])
  useEffect(() => () => {
    if (sheetUrl) URL.revokeObjectURL(sheetUrl)
  }, [sheetUrl])
  const r = res?.report
  return (
    <Dialog label={ts.title} onClose={onClose} size="wide">
      <div className={styles.confirm}>
        <h2>{ts.title}</h2>
        <p className={styles.help}>{ts.intro}</p>
        {error && (
          <p className={styles.problem} role="alert">
            {error}
          </p>
        )}
        {!res && !error && <p className={styles.help}>{t.server.studio.loading}</p>}
        {r && (
          <>
            <p className={r.passed ? styles.okNote : styles.problem} role="status">
              {r.passed ? ts.passed : ts.refused}
            </p>
            {(['block', 'warn', 'info'] as const).map((level) => {
              const list = r.findings.filter((f) => f.level === level)
              if (!list.length) return null
              return (
                <section key={level} aria-label={ts.levels[level]}>
                  <h3 className={styles.family}>{ts.levels[level]}</h3>
                  <ul className={styles.plain}>
                    {list.map((f, i) => (
                      // The rule in words; the checker's own sentence below, as a detail.
                      <li key={i}>
                        <b>{ts.rules[f.rule] ?? ts.rules[f.rule.split('.')[0]] ?? f.rule}</b>
                        <small className={styles.findingDetail}>
                          {ts.detail} : {f.message}
                          {f.node && <> · {f.node}</>}
                        </small>
                      </li>
                    ))}
                  </ul>
                </section>
              )
            })}
            <details>
              <summary>{ts.sheet}</summary>
              <pre className={styles.sheet}>{res.sheet}</pre>
            </details>
            <p className={styles.help}>{ts.howTo}</p>
            <div className={styles.confirmActions}>
              <a className={styles.linkButton} href={sheetUrl} download={`${draft}.md`}>
                {ts.downloadSheet}
              </a>
              {r.passed ? (
                <a className={styles.linkButton} href={studioApi.packageUrl(draft)} download>
                  {ts.export}
                </a>
              ) : (
                <Button variant="secondary" disabled title={ts.exportRefused}>
                  {ts.export}
                </Button>
              )}
              <Button variant="secondary" onClick={onClose}>
                {ts.close}
              </Button>
            </div>
          </>
        )}
      </div>
    </Dialog>
  )
}
