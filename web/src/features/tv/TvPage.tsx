import { Antenna, Baby, Clapperboard, Earth, Film, Globe2, Info, ListVideo, MapPin, Mic2, Newspaper, Play, Radio, Search, Trophy, Tv, X } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { createContext, useContext, useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { CSSProperties } from 'react'
import { Photo } from '../../components/Photo'
import { Button } from '../../design/primitives/Button'
import { art } from '../../design/scenes'
import { demoTv } from '../../data/tv'
import { fmtHour } from '../../lib/tvGuide'
import type { Channel, ChannelCategory, Program, TvData } from '../../data/tv'
import { useAmbient } from '../../lib/ambient'
import { ApiError } from '../../lib/api'
import { useTvAllowed, useTvModuleOn } from '../../lib/catalog'
import { DEMO } from '../../lib/demo'
import { useServerSession } from '../../lib/serverSession'
import { useLiveTv, watchChannel } from '../../lib/livetv'
import type { WatchInfo } from '../../lib/livetv'
import { LivePlayer } from './LivePlayer'
import { pointerVars } from '../../lib/motion'
import styles from './TvPage.module.css'
import { errorText } from '../../api/errors'
import { formatDate, formatLeft, t as dict } from '../../i18n'

const MIN = 60_000
/** Guide scale: pixels per minute. */
const PX = 6

const categoryIcon: Record<ChannelCategory, LucideIcon> = {
  tnt: Antenna,
  regional: MapPin,
  international: Earth,
  iptv: ListVideo,
  general: Tv,
  movies: Clapperboard,
  series: Film,
  news: Newspaper,
  sport: Trophy,
  docs: Globe2,
  kids: Baby,
  music: Mic2,
}

/** The line-up on screen: the server's channels when it has some, else the demo. */
const TvCtx = createContext<TvData>(demoTv)
const useTv = () => useContext(TvCtx)
const pointer = pointerVars<HTMLElement>()

/** Live clock, ticking every 15 s while the page is open. */
function useNow() {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 15_000)
    return () => window.clearInterval(id)
  }, [])
  return now
}

/** The channel's logo from the box when there is one, else its initials on its colour. */
function ChannelMark({ c, size = 'md' }: { c: Channel; size?: 'sm' | 'md' }) {
  const [broken, setBroken] = useState(false)
  const logo = c.logo && !broken
  return (
    <span className={styles.mark} data-size={size} data-logo={logo || undefined} style={{ '--ch': c.color } as CSSProperties} aria-hidden="true">
      {logo ? <img src={c.logo} alt="" loading="lazy" decoding="async" onError={() => setBroken(true)} /> : c.short}
    </span>
  )
}

/** Programme picture: its own art when there is one, else the channel's colour and glyph. */
function ProgramArt({ p, sizes, className, bare, onFit }: { p: Program; sizes: string; className?: string; bare?: boolean; onFit?: (fit: 'soft' | 'full') => void }) {
  const c = useTv().channelOf(p.channel)
  const [broken, setBroken] = useState<string | null>(null)
  // The guide's own picture of the programme; the channel's plate if it fails.
  if (p.image && broken !== p.image) {
    return (
      <img
        src={p.image}
        alt=""
        className={`${styles.guideImg} ${className ?? ''}`}
        loading="lazy"
        decoding="async"
        referrerPolicy="no-referrer"
        onError={() => setBroken(p.image!)}
        onLoad={
          bare
            ? (e) => {
                // A portrait or a small picture is not stretched across the hero: it becomes a soft wash of its colours.
                const i = e.currentTarget
                const soft = i.naturalWidth < i.naturalHeight * 1.2 || i.naturalWidth < i.clientWidth * 0.7
                i.dataset.fit = soft ? 'soft' : 'full'
                onFit?.(soft ? 'soft' : 'full')
              }
            : undefined
        }
      />
    )
  }
  if (p.art) {
    return <Photo name={p.art.name} kind={p.art.kind} sizes={sizes} fallback={art.frontier} focusY={0.2} className={className} />
  }
  const Icon = categoryIcon[c.category]
  return (
    <span className={`${styles.plate} ${className ?? ''}`} style={{ '--ch': c.color } as CSSProperties}>
      {bare ? null : c.logo ? (
        <img className={styles.plateLogo} src={c.logo} alt="" loading="lazy" decoding="async" />
      ) : (
        <Icon className={styles.plateIcon} strokeWidth={1.2} aria-hidden="true" />
      )}
    </span>
  )
}

