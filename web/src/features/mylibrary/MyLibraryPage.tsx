import { ChevronLeft, ChevronRight, CloudUpload, Image as ImageIcon, Lock, Music, Pause, Play, RotateCcw, Video, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { CSSProperties, DragEvent } from 'react'
import { AlbumCover } from '../../components/AlbumCover'
import { Artwork } from '../../components/Artwork'
import { art } from '../../design/scenes'
import type { Album } from '../../data/music'
import type { ArtworkSpec } from '../../data/types'
import { useCurrentMember } from '../../lib/household'
import { useServerSession } from '../../lib/serverSession'
import { usePlayer } from '../../lib/player'
import { formatNumber, t } from '../../i18n'
import { Segmented } from '../admin/ui'
import styles from './MyLibrary.module.css'
import { ServerMyLibrary } from './ServerMyLibrary'

type Tab = 'photo' | 'video' | 'music'

type Shot = { id: string; title: string; ratio: number; spec?: ArtworkSpec; url?: string }
type Clip = { id: string; title: string; duration: string; spec: ArtworkSpec }
type Upload = { id: string; name: string; sizeMb: number; progress: number; state: 'sending' | 'paused' | 'done' | 'quota'; url?: string; kind: Tab }

const presets = Object.values(art)
const shot = (i: number, title: string, ratio: number): Shot => ({ id: `ph${i}`, title, ratio, spec: { ...presets[i % presets.length], seed: `ph-${i}` } as ArtworkSpec })

/* Demo content: drawn scenes stand in for the person's own photos and videos. */
const albums = [
  { id: 'a1', title: 'Bretagne', when: 'Août 2024', shots: [shot(1, 'Pointe du Raz', 1.5), shot(2, 'Le phare', 0.75), shot(3, 'Marée basse', 1.5), shot(4, 'Crozon', 1.33), shot(5, 'Dernier soir', 1.78), shot(6, 'Port de Camaret', 1)] }, // i18n-ignore: demo content
  { id: 'a2', title: 'Anniversaire de Léo', when: 'Mai 2024', shots: [shot(7, 'Le gâteau', 1.33), shot(8, 'Jardin', 0.75), shot(9, 'Lampions', 1.5), shot(10, 'Fin de soirée', 1.33)] }, // i18n-ignore: demo content
  { id: 'a3', title: 'Montagne', when: 'Février 2024', shots: [shot(11, 'Col', 1.78), shot(12, 'Refuge', 1), shot(13, 'Crêtes', 1.5), shot(14, 'Aube', 0.8), shot(15, 'Descente', 1.5)] }, // i18n-ignore: demo content
]

const clips: Clip[] = [
  { id: 'v1', title: 'Bretagne · drone', duration: '3:42', spec: { ...presets[2], seed: 'v1' } as ArtworkSpec }, // i18n-ignore: demo content
  { id: 'v2', title: 'Premiers pas', duration: '1:08', spec: { ...presets[4], seed: 'v2' } as ArtworkSpec }, // i18n-ignore: demo content
  { id: 'v3', title: 'Concert de l’école', duration: '12:30', spec: { ...presets[5], seed: 'v3' } as ArtworkSpec }, // i18n-ignore: demo content
  { id: 'v4', title: 'Lampions du 14 juillet', duration: '2:15', spec: { ...presets[1], seed: 'v4' } as ArtworkSpec }, // i18n-ignore: demo content
  { id: 'v5', title: 'Ski · première piste', duration: '4:51', spec: { ...presets[3], seed: 'v5' } as ArtworkSpec }, // i18n-ignore: demo content
]

/** Personal recordings play through the same mini-player as the music library. */
const recordings: Album[] = [
  { id: 'my_demos', title: 'Démos guitare', artist: 'Moi', year: 2024, genre: 'Enregistrements', format: 'FLAC 24 bits · 48 kHz', hiRes: true, palette: ['#1b1f24', '#e9d9b0', '#c9733d'], motif: 'wave', addedDaysAgo: 3, tracks: [{ n: 1, title: 'Riff du dimanche', duration: 142 }, { n: 2, title: 'Balade en ré', duration: 211 }, { n: 3, title: 'Essai capo 2', duration: 98 }] }, // i18n-ignore: demo content
  { id: 'my_voice', title: 'Mémos vocaux', artist: 'Moi', year: 2024, genre: 'Enregistrements', format: 'AAC · 128 kb/s', hiRes: false, palette: ['#14202a', '#7fd6c2', '#f0f0f0'], motif: 'rings', addedDaysAgo: 12, tracks: [{ n: 1, title: 'Idée de chanson', duration: 64 }, { n: 2, title: 'Mélodie du train', duration: 48 }] }, // i18n-ignore: demo content
  { id: 'my_school', title: 'Chorale de Léo', artist: 'École des Tilleuls', year: 2023, genre: 'Enregistrements', format: 'MP3 · 320 kb/s', hiRes: false, palette: ['#2a1a10', '#f6d77a', '#e86a4a'], motif: 'grid', addedDaysAgo: 180, tracks: [{ n: 1, title: 'Chant d’ouverture', duration: 175 }, { n: 2, title: 'Final', duration: 203 }] }, // i18n-ignore: demo content
]

/** 12,5 Go — always in gigabytes, one decimal at most. */
const gb = (n: number) => `${formatNumber(n, 1)} ${t.units.bytes[3]}`

const flat = albums.flatMap((a) => a.shots.map((s) => ({ ...s, album: a.title })))

function Lightbox({ list, index, onClose, onMove }: { list: (Shot & { album: string })[]; index: number; onClose: () => void; onMove: (i: number) => void }) {
  const s = list[index]
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
      if (e.key === 'ArrowRight') onMove((index + 1) % list.length)
      if (e.key === 'ArrowLeft') onMove((index - 1 + list.length) % list.length)
    }
    window.addEventListener('keydown', on)
    return () => window.removeEventListener('keydown', on)
  }, [index, list.length, onClose, onMove])
  return (
    <div className={styles.lightbox} role="dialog" aria-label={s.title} onClick={onClose}>
      <figure className={styles.lbFigure} key={s.id} onClick={(e) => e.stopPropagation()} style={{ aspectRatio: s.ratio } as CSSProperties}>
        {s.url ? <img src={s.url} alt={s.title} className={styles.fill} /> : <Artwork spec={s.spec!} className={styles.fill} />}
      </figure>
      <figcaption className={styles.lbCaption} onClick={(e) => e.stopPropagation()}>
        <b>{s.title}</b> · {s.album}
        <span className={styles.lbCount}>
          {index + 1} / {list.length}
        </span>
      </figcaption>
      <button className={`${styles.lbNav} ${styles.lbPrev}`} onClick={(e) => (e.stopPropagation(), onMove((index - 1 + list.length) % list.length))} aria-label={t.catalog.myLibrary.previous}>
        <ChevronLeft size={26} />
      </button>
      <button className={`${styles.lbNav} ${styles.lbNext}`} onClick={(e) => (e.stopPropagation(), onMove((index + 1) % list.length))} aria-label={t.catalog.myLibrary.next}>
        <ChevronRight size={26} />
      </button>
      <button className={styles.lbClose} onClick={onClose} aria-label={t.common.close}>
        <X size={20} />
      </button>
    </div>
  )
}

