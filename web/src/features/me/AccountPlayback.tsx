import type { ReactNode } from 'react'
import { Artwork } from '../../components/Artwork'
import { Button } from '../../design/primitives/Button'
import { Select } from '../../design/primitives/Field'
import { Segmented } from '../../design/primitives/Segmented'
import { Skeleton } from '../../design/primitives/Skeleton'
import { Switch } from '../../design/primitives/Switch'
import { useResource } from '../../api/store'
import { formatBitrate, t } from '../../i18n'
import { audioLabel, subtitleLabel } from '../../lib/account'
import type { Prefs } from '../../lib/account'
import { artFor } from '../../lib/library'
import { preferencesResource } from '../../lib/playbackPrefs'
import { SoundLanguages, StyledSubtitles, SubtitleLanguages, VoiceBoost } from './LanguagePrefs'
import type { LanguagesProps } from './LanguagePrefs'
import { Group, Setting } from './accountParts'
import styles from './Account.module.css'

export type SavePref = <K extends keyof Prefs>(k: K, v: Prefs[K]) => void
/** `accountId`: empty without a server, where the choices stay in this browser. */
type Props = { p: Prefs; save: SavePref; accountId: string; done: (p: Promise<unknown>) => void }

/** The choices of quality away from home, read in the language shown. */
const qualityLabel = (): Record<Prefs['remoteQuality'], string> => ({
  original: t.account.page.qualityOriginal,
  '1080-20': `1080p · ${formatBitrate(20_000_000)}`,
  '1080-8': `1080p · ${formatBitrate(8_000_000)}`,
  '720-4': `720p · ${formatBitrate(4_000_000)}`,
})

/** The account's languages, or the wait for them, or a way to ask again. */
function Languages({ accountId, done, children }: { accountId: string; done: Props['done']; children: (l: LanguagesProps) => ReactNode }) {
  const { data, error, refresh } = useResource(preferencesResource, accountId)
  if (data) return children({ accountId, prefs: data, done })
  if (error)
    return (
      <div className={styles.failed} role="alert">
        <p>{t.account.languages.unread}</p>
        <Button variant="secondary" size="sm" onClick={() => void refresh()}>
          {t.common.retry}
        </Button>
      </div>
    )
  return (
    <div className={styles.waiting} role="status" aria-label={t.common.loading}>
      <Skeleton width="38%" />
      <Skeleton height={44} />
    </div>
  )
}

export function PlaybackSection({ p, save, accountId, done }: Props) {
  const tp = t.account.page
  return (
    <>
      <Group title={tp.sound} i={0}>
        {accountId ? (
          <Languages accountId={accountId} done={done}>
            {(l) => (
              <>
                <SoundLanguages {...l} />
                <VoiceBoost {...l} />
              </>
            )}
          </Languages>
        ) : (
          <Setting label={tp.audio} hint={audioLabel(p.audio)}>
            <Segmented
              label={tp.audio}
              value={p.audio}
              onChange={(v) => save('audio', v)}
              options={[
                { id: 'original', label: tp.audioOriginal },
                { id: 'fr', label: tp.french },
                { id: 'en', label: tp.english },
              ]}
            />
          </Setting>
        )}
      </Group>
      <Group title={tp.during} i={1}>
        <Setting toggle label={tp.autoplay} hint={tp.autoplayHint}>
          <Switch hue="var(--hue)" label={tp.autoplay} checked={p.autoplayNext} onChange={(v) => save('autoplayNext', v)} />
        </Setting>
        <Setting toggle label={tp.skipIntro} hint={tp.skipIntroHint}>
          <Switch hue="var(--hue)" label={tp.skipIntro} checked={p.skipIntro} onChange={(v) => save('skipIntro', v)} />
        </Setting>
        <Setting label={tp.remoteQuality} hint={tp.remoteQualityHint}>
          <Select aria-label={tp.remoteQuality} value={p.remoteQuality} onChange={(e) => save('remoteQuality', e.target.value as Prefs['remoteQuality'])}>
            {Object.entries(qualityLabel()).map(([k, v]) => (
              <option key={k} value={k}>
                {v}
              </option>
            ))}
          </Select>
        </Setting>
      </Group>
      <Group title={tp.trailers} i={2}>
        <Setting label={tp.trailersFrom} hint={tp.trailersHint}>
          <Segmented
            label={tp.trailers}
            value={p.trailers}
            onChange={(v) => save('trailers', v)}
            options={[
              { id: 'ask', label: tp.trailersAsk },
              { id: 'allow', label: tp.trailersAllow },
            ]}
          />
        </Setting>
        <Setting toggle label={tp.heroTrailer} hint={tp.heroTrailerHint}>
          <Switch hue="var(--hue)" label={tp.heroTrailer} checked={p.heroTrailer} onChange={(v) => save('heroTrailer', v)} />
        </Setting>
      </Group>
    </>
  )
}

export function SubtitlesSection({ p, save, accountId, done }: Props) {
  const tp = t.account.page
  return (
    <>
      {/* The look, judged on a picture before it is judged in words. */}
      <div className={styles.look}>
        <div className={styles.screen}>
          <Artwork spec={artFor('subtitle-preview')} className={styles.scene} />
          <span className={styles.line} data-size={p.subSize} data-bg={p.subBackground || undefined}>
            {tp.subSample}
          </span>
        </div>
        <section className={styles.lookChoices} aria-label={tp.subLook}>
          <Setting label={tp.size}>
            <Segmented
              label={tp.size}
              value={p.subSize}
              onChange={(v) => save('subSize', v)}
              options={[
                { id: 's', label: tp.sizes.s },
                { id: 'm', label: tp.sizes.m },
                { id: 'l', label: tp.sizes.l },
              ]}
            />
          </Setting>
          <Setting toggle label={tp.subBackground} hint={tp.subBackgroundHint}>
            <Switch hue="var(--hue)" label={tp.subBackground} checked={p.subBackground} onChange={(v) => save('subBackground', v)} />
          </Setting>
        </section>
      </div>
      <Group title={tp.subWhen} i={1}>
        {accountId ? (
          <Languages accountId={accountId} done={done}>
            {(l) => (
              <>
                <SubtitleLanguages {...l} />
                <StyledSubtitles {...l} />
              </>
            )}
          </Languages>
        ) : (
          <Setting label={tp.subtitles} hint={subtitleLabel(p.subtitles)}>
            <Segmented
              label={tp.subtitles}
              value={p.subtitles}
              onChange={(v) => save('subtitles', v)}
              options={[
                { id: 'auto', label: tp.subtitlesAuto },
                { id: 'fr', label: tp.french },
                { id: 'en', label: tp.english },
                { id: 'off', label: t.common.none },
              ]}
            />
          </Setting>
        )}
      </Group>
    </>
  )
}
