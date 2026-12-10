import { useState } from 'react'
import { invalidate, useResource } from '../../api/store'
import { errorText } from '../../api/errors'
import { jobSettingsApi, jobSettingsResource, jobsByStateResource } from '../../api/resources/admin'
import { Select } from '../../design/primitives/Field'
import { toast } from '../../design/primitives/toast'
import { t } from '../../i18n'
import { ConfirmActions } from './ui'

const CHOICES = [7, 30, 90, 365]

/** How long failures stay in the list before the daily purge sets them aside (V2, administration). */
export function KeepFailed() {
  const tj = t.server.jobs
  const settings = useResource(jobSettingsResource)
  const [busy, setBusy] = useState(false)
  const [pending, setPending] = useState<number | null>(null)
  const current = settings.data?.keep_failed_days
  if (current === undefined) return null
  const options = CHOICES.includes(current) ? CHOICES : [...CHOICES, current].sort((a, b) => a - b)

  const save = async (days: number) => {
    setPending(null)
    setBusy(true)
    try {
      await jobSettingsApi.setKeepFailed(days)
      invalidate(jobSettingsResource)
      invalidate(jobsByStateResource)
      toast(tj.keepFailedSaved)
    } catch (e) {
      toast(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  // Longer: nothing goes, applied at once. Shorter: said first.
  const onPick = (days: number) => (days < current ? setPending(days) : void save(days))

  return (
    <>
      <label>
        <span>{tj.keepFailed} </span>
        <Select id="jobs-keep-failed" aria-label={tj.keepFailedLabel} value={current} disabled={busy} onChange={(e) => onPick(Number(e.target.value))}>
          {options.map((d) => (
            <option key={d} value={d}>
              {t.server.history.days(d)}
            </option>
          ))}
        </Select>
      </label>
      {pending !== null && (
        <div role="alert">
          <p>{tj.keepFailedShorten(t.server.history.days(pending))}</p>
          <ConfirmActions confirm={t.server.history.apply} onConfirm={() => void save(pending)} onCancel={() => setPending(null)} back={() => document.getElementById('jobs-keep-failed')} />
        </div>
      )}
    </>
  )
}
