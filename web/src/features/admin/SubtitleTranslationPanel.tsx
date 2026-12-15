import { Languages } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useResource } from '../../api/store'
import { Button } from '../../design/primitives/Button'
import { formatNumber, getLocale, t } from '../../i18n'
import { ANCHOR, aiError } from '../../lib/subtitleTranslation'
import { FeaturePanel } from './FeaturePanel'
import styles from './LibrariesPage.module.css'
import parts from './ModuleParts.module.css'
import { subtitleTranslationResource, translationApi } from './serverFeatures'
import type { TranslationTrial } from './serverFeatures'

// Each provider has its own settings: only those of the one chosen are shown.
// i18n-ignore: setting keys
const prefix: Record<string, string> = { claude: 'claude_', openai: 'openai_', compatible: 'other_' }

/**
 * Translating subtitles with a model (ADR 0069): off at first, the provider's
 * key, what leaves the house, and a trial on a line of ours.
 */
export function SubtitleTranslationPanel() {
  const snap = useResource(subtitleTranslationResource)
  const tx = t.server.translation
  const box = useRef<HTMLElement>(null)
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState<TranslationTrial | null>(null)
  const [error, setError] = useState('')
  const s = snap.data
  const found = !!s
  useEffect(() => {
    if (found && location.hash === `#${ANCHOR}`) box.current?.scrollIntoView({ block: 'start' })
  }, [found])
  if (!s) return null

  const clear = () => {
    setResult(null)
    setError('')
  }
  const keep = prefix[s.provider]
  const feature = { ...s.feature, settings: s.feature.settings.filter((x) => x.key === 'provider' || x.key.startsWith(keep)) }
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
    <section className={styles.sources} id={ANCHOR} ref={box} aria-labelledby="subtitle-translation">
      <header className={styles.sourcesHead}>
        <h2 id="subtitle-translation">{tx.title}</h2>
        <p>{tx.hint}</p>
      </header>
      <FeaturePanel
        f={feature}
        icon={Languages}
        hue="var(--hue-tmdb)"
        onChange={(c) => {
          clear()
          return translationApi.set(c)
        }}
        onPurge={() => translationApi.purge(s.feature.id)}
      >
        <p>{s.home ? tx.staysHome : s.host ? tx.leaves(s.host) : tx.noAddress}</p>
        {s.ready && (
          <div>
            <Button variant="secondary" size="sm" busy={busy} onClick={trial}>
              {tx.trial}
            </Button>
            <div role="status">
              {result && (
                <p className={styles.trial}>
                  {result.read ? tx.trialRead(result.read, result.text) : tx.trialBlind(result.text)}{' '}
                  {tx.trialCost(formatNumber(result.duration_ms / 1000, 1), formatNumber(result.usage.input + result.usage.output))}
                </p>
              )}
            </div>
            {error && (
              <p className={parts.error} role="alert">
                {error}
              </p>
            )}
          </div>
        )}
      </FeaturePanel>
    </section>
  )
}
