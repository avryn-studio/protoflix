import { AudioLines, Copy, MessageSquareText, Trash2, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { CSSProperties, ReactNode } from 'react'
import { t } from '../../i18n'
import type { BookNote, NoteColor } from './data'
import { colors, inkOf } from './look'
import type { Box } from './view'
import styles from './Passage.module.css'

/* What shows beside a passage: what to do with the words chosen, a highlight and its note, a footnote. */

/** Under the passage, or above it when the room is there; at the bottom of a phone. */
export function Bubble({ box, wide, label, children }: { box: Box; wide?: boolean; label: string; children: ReactNode }) {
  const below = box.top + box.height
  const under = window.innerHeight - below > (wide ? 280 : 90) || window.innerHeight - below >= box.top
  return (
    <div
      className={styles.bubble}
      role="group"
      aria-label={label}
      data-wide={wide || undefined}
      data-panel=""
      data-under={under || undefined}
      style={{ '--x': `${Math.round(box.left + box.width / 2)}px`, '--y': under ? `${Math.round(below + 12)}px` : `${Math.round(window.innerHeight - box.top + 12)}px`, '--room': `${Math.round((under ? window.innerHeight - below : box.top) - 28)}px` } as CSSProperties}
    >
      {children}
    </div>
  )
}

function Colors({ value, onPick }: { value?: NoteColor; onPick: (c: NoteColor) => void }) {
  const tr = t.books.reader
  return (
    <span className={styles.colors}>
      {colors.map((c) => (
        <button key={c} type="button" style={inkOf(c)} aria-label={tr.highlightIn(tr.colors[c])} title={tr.colors[c]} aria-pressed={value ? c === value : undefined} onClick={() => onPick(c)} />
      ))}
    </span>
  )
}

function Act({ label, onClick, children }: { label: string; onClick: () => void; children: ReactNode }) {
  return (
    <button type="button" className={styles.act} aria-label={label} title={label} onClick={onClick}>
      {children}
    </button>
  )
}

/** The words just chosen. */
export function SelectionBar({ box, onPick, onNote, onCopy, onListen }: { box: Box; onPick: (c: NoteColor) => void; onNote: () => void; onCopy: () => void; onListen?: () => void }) {
  const tr = t.books.reader
  return (
    <Bubble box={box} label={tr.passage}>
      <div className={styles.bar}>
        <Colors onPick={onPick} />
        <i aria-hidden="true" />
        <Act label={tr.writeNote} onClick={onNote}>
          <MessageSquareText size={19} />
        </Act>
        <Act label={tr.copy} onClick={onCopy}>
          <Copy size={18} />
        </Act>
        {onListen && (
          <Act label={tr.listenHere} onClick={onListen}>
            <AudioLines size={19} />
          </Act>
        )}
      </div>
    </Bubble>
  )
}

/** A highlight, its colour and its note. What is written is kept as one leaves. */
export function NoteCard({ note, box, write, onChange, onRemove, onCopy, onClose }: { note: BookNote; box: Box; write: boolean; onChange: (p: { color?: NoteColor; note?: string }) => void; onRemove: () => void; onCopy: () => void; onClose: () => void }) {
  const tr = t.books.reader
  const [text, setText] = useState(note.note)
  const last = useRef({ text: note.note, saved: note.note, gone: false, onChange })
  useEffect(() => {
    last.current = { ...last.current, text, onChange }
  })
  useEffect(() => {
    const l = last
    return () => {
      const { text: said, saved, gone, onChange: change } = l.current
      if (gone || said.trim() === saved) return
      l.current.saved = said.trim()
      change({ note: said.trim() })
    }
  }, [])
  return (
    <Bubble box={box} wide label={tr.noteOf}>
      <div className={styles.bar}>
        <Colors value={note.color} onPick={(color) => onChange({ color })} />
        <span className={styles.push} />
        <Act label={tr.copy} onClick={onCopy}>
          <Copy size={18} />
        </Act>
        <Act
          label={tr.removeNote}
          onClick={() => {
            last.current.gone = true
            onRemove()
          }}
        >
          <Trash2 size={18} />
        </Act>
        <Act label={t.common.close} onClick={onClose}>
          <X size={19} />
        </Act>
      </div>
      <textarea
        ref={(el) => {
          if (write && el && !el.dataset.met) {
            el.dataset.met = '1'
            el.focus()
          }
        }}
        className={styles.write}
        value={text}
        maxLength={10_000}
        rows={3}
        placeholder={tr.notePlaceholder}
        aria-label={tr.noteOf}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) onClose()
        }}
      />
    </Bubble>
  )
}

/** A footnote, read without leaving the page. */
export function Footnote({ text, box, onFollow, onClose }: { text: string; box: Box; onFollow: () => void; onClose: () => void }) {
  const tr = t.books.reader
  const ref = useRef<HTMLParagraphElement>(null)
  useEffect(() => ref.current?.focus(), [])
  return (
    <Bubble box={box} wide label={tr.footnote}>
      <p ref={ref} tabIndex={-1} className={styles.foot}>
        {text}
      </p>
      <div className={styles.bar}>
        <button type="button" className={styles.word} onClick={onFollow}>
          {tr.followNote}
        </button>
        <span className={styles.push} />
        <button type="button" className={styles.word} onClick={onClose}>
          {t.common.close}
        </button>
      </div>
    </Bubble>
  )
}

/** A picture of the book, over the whole screen; a press shows it closer, another gives it back. */
export function Picture({ picture, alt, onClose }: { picture: Blob; alt: string; onClose: () => void }) {
  const tr = t.books.reader
  const [url, setUrl] = useState('')
  const [near, setNear] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const u = URL.createObjectURL(picture)
    setUrl(u)
    return () => URL.revokeObjectURL(u)
  }, [picture])
  useEffect(() => {
    box.current?.querySelector<HTMLElement>('button')?.focus()
  }, [])
  return (
    <div ref={box} className={styles.picture} role="dialog" aria-modal="true" aria-label={alt || tr.picture} data-near={near || undefined}>
      {url && (
        <button
          type="button"
          className={styles.view}
          aria-label={near ? tr.zoomOut : tr.zoomIn}
          onClick={(e) => {
            const at = { x: e.clientX / window.innerWidth, y: e.clientY / window.innerHeight }
            const el = e.currentTarget
            setNear((n) => !n)
            requestAnimationFrame(() => el.scrollTo((el.scrollWidth - el.clientWidth) * at.x, (el.scrollHeight - el.clientHeight) * at.y))
          }}
        >
          <img src={url} alt={alt} />
        </button>
      )}
      <button type="button" className={styles.shut} aria-label={t.common.close} title={t.common.close} onClick={onClose}>
        <X size={22} />
      </button>
    </div>
  )
}
