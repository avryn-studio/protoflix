import { useEffect, useRef, useState } from 'react'
import { useResource } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { formatNumber, getLocale, t } from '../../i18n'
import { aiError } from '../../lib/subtitleTranslation'
import { Field } from './ModuleParts'
import parts from './ModuleParts.module.css'
import styles from './ModuleSetup.module.css'
import { subtitleTranslationResource, translationApi } from './serverFeatures'
import type { TranslationTrial } from './serverFeatures'

// Each provider has its own settings: only those of the one chosen are shown.
// i18n-ignore: setting keys
const prefix: Record<string, string> = { claude: 'claude_', openai: 'openai_', compatible: 'other_' }

/**
 * Translating subtitles with a model (ADR 0069), set in its module: the provider
 * and its key, what leaves the house, and a trial on a line of ours.
 */
export function SubtitleTranslationSetup({ onReady }: { onReady?: () => void }) {
  const snap = useResource(subtitleTranslationResource)
  const tx = t.server.translation
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState<TranslationTrial | null>(null)
  const [error, setError] = useState('')
  const ready = useRef(onReady)
  useEffect(() => {
    ready.current = onReady
  })
  const s = snap.data
  const set = !!s?.ready
  useEffect(() => {
    if (set) ready.current?.()
  }, [set])
  if (!s) return <p className={styles.loading}>{t.common.loading}</p>

  const clear = () => {
    setResult(null)
    setError('')
  }
  const fields = s.feature.settings.filter((x) => x.key === 'provider' || x.key.startsWith(prefix[s.provider])) // i18n-ignore: setting key
  const trial = () => {
    clear()
    setBusy(true)
    translationApi
      .trial(getLocale().startsWith('en') ? 'en' : 'fr')
      .then(setResult)
      .catch((e) => setError(aiError(e)))
      .finally(() => setBusy(false))
  }

  return (
    <div className={styles.wrap}>
      <div className={parts.fields}>
        {fields.map((f) => (
          <Field
            key={f.key}
            s={f}
            onSave={(v) => {
              clear()
              return translationApi.set({ settings: { [f.key]: v } })
            }}
          />
        ))}
      </div>
      <p className={parts.muted}>{s.home ? tx.staysHome : s.host ? tx.leaves(s.host) : tx.noAddress}</p>
      {s.ready && (
        <div>
          <Button variant="secondary" size="sm" busy={busy} onClick={trial}>
            {tx.trial}
          </Button>
          <p role="status" className={parts.muted}>
            {result && (
              <>
                {result.read ? tx.trialRead(result.read, result.text) : tx.trialBlind(result.text)}{' '}
                {tx.trialCost(formatNumber(result.duration_ms / 1000, 1), formatNumber(result.usage.input + result.usage.output))}
              </>
            )}
          </p>
          {error && (
            <p className={parts.error} role="alert">
              {error}
            </p>
          )}
        </div>
      )}
    </div>
  )
}
