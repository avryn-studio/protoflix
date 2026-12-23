import { useEffect, useRef } from 'react'
import { useResource } from '../../api/store'
import { t } from '../../i18n'
import type { Module, ModuleSetting } from '../../lib/catalog'
import { Field } from './ModuleParts'
import parts from './ModuleParts.module.css'
import styles from './ModuleSetup.module.css'
import { subtitleTranslationResource, translationApi } from './serverFeatures'

// i18n-ignore: setting keys
const prefix: Record<string, string> = { claude: 'claude_', openai: 'openai_', compatible: 'other_' }

/**
 * Translating books with a model (ADR 0076), set in its module. Keys and addresses are
 * those of the subtitles' translation (ADR 0069), kept once: they are set from here too,
 * without having to switch that module on.
 */
export function BookTranslationSetup({ m, onSet, onReady }: { m: Module; onSet: (settings: Record<string, unknown>) => Promise<unknown>; onReady?: () => void }) {
  const shared = useResource(subtitleTranslationResource).data
  const tx = t.server.translation
  const ready = useRef(onReady)
  useEffect(() => {
    ready.current = onReady
  })
  const mine = (key: string) => m.settings.find((s) => s.key === key)
  const common = (key: string) => shared?.feature.settings.find((s) => s.key === key)
  const filled = (s?: ModuleSetting) => !!s && (s.type === 'secret' ? !!s.has_value : !!s.value) // i18n-ignore: a setting's type
  const chosen = String(mine('provider')?.value || 'same') // i18n-ignore: setting value
  const same = chosen === 'same' // i18n-ignore: setting value
  const provider = same ? (shared?.provider ?? '') : chosen
  const own = provider === 'claude' ? 'claude_model' : 'other_model' // i18n-ignore: setting keys
  const p = prefix[provider] ?? ''
  const model = filled(common(`${p}model`)) || (!same && filled(mine('other_model')))
  const set = !!shared && (provider === 'compatible' ? filled(common('other_url')) && model : filled(common(`${p}key`)) && (provider === 'claude' || model)) // i18n-ignore: setting keys
  useEffect(() => {
    if (set) ready.current?.()
  }, [set])
  if (!shared) return <p className={styles.loading}>{t.common.loading}</p>

  // With the subtitles' provider, all of its settings; with another, its key and address: the model is ours.
  const theirs = shared.feature.settings.filter((s) => (same ? s.key === 'provider' || s.key.startsWith(p) : s.key.startsWith(p) && s.key !== `${p}model`)) // i18n-ignore: setting keys
  const ours = m.settings.filter((s) => s.key === 'provider' || (!same && s.key === own)) // i18n-ignore: setting keys
  return (
    <div className={styles.wrap}>
      <div className={parts.fields}>
        {ours.map((s) => (
          <Field key={s.key} s={s} onSave={(v) => onSet({ [s.key]: v })} />
        ))}
      </div>
      <p className={parts.muted}>{tx.shared}</p>
      <div className={parts.fields}>
        {theirs.map((s) => (
          <Field key={s.key} s={s} onSave={(v) => translationApi.set({ settings: { [s.key]: v } })} />
        ))}
      </div>
      <p className={parts.muted}>{tx.booksLeave}</p>
    </div>
  )
}
