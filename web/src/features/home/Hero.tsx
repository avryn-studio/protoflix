import { Check, Info, Pause, Play, Plus } from 'lucide-react'
import { useCallback, useEffect, useId, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import type { KeyboardEvent } from 'react'
import { Blank } from '../../components/Blank'
import { Photo } from '../../components/Photo'
import { Button } from '../../design/primitives/Button'
import { IconButton } from '../../design/primitives/IconButton'
import { TechBadge } from '../../components/ui/TechBadge'
import { playerPath, titlePath } from '../../lib/routes'
import type { MediaSummary } from '../../data/types'
import { useMyList } from '../../lib/account'
import { mediaSrc } from '../../lib/media'
import { useReducedMotion } from '../../lib/motion'
import { formatLeft, t, typesetTitle } from '../../i18n'
import styles from './Hero.module.css'

const ROTATE_MS = 9000

type Props = {
  items: MediaSummary[]
  /** Lets the page take on the featured title's colour. */
  onActiveChange?: (item: MediaSummary) => void
}

/** Title logo when the title has one, else a set text title. */
function TitleMark({ item, ghost }: { item: MediaSummary; ghost?: boolean }) {
  if (item.logo) {
    return (
      <img
        {...mediaSrc(item.logo, 'logo')}
        // i18n-ignore: CSS
        sizes="(min-width: 1400px) 480px, 34vw"
        alt={ghost ? '' : item.title}
        className={styles.logo}
        decoding="async"
      />
    )
  }
  return <span className={styles.textTitle}>{typesetTitle(item.title)}</span>
}

export function Hero({ items, onActiveChange }: Props) {
  const navigate = useNavigate()
  const [index, setIndex] = useState(0)
  const [prev, setPrev] = useState<number | null>(null)
  const [hovered, setHovered] = useState(false)
  const [offscreen, setOffscreen] = useState(false)
  const [userPaused, setUserPaused] = useState(false)
  const myList = useMyList()
  const reduce = useReducedMotion()
  const section = useRef<HTMLElement>(null)
  const stripLabel = useId()

  const go = useCallback(
    (next: number) => {
      const target = (next + items.length) % items.length
      if (target === index) return
      setPrev(index)
      setIndex(target)
    },
    [index, items.length],
  )

  useEffect(() => {
    onActiveChange?.(items[index])
  }, [index, items, onActiveChange])

  // Stop the rotation when the hero scrolls out of view.
  useEffect(() => {
    const el = section.current
    if (!el) return
    const io = new IntersectionObserver(([e]) => setOffscreen(e.intersectionRatio < 0.35), {
      threshold: [0, 0.35, 1],
    })
    io.observe(el)
    return () => io.disconnect()
  }, [])

  const paused = hovered || offscreen || userPaused
  const autoplay = !reduce && items.length > 1

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.target instanceof HTMLInputElement) return
    if (e.key === 'ArrowRight') go(index + 1)
    if (e.key === 'ArrowLeft') go(index - 1)
  }

  const item = items[index]
  const ghost = prev !== null ? items[prev] : null
  const inList = myList.has(item.id)
  const toggleList = () => myList.toggle(item.id)

  return (
    <section
      ref={section}
      className={styles.hero}
      aria-roledescription={t.catalog.home.hero.carousel}
      aria-label={t.catalog.home.hero.featured}
      onPointerEnter={() => setHovered(true)}
      onPointerLeave={() => setHovered(false)}
      onKeyDown={onKeyDown}
    >
      <div className={styles.backdrops} aria-hidden="true">
        {items.map((it, i) => (
          <div
            key={it.id}
            className={styles.backdrop}
            data-state={i === index ? 'active' : i === prev ? 'leaving' : 'idle'}
            data-animate={prev !== null || undefined}
          >
            <div className={styles.zoom}>
              <Photo
                name={it.backdrop}
                kind="backdrop"
                sizes="100vw"
                fallback={it.artwork}
                tint={it.tint}
                focusX={it.focusX}
                focusY={0}
                eager={i === 0}
                alive={i === index}
                className={styles.art}
              />
            </div>
          </div>
        ))}
        <div className={styles.scrimLeft} />
        <div className={styles.scrimBottom} />
      </div>

      <div className={styles.copy}>
        {/* Title-specific copy: the outgoing title dissolves while the new one settles. */}
        {/* Announced only when the viewer drives it, not every 9 s of autoplay. */}
        <div className={styles.stage} aria-live={autoplay && !userPaused ? 'off' : 'polite'}>
          {ghost && (
            <div className={`${styles.content} ${styles.ghost}`} key={`ghost-${ghost.id}-${index}`} aria-hidden="true">
              <div className={styles.titleMark}>
                <TitleMark item={ghost} ghost />
              </div>
              <p className={styles.meta}>
                {[ghost.year || '', ghost.genres.join(', '), ghost.extent].filter(Boolean).join(' · ')}
              </p>
              <p className={styles.synopsis}>{ghost.synopsis}</p>
            </div>
          )}
          <div className={styles.content} key={item.id}>
            <h1 className={styles.titleMark}>
              <TitleMark item={item} />
            </h1>
            <p className={styles.meta}>
              {/* Only what is known: a file without metadata has no genre yet. */}
              {[item.year ? String(item.year) : '', item.genres.join(', '), item.extent]
                .filter(Boolean)
                .map((x, i) => (
                  <span key={i} className={styles.metaPart}>
                    {i > 0 && <span className={styles.sep} aria-hidden="true" />}
                    <span>{x}</span>
                  </span>
                ))}
            </p>
            <ul className={styles.badges} aria-label={t.catalog.home.hero.specs}>
              {item.badges.map((b) => (
                <li key={b}>
                  <TechBadge value={b} />
                </li>
              ))}
            </ul>
            <p className={styles.synopsis}>{item.synopsis}</p>
          </div>
        </div>

        {/* Actions stay put across slides: only their labels and state change. */}
        <div className={styles.actions}>
          <Button
            size="lg"
            icon={<Play size={20} fill="currentColor" strokeWidth={0} />}
            onClick={() => navigate(playerPath(item.id))}
          >
            {item.resume ? t.catalog.card.resume : t.catalog.card.watch}
          </Button>
          <Button
            size="lg"
            variant="secondary"
            icon={<Info size={20} strokeWidth={1.75} />}
            onClick={() => navigate(titlePath(item.id), { viewTransition: true })}
          >
            {t.catalog.card.moreInfo}
          </Button>
          <IconButton
            size="lg"
            label={inList ? t.catalog.card.unlist : t.catalog.card.list}
            aria-pressed={inList}
            onClick={toggleList}
          >
            <span className={styles.listIcon} data-on={inList || undefined}>
              <Plus size={22} strokeWidth={2} className={styles.plus} aria-hidden="true" />
              <Check size={22} strokeWidth={2.25} className={styles.check} aria-hidden="true" />
            </span>
          </IconButton>
        </div>

        <div className={styles.resume} data-hidden={!item.resume || undefined}>
          <div
            className={styles.resumeTrack}
            role="progressbar"
            aria-label={t.catalog.home.hero.progress}
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={Math.round((item.resume?.progress ?? 0) * 100)}
          >
            <span style={{ transform: `scaleX(${item.resume?.progress ?? 0})` }} />
          </div>
          <span className={styles.resumeText}>
            {item.resume ? t.catalog.home.hero.left(item.resume.label, formatLeft(item.resume.remainingMin)) : ' '}
          </span>
        </div>
      </div>

      {/* Up next: frames that open on hover to show the title, the active one counting down. */}
      <div className={styles.upNext}>
        <div className={styles.upNextHead}>
          <span id={stripLabel} className={styles.upNextLabel}>
            {t.catalog.home.hero.featured}
            <span className={styles.upNextCount}>
              {index + 1}/{items.length}
            </span>
          </span>
          {autoplay && (
            <IconButton
              size="sm"
              // i18n-ignore: prop value
              tooltip="top"
              label={userPaused ? t.catalog.home.hero.resumeRotation : t.catalog.home.hero.pauseRotation}
              onClick={() => setUserPaused((p) => !p)}
            >
              {userPaused ? (
                <Play size={13} fill="currentColor" strokeWidth={0} aria-hidden="true" />
              ) : (
                <Pause size={13} fill="currentColor" strokeWidth={0} aria-hidden="true" />
              )}
            </IconButton>
          )}
        </div>
        <div className={styles.thumbs} role="tablist" aria-labelledby={stripLabel}>
          {items.map((it, i) => (
            <button
              key={it.id}
              role="tab"
              aria-selected={i === index}
              aria-label={it.title}
              className={styles.thumb}
              data-active={i === index || undefined}
              onClick={() => go(i)}
            >
              <span className={styles.thumbImg}>
                {it.backdrop ? (
                  <img {...mediaSrc(it.backdrop, 'backdrop')} sizes="180px" alt="" decoding="async" />
                ) : (
                  // No image: a plain ground in the title's colour, never a drawn scene.
                  <Blank tint={it.tint} icon={null} />
                )}
              </span>
              {it.logo && (
                <img
                  {...mediaSrc(it.logo, 'logo')}
                  sizes="120px"
                  alt=""
                  loading="lazy"
                  decoding="async"
                  className={styles.thumbLogo}
                />
              )}
              {i === index && (
                <span className={styles.timer} aria-hidden="true">
                  <span
                    key={`${it.id}-${index}`}
                    data-run={autoplay || undefined}
                    data-paused={paused || undefined}
                    style={{ animationDuration: `${ROTATE_MS}ms` }}
                    onAnimationEnd={() => go(index + 1)}
                  />
                </span>
              )}
            </button>
          ))}
        </div>
      </div>
    </section>
  )
}