export function MyLibraryPage() {
  const session = useServerSession()
  return session.state === 'signed_in' ? <ServerMyLibrary /> : <DemoMyLibrary />
}

function DemoMyLibrary() {
  const me = useCurrentMember()
  const player = usePlayer()
  const [tab, setTab] = useState<Tab>('photo')
  const [uploads, setUploads] = useState<Upload[]>([])
  const [mine, setMine] = useState<Shot[]>([])
  const [dragging, setDragging] = useState(false)
  const [open, setOpen] = useState<number | null>(null)
  const input = useRef<HTMLInputElement>(null)
  const usedGb = 38.2 + uploads.filter((u) => u.state === 'done').reduce((n, u) => n + u.sizeMb / 1024, 0)
  const freeMb = (me.quotaGb - usedGb) * 1024

  // Resumable uploads (demo): progress advances, pause holds, quota is checked up front.
  useEffect(() => {
    if (!uploads.some((u) => u.state === 'sending')) return
    const id = window.setInterval(
      () =>
        setUploads((list) =>
          list.map((u) => {
            if (u.state !== 'sending') return u
            const progress = Math.min(1, u.progress + 24 / Math.max(u.sizeMb, 8))
            return progress >= 1 ? { ...u, progress: 1, state: 'done' } : { ...u, progress }
          }),
        ),
      300,
    )
    return () => window.clearInterval(id)
  }, [uploads])

  // Finished images join the photo wall, at the top of a "Récents" group.
  useEffect(() => {
    const doneImages = uploads.filter((u) => u.state === 'done' && u.url && !mine.some((m) => m.id === u.id))
    if (doneImages.length) {
      const id = window.setTimeout(() => setMine((m) => [...doneImages.map((u) => ({ id: u.id, title: u.name, ratio: 1.33, url: u.url })), ...m]), 0)
      return () => window.clearTimeout(id)
    }
  }, [uploads, mine])

  const addFiles = (files: FileList | File[]) => {
    const list = Array.from(files)
    let room = freeMb
    setUploads((u) => [
      ...list.map((f, i) => {
        const sizeMb = Math.max(0.2, f.size / 1_048_576)
        const fits = sizeMb <= room
        room -= fits ? sizeMb : 0
        const kind: Tab = f.type.startsWith('video') ? 'video' : f.type.startsWith('audio') ? 'music' : 'photo'
        return {
          id: `up${Date.now()}${i}`,
          name: f.name,
          sizeMb,
          progress: 0,
          state: fits ? ('sending' as const) : ('quota' as const),
          url: f.type.startsWith('image') ? URL.createObjectURL(f) : undefined,
          kind,
        }
      }),
      ...u,
    ])
  }
  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    setDragging(false)
    if (e.dataTransfer.files.length) addFiles(e.dataTransfer.files)
  }

  const wall = mine.length ? [{ id: 'recent', title: t.catalog.myLibrary.justAdded, when: t.catalog.myLibrary.today, shots: mine }, ...albums] : albums
  const lightboxList = [...mine.map((s) => ({ ...s, album: t.catalog.myLibrary.recent })), ...flat]
  const counts = { photo: flat.length + mine.length, video: clips.length, music: recordings.reduce((n, r) => n + r.tracks.length, 0) }
  const pct = Math.min(1, usedGb / me.quotaGb)

  return (
    <div
      className={styles.page}
      style={{ '--hue': me.hue } as CSSProperties}
      onDragOver={(e) => {
        e.preventDefault()
        setDragging(true)
      }}
      onDragLeave={(e) => e.currentTarget === e.target && setDragging(false)}
      onDrop={onDrop}
    >
      <header className={styles.head}>
        <div>
          <p className={styles.private}>
            <Lock size={13} aria-hidden="true" /> {t.catalog.myLibrary.private}
          </p>
          <h1 className={styles.title}>{t.catalog.myLibrary.title}</h1>
        </div>
        <div className={styles.quota}>
          <div className={styles.quotaText}>
            <span>
              <b className="tabular">{gb(usedGb)}</b> {t.catalog.myLibrary.of} {gb(me.quotaGb)}
            </span>
            <span className={styles.quotaFree}>{t.catalog.myLibrary.free(gb(Math.max(0, me.quotaGb - usedGb)))}</span>
          </div>
          <div className={styles.quotaBar}>
            <span style={{ transform: `scaleX(${pct})` }} data-high={pct > 0.85 || undefined} />
          </div>
        </div>
        <button className={styles.primary} onClick={() => input.current?.click()}>
          <CloudUpload size={17} aria-hidden="true" /> {t.catalog.myLibrary.addFiles}
        </button>
        <input ref={input} type="file" multiple accept="image/*,video/*,audio/*" hidden onChange={(e) => e.target.files && addFiles(e.target.files)} />
      </header>

      <div className={styles.tabs}>
        <Segmented
          label={t.catalog.myLibrary.fileType}
          value={tab}
          onChange={setTab}
          options={[
            { id: 'photo', label: t.catalog.myLibrary.tabs.photo, count: counts.photo },
            { id: 'video', label: t.catalog.myLibrary.tabs.video, count: counts.video },
            { id: 'music', label: t.catalog.myLibrary.tabs.music, count: counts.music },
          ]}
        />
      </div>

      <div key={tab} className={styles.body}>
        {tab === 'photo' &&
          wall.map((a) => (
            <section key={a.id} className={styles.album} aria-labelledby={`al-${a.id}`}>
              <header className={styles.albumHead}>
                <h2 id={`al-${a.id}`}>{a.title}</h2>
                <span>
                  {a.when} · {t.catalog.myLibrary.photos(a.shots.length)}
                </span>
              </header>
              <div className={styles.wall}>
                {a.shots.map((s, i) => (
                  <button
                    key={s.id}
                    className={styles.shot}
                    style={{ '--r': s.ratio, '--i': i } as CSSProperties}
                    onClick={() => setOpen(lightboxList.findIndex((x) => x.id === s.id))}
                    aria-label={s.title}
                  >
                    {s.url ? <img src={s.url} alt="" className={styles.fill} /> : <Artwork spec={s.spec!} className={styles.fill} />}
                    <span className={styles.shotTitle}>{s.title}</span>
                  </button>
                ))}
              </div>
            </section>
          ))}

        {tab === 'video' && (
          <div className={styles.clips}>
            {clips.map((c, i) => (
              <button key={c.id} className={styles.clip} style={{ '--i': i } as CSSProperties}>
                <span className={styles.clipArt}>
                  <Artwork spec={c.spec} className={styles.fill} />
                  <span className={styles.clipPlay} aria-hidden="true">
                    <Play size={18} fill="currentColor" strokeWidth={0} />
                  </span>
                  <span className={styles.duration}>{c.duration}</span>
                </span>
                <span className={styles.clipTitle}>{c.title}</span>
              </button>
            ))}
          </div>
        )}

        {tab === 'music' && (
          <ul className={styles.recordings}>
            {recordings.map((r, i) => {
              const current = player.album?.id === r.id
              return (
                <li key={r.id} className={styles.recording} style={{ '--i': i } as CSSProperties}>
                  <span className={styles.recCover}>
                    <AlbumCover album={r} bare className={styles.fill} />
                  </span>
                  <span className={styles.recText}>
                    <b>{r.title}</b>
                    <span>
                      {r.artist} · {t.catalog.myLibrary.recordings(r.tracks.length)} · {r.format}
                    </span>
                  </span>
                  <button className={styles.recPlay} onClick={() => (current ? player.toggle() : player.play(r))} aria-label={current && player.playing ? t.catalog.music.pause : t.catalog.music.listenTo(r.title)}>
                    {current && player.playing ? <Pause size={18} fill="currentColor" strokeWidth={0} /> : <Play size={18} fill="currentColor" strokeWidth={0} style={{ marginLeft: 2 }} />}
                  </button>
                </li>
              )
            })}
          </ul>
        )}
      </div>

      {/* ---------- Uploads ---------- */}
      {uploads.length > 0 && (
        <aside className={styles.uploads} aria-label={t.catalog.myLibrary.uploads}>
          <header className={styles.upHead}>
            <b>
              {t.catalog.myLibrary.uploads} · {uploads.filter((u) => u.state === 'done').length}/{uploads.length}
            </b>
            <button className={styles.upClear} onClick={() => setUploads((u) => u.filter((x) => x.state !== 'done'))}>
              {t.catalog.myLibrary.hideDone}
            </button>
          </header>
          <ul className={styles.upList}>
            {uploads.map((u) => (
              <li key={u.id} className={styles.upItem} data-state={u.state}>
                <span className={styles.upIcon} aria-hidden="true">
                  {u.kind === 'photo' ? <ImageIcon size={15} /> : u.kind === 'video' ? <Video size={15} /> : <Music size={15} />}
                </span>
                <span className={styles.upMain}>
                  <span className={styles.upName}>{u.name}</span>
                  {u.state === 'quota' ? (
                    <span className={styles.upError}>{t.catalog.myLibrary.noRoom(gb(Math.max(0, freeMb / 1024)))}</span>
                  ) : (
                    <span className={styles.upBar}>
                      <span style={{ transform: `scaleX(${u.progress})` }} />
                    </span>
                  )}
                </span>
                {u.state === 'sending' && (
                  <button className={styles.upBtn} onClick={() => setUploads((l) => l.map((x) => (x.id === u.id ? { ...x, state: 'paused' } : x)))} aria-label={t.catalog.myLibrary.pause}>
                    <Pause size={14} />
                  </button>
                )}
                {u.state === 'paused' && (
                  <button className={styles.upBtn} onClick={() => setUploads((l) => l.map((x) => (x.id === u.id ? { ...x, state: 'sending' } : x)))} aria-label={t.catalog.myLibrary.resume}>
                    <RotateCcw size={14} />
                  </button>
                )}
              </li>
            ))}
          </ul>
        </aside>
      )}

      {dragging && (
        <div className={styles.drop} aria-hidden="true">
          <CloudUpload size={44} strokeWidth={1.4} />
          <p>{t.catalog.myLibrary.dropTitle}</p>
          <span>{t.catalog.myLibrary.dropText}</span>
        </div>
      )}

      {open !== null && open >= 0 && <Lightbox list={lightboxList} index={open} onClose={() => setOpen(null)} onMove={setOpen} />}
    </div>
  )
}