function remaining(p: Program, now: number) {
  return formatLeft(Math.round((p.end - now) / MIN))
}

/* ---------- Hero: the selected channel, live ---------- */
function Live({
  channel,
  program,
  now,
  onWatch,
  notice,
}: {
  channel: Channel
  program: Program
  now: number
  onWatch: (origin: { x: number; y: number }) => void
  notice: string
}) {
  const live = program.start <= now && program.end > now
  const progress = Math.min(1, Math.max(0, (now - program.start) / (program.end - program.start)))
  const next = useTv().upNext(channel.id, Math.max(now, program.end - 1), 3)
  const tt = dict.tv
  // A guide picture that cannot fill the band (a portrait, most often) is also shown whole, beside the title.
  const [fit, setFit] = useState<'soft' | 'full' | null>(null)
  const poster = fit === 'soft' && program.image
  return (
    <section className={styles.live} aria-labelledby="live-title" key={program.id}>
      <span className={styles.liveArt} aria-hidden="true">
        {/* i18n-ignore: sizes attribute */}
        <ProgramArt p={program} sizes="(min-width: 1600px) 1400px, 90vw" className={styles.fill} bare onFit={setFit} />
      </span>
      <span className={styles.liveShade} aria-hidden="true" />

      <div className={styles.liveBody} data-poster={poster ? true : undefined}>
        {poster && <img className={styles.livePoster} src={program.image} alt="" decoding="async" referrerPolicy="no-referrer" />}
        <div className={styles.liveTop}>
          <ChannelMark c={channel} />
          <span className={styles.liveChannel}>
            {channel.number} · {channel.name}
          </span>
          {live ? (
            <span className={styles.onAir}>
              <span className={styles.pulse} aria-hidden="true" />
              {tt.onAir}
            </span>
          ) : (
            <span className={styles.later}>{tt.at(fmtHour(program.start))}</span>
          )}
        </div>
        <h2 id="live-title" className={styles.liveTitle}>
          {program.title}
        </h2>
        {program.subtitle && <p className={styles.liveSub}>{program.subtitle}</p>}
        <div className={styles.liveTime}>
          <span className="tabular">{fmtHour(program.start)}</span>
          <span className={styles.liveBar}>
            <span style={{ transform: `scaleX(${live ? progress : 0})` }} />
          </span>
          <span className="tabular">{fmtHour(program.end)}</span>
          {live && <span className={styles.left}>{remaining(program, now)}</span>}
        </div>
        <div className={styles.liveActions}>
          <Button size="lg" icon={<Play size={20} fill="currentColor" strokeWidth={0} />} onClick={(e) => {
              const r = e.currentTarget.getBoundingClientRect()
              onWatch({ x: r.left + r.width / 2, y: r.top + r.height / 2 })
            }}
          >
            {live ? tt.watch : tt.watchChannel}
          </Button>
          {notice && (
            <p className={styles.notice} role="status">
              {notice}
            </p>
          )}
        </div>
      </div>

      <aside className={styles.after} aria-label={tt.upNextOn(channel.name)}>
        <p className={styles.afterHead}>{tt.nextOn(channel.name)}</p>
        <ol className={styles.afterList}>
          {next.map((p) => (
            <li key={p.id}>
              <span className={`${styles.afterTime} tabular`}>{fmtHour(p.start)}</span>
              <span className={styles.afterTitle}>{p.title}</span>
              {p.subtitle && <span className={styles.afterSub}>{p.subtitle}</span>}
            </li>
          ))}
        </ol>
      </aside>
    </section>
  )
}

/* ---------- On now: one card per channel ---------- */
function NowCard({ c, now, selected, onSelect, order }: { c: Channel; now: number; selected: boolean; onSelect: () => void; order: number }) {
  const p = useTv().onAir(c.id, now)
  const progress = (now - p.start) / (p.end - p.start)
  return (
    <button
      className={styles.now}
      aria-pressed={selected}
      onClick={onSelect}
      style={{ '--ch': c.color, '--i': order } as CSSProperties}
      {...pointer}
    >
      <span className={styles.nowThumb}>
        <ProgramArt p={p} sizes="200px" className={styles.fill} />
        <span className={styles.nowNum}>{c.number}</span>
      </span>
      <span className={styles.nowText}>
        <span className={styles.nowChannel}>{c.name}</span>
        <span className={styles.nowTitle}>{p.title}</span>
        <span className={styles.nowBar}>
          <span style={{ transform: `scaleX(${progress})` }} />
        </span>
        <span className={styles.nowLeft}>{remaining(p, now)}</span>
      </span>
    </button>
  )
}

/* ---------- Guide ---------- */
function Guide({ now, selected, list, onPick }: { now: number; selected: string; list: Channel[]; onPick: (p: Program) => void }) {
  const tv = useTv()
  const scroller = useRef<HTMLDivElement>(null)
  const timeline = useRef<HTMLDivElement>(null)
  const start = (() => {
    const d = new Date(now - 90 * MIN)
    d.setMinutes(d.getMinutes() < 30 ? 0 : 30, 0, 0)
    return d.getTime()
  })()
  // The whole guide the page loads: from an hour and a half ago to the evening.
  const span = 10 * 60 * MIN
  const end = start + span
  const ticks = Array.from({ length: span / (30 * MIN) }, (_, i) => start + i * 30 * MIN)
  const x = (t: number) => ((t - start) / MIN) * PX

  // Open on the present: half an hour of past at the left edge.
  useLayoutEffect(() => {
    const el = scroller.current
    if (el) el.scrollLeft = Math.max(0, ((now - start) / MIN - 30) * PX)
    follow()
    // Only on first layout: later ticks must not pull the guide back.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // A programme that began off-screen keeps its name at the guide's left edge:
  // its text is pushed by the scroll offset, and clipped by its own block.
  const frame = useRef(0)
  function follow() {
    const el = scroller.current
    if (el) timeline.current?.style.setProperty('--sl', `${el.scrollLeft}px`)
  }
  const onScroll = () => {
    cancelAnimationFrame(frame.current)
    frame.current = requestAnimationFrame(follow)
  }

  return (
    <section className={styles.guide} aria-labelledby="guide-title">
      <header className={styles.guideHead}>
        <h2 id="guide-title" className={styles.h2}>
          {dict.tv.guide}
        </h2>
        <span className={styles.guideDay}>
          {formatDate(now, { weekday: 'long', day: 'numeric', month: 'long' })}
        </span>
        <button
          className={styles.toNow}
          onClick={() => scroller.current?.scrollTo({ left: Math.max(0, ((now - start) / MIN - 30) * PX), behavior: 'smooth' })}
        >
          {dict.tv.now}
        </button>
      </header>

      <div className={styles.grid}>
        <div className={styles.channelCol}>
          <span className={styles.corner} />
          {list.map((c) => (
            <div key={c.id} className={styles.channelCell} data-selected={c.id === selected || undefined}>
              <ChannelMark c={c} size="sm" />
              <span className={styles.channelName}>{c.name}</span>
            </div>
          ))}
        </div>

        <div className={styles.scroller} ref={scroller} onScroll={onScroll}>
          <div className={styles.timeline} ref={timeline} style={{ width: x(end) }}>
            <div className={styles.ruler}>
              {ticks.map((t) => (
                <span key={t} className={styles.tick} style={{ left: x(t) }}>
                  {fmtHour(t)}
                </span>
              ))}
            </div>
            {list.map((c) => (
              <div key={c.id} className={styles.row} data-selected={c.id === selected || undefined}>
                {tv.programsOf(c.id)
                  .filter((p) => p.end > start && p.start < end)
                  .map((p) => {
                    const left = Math.max(0, x(p.start))
                    const width = x(Math.min(p.end, end)) - left
                    const state = p.end <= now ? 'past' : p.start <= now ? 'live' : 'future'
                    return (
                      <button
                        key={p.id}
                        className={styles.block}
                        data-state={state}
                        style={{ left, width, '--x': `${left}px`, '--ch': c.color } as CSSProperties}
                        onClick={() => onPick(p)}
                        title={`${p.title} · ${fmtHour(p.start)} – ${fmtHour(p.end)}`}
                      >
                        <span className={styles.blockText}>
                          <span className={styles.blockTitle}>{p.title}</span>
                          <span className={styles.blockTime}>
                            {fmtHour(p.start)}
                            {p.subtitle && width > 220 ? ` · ${p.subtitle}` : ''}
                          </span>
                        </span>
                        {state === 'live' && (
                          <span className={styles.blockProgress} style={{ width: x(now) - x(p.start) }} />
                        )}
                      </button>
                    )
                  })}
              </div>
            ))}
            <span className={styles.nowLine} style={{ left: x(now) }} aria-hidden="true">
              <span className={styles.nowLabel}>{fmtHour(now)}</span>
            </span>
          </div>
        </div>
      </div>
    </section>
  )
}

const categories: (ChannelCategory | 'all')[] = ['tnt', 'general', 'movies', 'series', 'news', 'sport', 'docs', 'kids', 'music', 'regional', 'international', 'iptv', 'all']

const fold = (s: string) =>
  s
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
    .toLowerCase()

/** Live TV is a module (ADR 0022): when the admin switches it off, say so instead of showing channels. */
export function TvPage() {
  const allowed = useTvAllowed()
  const moduleOn = useTvModuleOn()
  if (!allowed) {
    return (
      <div className={styles.off}>
        <Radio size={28} strokeWidth={1.6} aria-hidden="true" />
        <h1>{dict.tv.title}</h1>
        <p>{moduleOn ? dict.tv.notAllowed : dict.tv.off}</p>
      </div>
    )
  }
  return <TvLive />
}

/**
 * The server's channels once they are known; the demo's only in the demo
 * (a production build has none: frontend.md §3.4). While the line-up loads,
 * and when the server has no channel, the page says so instead of showing any.
 */
function TvLive() {
  const live = useLiveTv()
  const session = useServerSession()
  if (live) return <TvScreen tv={live} />
  if (DEMO && session.state !== 'signed_in' && session.state !== 'checking') return <TvScreen tv={demoTv} />
  return (
    <div className={styles.off} aria-busy={live === undefined || undefined}>
      <Radio size={28} strokeWidth={1.6} aria-hidden="true" />
      <h1>{dict.tv.title}</h1>
      <p>{live === undefined ? dict.tv.loading : dict.tv.noChannels}</p>
    </div>
  )
}

function TvScreen({ tv }: { tv: TvData }) {
  const now = useNow()
  // The first channel of the line-up (the national ones come first).
  const [selected, setSelected] = useState(() => tv.channels[0].id)
  const [picked, setPicked] = useState<string | null>(null)
  // The line-up opens on the national channels; hundreds at once help nobody.
  const [chosenCat, setCat] = useState<ChannelCategory | 'all' | null>(null)
  const [query, setQuery] = useState('')
  const [osd, setOsd] = useState(0)
  // The player opens at once; its stream arrives after (info null until then).
  const [watching, setWatching] = useState<{
    channel: Channel
    info: WatchInfo | null
    error?: string
    waiting?: string
    origin?: { x: number; y: number }
  } | null>(null)
  const request = useRef(0)
  const [notice, setNotice] = useState('')
  const channel = tv.channelOf(selected)
  const program = (picked && tv.schedule.find((p) => p.id === picked)) || tv.onAir(channel.id, now)
  const present = new Set(tv.channels.map((c) => c.category))
  const cats = categories.filter((id) => id === 'all' || present.has(id))
  const cat = chosenCat ?? (present.has('tnt') ? 'tnt' : 'all')
  const q = fold(query.trim())
  // A search looks through every channel, by name or number.
  const list = q
    ? tv.channels.filter((c) => fold(c.name).includes(q) || String(c.number) === q)
    : tv.channels.filter((c) => cat === 'all' || c.category === cat)
  const zapList = list.length ? list : tv.channels
  // Free does not share TF1, M6 and their channels in multiposte: say so rather than leave a gap.
  const noTF1 = tv.source === 'freebox' && !tv.channels.some((c) => c.number === 1)
  useAmbient(channel.color)

  // Asks the server for a channel's stream. When the box is busy (a channel
  // just left is still being released), it tries again for a few seconds.
  const startStream = async (target: Channel) => {
    const mine = ++request.current
    const current = () => mine === request.current
    for (let attempt = 0; ; attempt++) {
      try {
        const info = await watchChannel(target.id)
        if (current()) setWatching((w) => w && { ...w, channel: target, info, error: undefined, waiting: undefined })
        return
      } catch (e) {
        if (!current()) return
        if (e instanceof ApiError && e.code === 'tv_tuner_busy' && attempt < 5) {
          setWatching((w) => w && { ...w, waiting: dict.tv.releasing })
          await new Promise((r) => window.setTimeout(r, 1500))
          if (!current()) return
          continue
        }
        const error = errorText(e)
        setWatching((w) => w && { ...w, info: null, error, waiting: undefined })
        return
      }
    }
  }

  // Watching needs the server: it repackages the box's stream for the browser.
  const watch = (origin: { x: number; y: number }) => {
    setNotice('')
    if (tv.source === 'demo') {
      setNotice(dict.tv.demoNotice)
      return
    }
    setWatching({ channel, info: null, origin })
    void startStream(channel)
  }

  // Inside the player: another channel, without leaving it.
  const switchTo = (target: Channel) => {
    setSelected(target.id)
    setPicked(null)
    setWatching((w) => w && { ...w, channel: target, info: null, error: undefined, waiting: undefined })
    void startStream(target)
  }

  const tune = (id: string) => {
    setSelected(id)
    setPicked(null)
    setOsd(Date.now())
  }

  // Zapping: up and down change channel, like a remote.
  const keys = useRef<(e: KeyboardEvent) => void>(() => {})
  useEffect(() => {
    keys.current = (e) => {
      if (e.target instanceof HTMLInputElement || (e.key !== 'ArrowUp' && e.key !== 'ArrowDown')) return
      if (window.scrollY > 300) return
      e.preventDefault()
      const all = zapList
      const i = all.findIndex((c) => c.id === channel.id)
      const next = all[(i + (e.key === 'ArrowDown' ? 1 : -1) + all.length) % all.length]
      tune(next.id)
    }
  })
  useEffect(() => {
    const on = (e: KeyboardEvent) => keys.current(e)
    window.addEventListener('keydown', on)
    return () => window.removeEventListener('keydown', on)
  }, [])

  const tt = dict.tv
  return (
    <TvCtx.Provider value={tv}>
      <div className={styles.page} style={{ '--ambient': channel.color } as CSSProperties}>
      <div className={styles.heroWrap}>
        <header className={styles.head}>
          <h1 className={styles.pageTitle}>{tt.title}</h1>
          <p className={styles.pageSub}>
            {tt.lineup(tv.channels.length)} · {tv.source === 'freebox' ? tt.freebox : tt.demo}
            <span className={styles.clock}>
              <span className={styles.pulse} aria-hidden="true" />
              {fmtHour(now)}
            </span>
            <span className={styles.keysHint}>{tt.zapHint}</span>
          </p>
          {noTF1 && (
            <p className={styles.gap}>
              <Info size={13} aria-hidden="true" />
              {tt.noTF1}
            </p>
          )}
        </header>

        <Live channel={channel} program={program} now={now} onWatch={watch} notice={notice} />

        {osd > 0 && (
          <div className={styles.osd} key={osd} aria-hidden="true" style={{ '--ch': channel.color } as CSSProperties}>
            <span className={styles.osdNum}>{channel.number}</span>
            <span className={styles.osdName}>{channel.name}</span>
          </div>
        )}

        <div className={styles.lineup}>
          {cats.length > 2 && (
            <div className={styles.cats} role="group" aria-label={tt.themes}>
              {cats.map((id) => (
                <button
                  key={id}
                  className={styles.cat}
                  aria-pressed={!q && cat === id}
                  onClick={() => {
                    setCat(id)
                    setQuery('')
                  }}
                >
                  {tt.categories[id]}
                </button>
              ))}
            </div>
          )}
          <label className={styles.find}>
            <Search size={15} aria-hidden="true" />
            <input type="search" placeholder={tt.searchPlaceholder} value={query} onChange={(e) => setQuery(e.target.value)} aria-label={tt.searchLabel} />
            {query && (
              <button onClick={() => setQuery('')} aria-label={tt.clearSearch}>
                <X size={14} />
              </button>
            )}
          </label>
        </div>

      </div>

      <section className={styles.section} aria-labelledby="on-now">
        <header className={styles.sectionHead}>
          <h2 id="on-now" className={styles.h2}>
            {tt.onNow}
          </h2>
          <span className={styles.count}>
            {tt.count(list.length)}
            {q ? ` ${tt.forQuery(query.trim())}` : ` · ${cats.includes(cat) ? tt.categories[cat] : ''}`}
          </span>
        </header>
        {list.length === 0 && <p className={styles.empty}>{tt.noMatch}</p>}
        <div className={styles.nowGrid} key={`${cat}-${q}`}>
          {list.map((c, i) => (
            <NowCard
              key={c.id}
              c={c}
              now={now}
              order={Math.min(i, 12)}
              selected={c.id === channel.id && !picked}
              onSelect={() => {
                tune(c.id)
                window.scrollTo({ top: 0, behavior: 'smooth' })
              }}
            />
          ))}
        </div>
      </section>

      <Guide
        now={now}
        selected={channel.id}
        list={list}
        onPick={(p) => {
          setSelected(p.channel)
          setPicked(p.start <= now && p.end > now ? null : p.id)
          window.scrollTo({ top: 0, behavior: 'smooth' })
        }}
      />

      {watching && (
        <LivePlayer
          src={watching.info?.playlist ?? null}
          channel={watching.channel}
          quality={watching.info?.quality}
          error={watching.error}
          waiting={watching.waiting}
          origin={watching.origin}
          now={tv.onAir(watching.channel.id, now)}
          next={tv.upNext(watching.channel.id, now, 1)[0]}
          channels={tv.channels}
          onAir={(id) => tv.onAir(id, now)}
          onPick={switchTo}
          onZap={(dir) => {
            // The list on screen behind the player, in its order.
            const all = zapList.some((c) => c.id === watching.channel.id) ? zapList : tv.channels
            const i = all.findIndex((c) => c.id === watching.channel.id)
            switchTo(all[(i + dir + all.length) % all.length])
          }}
          onClose={() => {
            request.current++
            setWatching(null)
          }}
        />
      )}
      </div>
    </TvCtx.Provider>
  )
}
