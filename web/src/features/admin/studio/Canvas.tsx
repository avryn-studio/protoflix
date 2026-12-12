import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { KeyboardEvent, MouseEvent as ReactMouseEvent, PointerEvent as ReactPointerEvent, ReactNode, WheelEvent } from 'react'
import { BookOpen, Copy, CopyPlus, Frame, Globe, Keyboard, Lock, Maximize, MessageSquareText, Minus, OctagonPause, Plus, SquarePlus, Trash2, Unlink, Zap, Workflow, Map as MapIcon, X } from 'lucide-react'
import { t } from '../../../i18n'
import { CardSheet } from './CardSheet'
import { ContextMenu } from './ContextMenu'
import type { MenuItem } from './ContextMenu'
import { familyIcon, familyOf, hueOf } from './families'
import type { CardDoc } from './families'
import { Floating } from './Floating'
import type { Anchor } from './Floating'
import { bounds, pinPoint, short } from './layout'
import type { Shape } from './layout'
import { assignable, pinOf } from './model'
import type { Card, GraphComment, GraphLink, GraphNode, NodeInfo, Scope } from './model'
import { pinLabel, shapesOf, titleOf, typeKind, typeLabel } from './pins'
import type { From } from './pins'
import type { Why } from './explain'
import { QuickAdd } from './QuickAdd'
import styles from './Canvas.module.css'

/*
 * The canvas, a workbench in the manner of node editors: cards placed freely,
 * wires drawn between their pins. A card's shape says what it is for (where a run
 * starts, a step, a value worked out on demand), its colour its family, a pin's
 * colour and shape its type.
 *
 * - Drag from a pin to draw a wire; drop it on a lit pin, on a card, or in the
 *   void to pick a card that takes it, which comes already linked.
 * - Right-click (or double-click) the ground to add a card where it was pressed;
 *   right-click a card or a pin for what can be done with it.
 * - The pointer on a pin says what it is; staying on a card opens its whole sheet.
 * Everything is reachable without a mouse: each card is a button (arrows move it,
 * Delete removes it, the context-menu key opens its menu), each pin is a button
 * (an output, then a compatible input, link them). The server has the last word.
 */

export type PendingLink = { from: string; type: string; exec: boolean }

/** A wire that leads to a card about to be chosen: from an output, or into an input. */
export type Lead = { ref: string; type: string; exec: boolean; dir: 'out' | 'in' }

type Props = {
  scope: Scope
  infos: Record<string, NodeInfo>
  cards: Record<string, Card>
  /** Every card of the catalogue, for the quick search. */
  catalogue: Card[]
  inFunction: boolean
  docs: Record<string, CardDoc> | null
  /** A card's problem, said for its author. */
  explainError?: (err: { code: string; message: string }) => Why
  locale: string
  selected: string | null
  pending: PendingLink | null
  stops: Set<string>
  /** The card of the trial step shown, and the values of that step's outputs. */
  current: string | null
  values: Record<string, string>
  /** A card to bring into view, each time its round changes. */
  focus?: { id: string; round: number } | null
  /** Changes when the cards were tidied: they glide to their new places. */
  arranged?: number
  /** Whether something was copied and may be pasted. */
  canPaste: boolean
  onSelect: (id: string | null) => void
  onPending: (p: PendingLink | null) => void
  /** A wire was dropped where it cannot go: the input's name, what it takes, what it got. */
  onRefused?: (pin: string, want: string, got: string) => void
  onConnect: (from: string, to: string, exec: boolean) => void
  onUnlink: (to: string) => void
  onMove: (id: string, at: [number, number]) => void
  onRemove: (id: string) => void
  /** Several cards chosen together: moved, removed or duplicated as one. */
  onMoveMany: (places: Record<string, [number, number]>) => void
  onRemoveMany: (ids: string[]) => void
  onDuplicateMany: (ids: string[]) => void
  /** Any other change of the scope, as one step of the history (the comment frames). */
  onEdit: (change: (s: Scope) => Scope) => void
  /** A card added where asked, linked to the wire it was picked for. */
  onAdd: (card: Card, at: [number, number], lead?: Lead) => void
  onDuplicate: (id: string) => void
  onCopy: (id: string) => void
  /** Where to paste: a point, or beside the copied card. */
  onPaste: (at: [number, number] | null) => void
  onDetach: (id: string) => void
  onToggleStop: (id: string) => void
  onComment: (id: string) => void
  onTidy: () => void
  /** Several cards (or one) become a function, called where they stood. */
  onExtract?: (ids: string[]) => void
}

const MIN_ZOOM = 0.1
const MAX_ZOOM = 2
const clampZoom = (z: number) => Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, z))
const GRID = 24
/** The zoom a graph opens at when it is too big to be read whole: its text reads at once. */
const OPEN = 0.85
/** Below this, the cards show their title alone, larger, and the frames theirs: the graph is read by its parts. */
const FAR = 0.55
/** Below this, even the cards' titles are too small: the frames' titles alone are read. */
const FARTHER = 0.3
/** How long the pointer stays on a pin before it says what it is, and on a card before its sheet opens. */
const TIP_DELAY = 280
const SHEET_DELAY = 950
/** A press that moves less than this is a click, not a drag. */
const DRAG = 4

type Wire = { from: string; type: string; exec: boolean; to: [number, number]; reversed?: boolean }
type Tip = { anchor: Anchor; side: 'above' | 'right'; kind: 'tip' | 'sheet'; content: ReactNode }

export function Canvas(p: Props) {
  const ts = t.server.studio
  const tw = ts.workbench
  const box = useRef<HTMLDivElement>(null)
  const [size, setSize] = useState({ w: 0, h: 0 })
  const [view, setView] = useState({ x: 40, y: 40, zoom: 1 })
  const [drag, setDrag] = useState<{ id: string; dx: number; dy: number; at: [number, number] } | null>(null)
  const [hover, setHover] = useState<string | null>(null)
  const [gliding, setGliding] = useState(false)
  const [wire, setWire] = useState<Wire | null>(null)
  const [quick, setQuick] = useState<{ screen: { x: number; y: number }; at: [number, number]; lead?: Lead; events?: boolean } | null>(null)
  const [menu, setMenu] = useState<{ screen: { x: number; y: number }; items: MenuItem[]; label: string } | null>(null)
  const [tip, setTip] = useState<Tip | null>(null)
  const [pinned, setPinned] = useState<{ anchor: Anchor; id: string } | null>(null)
  const [keysAt, setKeysAt] = useState<Anchor | null>(null)
  const keysButton = useRef<HTMLButtonElement>(null)
  const pan = useRef<{ x: number; y: number; vx: number; vy: number } | null>(null)
  const press = useRef<{ x: number; y: number; ref: string; dragging: boolean } | null>(null)
  const timers = useRef<number[]>([])
  const fitted = useRef(false)

  const shapes = shapesOf(p.scope, p.infos, p.cards, p.locale)
  // Several cards chosen together (Shift and a rectangle, or Shift and a click), and the rectangle being drawn.
  const [group, setGroup] = useState<Set<string>>(new Set())
  const [lasso, setLassoState] = useState<{ x1: number; y1: number; x2: number; y2: number } | null>(null)
  // The rectangle is read from a ref by the handlers: events may come faster than the drawing.
  const lassoRef = useRef<typeof lasso>(null)
  const setLasso = (l: typeof lasso) => {
    lassoRef.current = l
    setLassoState(l)
  }
  const together = (id: string) => group.size > 1 && group.has(id)
  const comments = p.scope.comments ?? []
  const [frameDrag, setFrameDrag] = useState<{ i: number; mode: 'move' | 'resize'; x: number; y: number; dx: number; dy: number; inside: string[] } | null>(null)
  const [frameChosen, setFrameChosen] = useState<number | null>(null)
  const [renaming, setRenaming] = useState<number | null>(null)
  const [guides, setGuides] = useState<{ x?: number; y?: number }>({})
  // A point of a wire being moved: the wire, the point, where it is.
  const [viaDrag, setViaDrag] = useState<{ link: number; k: number; at: [number, number] } | null>(null)
  const [mapOpen, setMapOpen] = useState(true)
  // The wire under the pointer: it, and the two cards it joins, stand out, drawn above the cards.
  const [hoverLink, setHoverLink] = useState<number | null>(null)
  // Ctrl+F: the cards whose title holds what is typed, gone through with Enter.
  const [find, setFind] = useState<{ q: string; i: number } | null>(null)
  const far = view.zoom < FAR
  const nodeAt = (n: GraphNode): GraphNode => {
    // The cards of a frame being moved go with it.
    if (frameDrag?.mode === 'move' && frameDrag.inside.includes(n.id)) {
      const [x, y] = n.at ?? [0, 0]
      return { ...n, at: [x + frameDrag.dx, y + frameDrag.dy] }
    }
    if (!drag) return n
    if (drag.id === n.id) return { ...n, at: drag.at }
    // The others of the group follow the card held, by as much.
    if (together(drag.id) && group.has(n.id)) {
      const held = p.scope.nodes.find((x) => x.id === drag.id)?.at ?? [0, 0]
      const [x, y] = n.at ?? [0, 0]
      return { ...n, at: [x + drag.at[0] - held[0], y + drag.at[1] - held[1]] }
    }
    return n
  }
  const byId: Record<string, GraphNode> = {}
  for (const n of p.scope.nodes) byId[n.id] = nodeAt(n)

  useLayoutEffect(() => {
    const el = box.current
    if (!el) return
    setSize({ w: el.clientWidth, h: el.clientHeight })
    if (typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(() => setSize({ w: el.clientWidth, h: el.clientHeight }))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  const fit = useCallback(
    (all: boolean) => {
      const b = bounds(p.scope.nodes, shapes, p.scope.comments)
      if (!b || !size.w) return
      const whole = clampZoom(Math.min(1, (size.w - 96) / b.w, (size.h - 96) / b.h))
      if (all || whole >= OPEN) {
        setView({ zoom: whole, x: (size.w - b.w * whole) / 2 - b.x * whole, y: (size.h - b.h * whole) / 2 - b.y * whole })
        return
      }
      // Too big to be read whole: readable, on its first starting point; the map shows the rest.
      const starts = p.scope.nodes
        .filter((n) => shapes[n.id]?.role === 'event')
        .sort((a, c) => (a.at?.[1] ?? 0) - (c.at?.[1] ?? 0) || (a.at?.[0] ?? 0) - (c.at?.[0] ?? 0))
      const [sx, sy] = starts[0]?.at ?? [b.x, b.y]
      setView({ zoom: OPEN, x: 64 - sx * OPEN, y: 64 - sy * OPEN })
    },
    // shapes is recomputed each render; the box only matters when the cards or the size change.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [p.scope.nodes, size.w, size.h],
  )

  // The whole graph in view on opening.
  useEffect(() => {
    if (fitted.current || !size.w || !p.scope.nodes.length) return
    fitted.current = true
    fit(false)
  }, [fit, size.w, p.scope.nodes.length])

  // A card asked for (a problem shown from the header) comes to the middle.
  const focusRound = p.focus?.round
  useEffect(() => {
    if (!p.focus || !size.w) return
    const n = p.scope.nodes.find((x) => x.id === p.focus!.id)
    const s = shapes[p.focus.id]
    if (!n || !s) return
    const [x, y] = n.at ?? [0, 0]
    setView((v) => ({ ...v, x: size.w / 2 - (x + s.width / 2) * v.zoom, y: size.h / 2 - (y + s.height / 2) * v.zoom }))
    // Only when asked again, not when the cards move.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focusRound, size.w])

  // After tidying, the cards glide for a moment instead of jumping.
  useEffect(() => {
    if (!p.arranged) return
    setGliding(true)
    const timer = setTimeout(() => setGliding(false), 760)
    return () => clearTimeout(timer)
  }, [p.arranged])

  // Escape drops a link being made, and a sheet left open.
  useEffect(() => {
    if (!p.pending && !pinned) return
    const esc = (e: globalThis.KeyboardEvent) => {
      if (e.key !== 'Escape') return
      p.onPending(null)
      setPinned(null)
    }
    // A press outside the open sheet closes it.
    const down = (e: PointerEvent) => {
      if (pinned && !(e.target as Element).closest?.('[data-pinned-sheet]')) setPinned(null)
    }
    window.addEventListener('keydown', esc)
    document.addEventListener('pointerdown', down, true)
    return () => {
      window.removeEventListener('keydown', esc)
      document.removeEventListener('pointerdown', down, true)
    }
  }, [p, pinned])

  /** A frame around the chosen cards, with room for its title; renamed at once. */
  const frameChosenCards = () => {
    const ids = group.size > 1 ? [...group] : p.selected ? [p.selected] : []
    const nodes = p.scope.nodes.filter((n) => ids.includes(n.id))
    const b = bounds(nodes, shapes)
    if (!b) return
    const c: GraphComment = { text: tw.hint.commentDefault, at: [Math.round(b.x - 32), Math.round(b.y - 64)], size: [Math.round(b.w + 64), Math.round(b.h + 96)] }
    p.onEdit((s) => ({ ...s, comments: [...(s.comments ?? []), c] }))
    setFrameChosen(comments.length)
    setRenaming(comments.length)
  }
  useEffect(() => {
    const keys = (e: globalThis.KeyboardEvent) => {
      const el = e.target as HTMLElement
      if (e.ctrlKey || e.metaKey || e.altKey || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName) || el.isContentEditable) return
      if (e.key.toLowerCase() === 'c' && (group.size > 1 || p.selected)) {
        e.preventDefault()
        frameChosenCards()
      } else if ((e.key === 'Delete' || e.key === 'Backspace') && frameChosen !== null && group.size < 2) {
        e.preventDefault()
        const i = frameChosen
        p.onEdit((s) => ({ ...s, comments: (s.comments ?? []).filter((_, j) => j !== i) }))
        setFrameChosen(null)
      }
    }
    window.addEventListener('keydown', keys)
    return () => window.removeEventListener('keydown', keys)
  })

  // Delete removes the cards chosen together; Escape lets them go.
  useEffect(() => {
    if (group.size < 2) return
    const keys = (e: globalThis.KeyboardEvent) => {
      const el = e.target as HTMLElement
      if (['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName) || el.isContentEditable) return
      if (e.key === 'Delete' || e.key === 'Backspace') {
        e.preventDefault()
        p.onRemoveMany([...group])
        setGroup(new Set())
      } else if (e.key === 'Escape') setGroup(new Set())
    }
    window.addEventListener('keydown', keys)
    return () => window.removeEventListener('keydown', keys)
  }, [group, p])

  // Ctrl+D duplicates the chosen card, Ctrl+C copies it, Ctrl+V pastes.
  useEffect(() => {
    const keys = (e: globalThis.KeyboardEvent) => {
      const el = e.target as HTMLElement
      if (!(e.ctrlKey || e.metaKey) || e.shiftKey || e.altKey || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName) || el.isContentEditable) return
      const k = e.key.toLowerCase()
      if (k === 'v' && p.canPaste) p.onPaste(null)
      else if (k === 'd' && group.size > 1) p.onDuplicateMany([...group])
      else if (k === 'd' && p.selected) p.onDuplicate(p.selected)
      else if (k === 'c' && p.selected) p.onCopy(p.selected)
      else return
      e.preventDefault()
    }
    window.addEventListener('keydown', keys)
    return () => window.removeEventListener('keydown', keys)
  }, [p, group])

  // The list of shortcuts closes on a press elsewhere, or Escape.
  useEffect(() => {
    if (!keysAt) return
    const down = (e: PointerEvent) => {
      const el = e.target as Element
      if (!el.closest?.('[data-keys]') && !keysButton.current?.contains(el)) setKeysAt(null)
    }
    const esc = (e: globalThis.KeyboardEvent) => e.key === 'Escape' && setKeysAt(null)
    document.addEventListener('pointerdown', down, true)
    window.addEventListener('keydown', esc)
    return () => {
      document.removeEventListener('pointerdown', down, true)
      window.removeEventListener('keydown', esc)
    }
  }, [keysAt])

  // F frames the chosen card (or all), Shift+F fits all, ? lists the shortcuts.
  useEffect(() => {
    const keys = (e: globalThis.KeyboardEvent) => {
      const el = e.target as HTMLElement
      if (e.ctrlKey || e.metaKey || e.altKey || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName) || el.isContentEditable) return
      if (e.key === '?') {
        e.preventDefault()
        const r = keysButton.current?.getBoundingClientRect()
        setKeysAt((k) => (k ? null : r ? { x: r.left, y: r.top, w: r.width, h: r.height } : null))
        return
      }
      if (e.key.toLowerCase() !== 'f') return
      e.preventDefault()
      const n = p.selected && !e.shiftKey ? p.scope.nodes.find((x) => x.id === p.selected) : undefined
      const sh = n && shapes[n.id]
      if (!n || !sh) {
        fit(true)
        return
      }
      const [x, y] = n.at ?? [0, 0]
      setView({ zoom: 1, x: size.w / 2 - (x + sh.width / 2), y: size.h / 2 - (y + sh.height / 2) })
    }
    window.addEventListener('keydown', keys)
    return () => window.removeEventListener('keydown', keys)
  })

  // Ctrl+F finds a card on the canvas by its title.
  useEffect(() => {
    const keys = (e: globalThis.KeyboardEvent) => {
      if (!(e.ctrlKey || e.metaKey) || e.key.toLowerCase() !== 'f') return
      if (!box.current?.offsetParent) return
      e.preventDefault()
      setFind((f) => f ?? { q: '', i: 0 })
    }
    window.addEventListener('keydown', keys)
    return () => window.removeEventListener('keydown', keys)
  }, [])
  /** Brings a card to the middle of the view, at the zoom of reading. */
  const center = (id: string) => {
    const n = p.scope.nodes.find((x) => x.id === id)
    const sh = shapes[id]
    if (!n || !sh) return
    const [x, y] = n.at ?? [0, 0]
    const z = Math.max(view.zoom, OPEN)
    setView({ zoom: z, x: size.w / 2 - (x + sh.width / 2) * z, y: size.h / 2 - (y + sh.height / 2) * z })
  }

  // « / » opens the search in the middle of the view.
  useEffect(() => {
    const slash = (e: globalThis.KeyboardEvent) => {
      const el = e.target as HTMLElement
      if (e.key !== '/' || e.ctrlKey || e.metaKey || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName) || el.isContentEditable) return
      const r = box.current?.getBoundingClientRect()
      if (!r) return
      e.preventDefault()
      openQuick(r.left + r.width / 2 - 160, r.top + r.height / 3)
    }
    window.addEventListener('keydown', slash)
    return () => window.removeEventListener('keydown', slash)
  })

  const clearTimers = () => {
    for (const id of timers.current) window.clearTimeout(id)
    timers.current = []
  }
  useEffect(() => clearTimers, [])

  const later = (ms: number, fn: () => void) => {
    timers.current.push(window.setTimeout(fn, ms))
  }
  // A sheet stays while the pointer goes from the card to it, and while it is on it.
  const leaving = useRef(0)
  const stay = () => window.clearTimeout(leaving.current)
  const hideSoon = () => {
    window.clearTimeout(leaving.current)
    leaving.current = window.setTimeout(() => setTip((t) => (t?.kind === 'sheet' ? null : t)), 220)
  }
  /** A pin's tooltip goes; a sheet stays. */
  const hidePinTip = () => {
    clearTimers()
    setTip((t) => (t?.kind === 'tip' ? null : t))
  }
  const hideTip = () => {
    clearTimers()
    setTip(null)
  }

  const toCanvas = (clientX: number, clientY: number): [number, number] => {
    const r = box.current!.getBoundingClientRect()
    return [(clientX - r.left - view.x) / view.zoom, (clientY - r.top - view.y) / view.zoom]
  }

  const openQuick = (x: number, y: number, lead?: Lead, events?: boolean) => {
    hideTip()
    setMenu(null)
    setQuick({ screen: { x, y }, at: toCanvas(x, y).map((v) => Math.round(v / 8) * 8) as [number, number], lead, events })
  }

  const zoomAt = (zoom: number, cx = size.w / 2, cy = size.h / 2) =>
    setView((v) => {
      const z = clampZoom(zoom)
      return { zoom: z, x: cx - ((cx - v.x) * z) / v.zoom, y: cy - ((cy - v.y) * z) / v.zoom }
    })

  const onWheel = (e: WheelEvent) => {
    // A sheet or a menu is drawn elsewhere (a portal) but its wheel comes here: it scrolls itself.
    if (!box.current?.contains(e.target as Node)) return
    hideTip()
    const r = box.current!.getBoundingClientRect()
    zoomAt(view.zoom * (e.deltaY < 0 ? 1.1 : 1 / 1.1), e.clientX - r.left, e.clientY - r.top)
  }

  const isGround = (e: { target: EventTarget; currentTarget: EventTarget }) =>
    e.target === e.currentTarget || (e.target as Element).hasAttribute?.('data-background')

  const onBackgroundDown = (e: ReactPointerEvent) => {
    if (!isGround(e) || e.button !== 0) return
    hideTip()
    setFrameChosen(null)
    p.onSelect(null)
    p.onPending(null)
    ;(e.currentTarget as Element).setPointerCapture(e.pointerId)
    // Shift (or Ctrl) and a drag draws the rectangle that chooses cards; a plain drag moves the view.
    if (e.shiftKey || e.ctrlKey || e.metaKey) {
      const r = box.current!.getBoundingClientRect()
      const x = e.clientX - r.left
      const y = e.clientY - r.top
      setLasso({ x1: x, y1: y, x2: x, y2: y })
      return
    }
    setGroup(new Set())
    pan.current = { x: e.clientX, y: e.clientY, vx: view.x, vy: view.y }
  }
  const onBackgroundMove = (e: ReactPointerEvent) => {
    const l = lassoRef.current
    if (l) {
      const r = box.current!.getBoundingClientRect()
      setLasso({ ...l, x2: e.clientX - r.left, y2: e.clientY - r.top })
      return
    }
    const s = pan.current
    if (s) setView((v) => ({ ...v, x: s.vx + e.clientX - s.x, y: s.vy + e.clientY - s.y }))
  }
  const onBackgroundUp = () => {
    pan.current = null
    const lasso = lassoRef.current
    if (!lasso) return
    // The cards the rectangle touches, in the canvas's coordinates.
    const [ax, ay] = [(Math.min(lasso.x1, lasso.x2) - view.x) / view.zoom, (Math.min(lasso.y1, lasso.y2) - view.y) / view.zoom]
    const [bx, by] = [(Math.max(lasso.x1, lasso.x2) - view.x) / view.zoom, (Math.max(lasso.y1, lasso.y2) - view.y) / view.zoom]
    const hit = p.scope.nodes.filter((n) => {
      const s = shapes[n.id]
      const [x, y] = n.at ?? [0, 0]
      return s && x < bx && x + s.width > ax && y < by && y + s.height > ay
    })
    setLasso(null)
    setGroup(new Set(hit.map((n) => n.id)))
    if (hit.length === 1) p.onSelect(hit[0].id)
  }

  const startDrag = (e: ReactPointerEvent, n: GraphNode) => {
    if (e.button !== 0) return
    hideTip()
    const [cx, cy] = toCanvas(e.clientX, e.clientY)
    const [x, y] = n.at ?? [0, 0]
    setDrag({ id: n.id, dx: cx - x, dy: cy - y, at: [x, y] })
    ;(e.currentTarget as Element).setPointerCapture(e.pointerId)
  }
  const moveDrag = (e: ReactPointerEvent) => {
    if (!drag) return
    const [cx, cy] = toCanvas(e.clientX, e.clientY)
    let x = Math.round((cx - drag.dx) / 8) * 8
    let y = Math.round((cy - drag.dy) / 8) * 8
    // Near another card's left edge or top, it lines up with it, and a guide shows it.
    const near = 10 / view.zoom
    let gx: number | undefined
    let gy: number | undefined
    for (const o of p.scope.nodes) {
      if (o.id === drag.id || group.has(o.id)) continue
      const [ox, oy] = o.at ?? [0, 0]
      if (gx === undefined && Math.abs(x - ox) < near) {
        x = ox
        gx = ox
      }
      if (gy === undefined && Math.abs(y - oy) < near) {
        y = oy
        gy = oy
      }
    }
    setGuides({ x: gx, y: gy })
    setDrag({ ...drag, at: [x, y] })
  }
  const endDrag = () => {
    if (!drag) return
    const n = p.scope.nodes.find((x) => x.id === drag.id)
    if (n && (n.at?.[0] !== drag.at[0] || n.at?.[1] !== drag.at[1])) {
      if (together(drag.id)) {
        const places: Record<string, [number, number]> = {}
        for (const m of p.scope.nodes) if (group.has(m.id)) places[m.id] = nodeAt(m).at ?? [0, 0]
        p.onMoveMany(places)
      } else p.onMove(drag.id, drag.at)
    }
    setDrag(null)
    setGuides({})
  }

  // ----- Comment frames -----

  /** The cards whose box lies inside a frame: they move with it. */
  const insideOf = (c: GraphComment) => {
    const [x, y] = c.at
    const [w, h] = c.size ?? [320, 200]
    return p.scope.nodes
      .filter((n) => {
        const s = shapes[n.id]
        const [nx, ny] = n.at ?? [0, 0]
        return s && nx >= x && ny >= y && nx + s.width <= x + w && ny + s.height <= y + h
      })
      .map((n) => n.id)
  }
  const frameDown = (e: ReactPointerEvent, i: number, mode: 'move' | 'resize') => {
    if (e.button !== 0 || renaming === i) return
    e.stopPropagation()
    hideTip()
    setFrameChosen(i)
    p.onSelect(null)
    setGroup(new Set())
    ;(e.currentTarget as Element).setPointerCapture(e.pointerId)
    setFrameDrag({ i, mode, x: e.clientX, y: e.clientY, dx: 0, dy: 0, inside: mode === 'move' ? insideOf(comments[i]) : [] })
  }
  const frameMove = (e: ReactPointerEvent) => {
    if (!frameDrag) return
    setFrameDrag({
      ...frameDrag,
      dx: Math.round((e.clientX - frameDrag.x) / view.zoom / 8) * 8,
      dy: Math.round((e.clientY - frameDrag.y) / view.zoom / 8) * 8,
    })
  }
  const frameUp = () => {
    const d = frameDrag
    setFrameDrag(null)
    if (!d || (!d.dx && !d.dy)) return
    p.onEdit((s) => {
      const cs = (s.comments ?? []).map((c, j) => {
        if (j !== d.i) return c
        if (d.mode === 'move') return { ...c, at: [c.at[0] + d.dx, c.at[1] + d.dy] as [number, number] }
        const [w, h] = c.size ?? [320, 200]
        return { ...c, size: [Math.max(160, w + d.dx), Math.max(80, h + d.dy)] as [number, number] }
      })
      const nodes = d.mode === 'move' ? s.nodes.map((n) => (d.inside.includes(n.id) ? { ...n, at: [(n.at?.[0] ?? 0) + d.dx, (n.at?.[1] ?? 0) + d.dy] as [number, number] } : n)) : s.nodes
      return { ...s, nodes, comments: cs }
    })
  }
  const rename = (i: number, text: string) => {
    setRenaming(null)
    const t = text.trim().slice(0, 500)
    if (!t || t === comments[i]?.text) return
    p.onEdit((s) => ({ ...s, comments: (s.comments ?? []).map((c, j) => (j === i ? { ...c, text: t } : c)) }))
  }

  // A card reached with the keyboard comes into view (the box never scrolls by itself).
  const reveal = (n: GraphNode) => {
    const sh = shapes[n.id]
    if (!sh || !size.w) return
    const [x, y] = n.at ?? [0, 0]
    const left = view.x + x * view.zoom
    const top = view.y + y * view.zoom
    if (left >= 0 && top >= 0 && left + sh.width * view.zoom <= size.w && top + sh.height * view.zoom <= size.h) return
    setView((v) => ({ ...v, x: size.w / 2 - (x + sh.width / 2) * v.zoom, y: size.h / 2 - (y + sh.height / 2) * v.zoom }))
  }

  const onCardKey = (e: KeyboardEvent, n: GraphNode) => {
    const [x, y] = n.at ?? [0, 0]
    const step = e.shiftKey ? 96 : 24
    const moves: Record<string, [number, number]> = {
      ArrowLeft: [x - step, y],
      ArrowRight: [x + step, y],
      ArrowUp: [x, y - step],
      ArrowDown: [x, y + step],
    }
    if (moves[e.key]) {
      e.preventDefault()
      p.onMove(n.id, moves[e.key])
    } else if (e.key === 'Delete' || e.key === 'Backspace') {
      e.preventDefault()
      p.onRemove(n.id)
    }
  }

  const linkedInputs = new Set(p.scope.links.map((l) => l.to))
  const titleById = (id: string) => {
    const n = byId[id]
    return n ? titleOf(n, p.cards, p.locale) : id
  }

  const curve = (x1: number, y1: number, x2: number, y2: number) => {
    const c = Math.max(40, Math.abs(x2 - x1) / 2)
    return `M${x1},${y1} C${x1 + c},${y1} ${x2 - c},${y2} ${x2},${y2}`
  }

  /**
   * A link's path: a smooth curve forward; going back (or to its own card), it
   * leaves to the right, runs under both cards and comes in from the left, so it
   * never crosses a card it does not belong to.
   */
  const linkPath = (l: GraphLink) => {
    const a = pinOf(l.from)
    const b = pinOf(l.to)
    const na = byId[a.node]
    const nb = byId[b.node]
    const sa = shapes[a.node]
    const sb = shapes[b.node]
    if (!na || !nb || !sa || !sb) return null
    const [x1, y1] = pinPoint(na.at ?? [0, 0], sa, 'out', a.pin)
    const [x2, y2] = pinPoint(nb.at ?? [0, 0], sb, 'in', b.pin)
    // Through its points: a curve from each to the next.
    const via = viaOf(l)
    if (via.length) {
      const pts: [number, number][] = [[x1, y1], ...via, [x2, y2]]
      return pts
        .slice(1)
        .map((q, i) => curve(pts[i][0], pts[i][1], q[0], q[1]).replace(i ? /^M[^ ]+ / : /^$/, ''))
        .join(' ')
    }
    if (x2 >= x1 + 32) return curve(x1, y1, x2, y2)
    const under = Math.max((na.at?.[1] ?? 0) + sa.height, (nb.at?.[1] ?? 0) + sb.height) + 28
    const r = 28
    return [
      `M${x1},${y1}`,
      `C${x1 + r * 1.6},${y1} ${x1 + r * 1.6},${under} ${x1},${under}`,
      `L${x2},${under}`,
      `C${x2 - r * 1.6},${under} ${x2 - r * 1.6},${y2} ${x2},${y2}`,
    ].join(' ')
  }

  // While a link is being made: which pins and cards can take it.
  /** A link's points, the one being moved where it is. */
  const viaOf = (l: GraphLink): [number, number][] => {
    const i = p.scope.links.indexOf(l)
    const via = l.via ?? []
    return viaDrag && viaDrag.link === i ? via.map((v, k) => (k === viaDrag.k ? viaDrag.at : v)) : via
  }
  /** A point put on a wire where it was double-clicked, between the two points it falls between. */
  const addVia = (i: number, at: [number, number]) => {
    const l = p.scope.links[i]
    const a = pinOf(l.from)
    const b = pinOf(l.to)
    const na = byId[a.node]
    const nb = byId[b.node]
    if (!na || !nb || !shapes[a.node] || !shapes[b.node]) return
    const pts: [number, number][] = [pinPoint(na.at ?? [0, 0], shapes[a.node], 'out', a.pin), ...(l.via ?? []), pinPoint(nb.at ?? [0, 0], shapes[b.node], 'in', b.pin)]
    const d = (u: [number, number], v: [number, number]) => Math.hypot(u[0] - v[0], u[1] - v[1])
    let best = 0
    let cost = Infinity
    for (let k = 0; k + 1 < pts.length; k++) {
      const c = d(pts[k], at) + d(at, pts[k + 1]) - d(pts[k], pts[k + 1])
      if (c < cost) {
        cost = c
        best = k
      }
    }
    const via = [...(l.via ?? [])]
    via.splice(best, 0, [Math.round(at[0]), Math.round(at[1])])
    p.onEdit((sc) => ({ ...sc, links: sc.links.map((x, j) => (j === i ? { ...x, via } : x)) }))
  }
  const setVia = (i: number, via: [number, number][]) =>
    p.onEdit((sc) => ({ ...sc, links: sc.links.map((x, j) => (j === i ? (via.length ? { ...x, via } : { from: x.from, to: x.to }) : x)) }))

  const fitsPin = (n: GraphNode, pin: { exec?: boolean; type: string }) =>
    !!p.pending && p.pending.exec === !!pin.exec && pinOf(p.pending.from).node !== n.id && (!!pin.exec || assignable(p.pending.type, pin.type))
  const pendingType = p.pending ? typeKind(p.pending.type).kind : undefined

  // ----- Wires drawn with the mouse -----

  /** A press on an output: a click picks it (as the keyboard does), a drag draws a wire. */
  const outDown = (e: ReactPointerEvent, ref: string) => {
    if (e.button !== 0) return
    e.stopPropagation()
    hideTip()
    press.current = { x: e.clientX, y: e.clientY, ref, dragging: false }
    ;(e.currentTarget as Element).setPointerCapture(e.pointerId)
  }
  /** A press on a linked input: dragging it lifts the wire, to move it elsewhere. */
  const inDown = (e: ReactPointerEvent, ref: string) => {
    if (e.button !== 0 || !linkedInputs.has(ref)) return
    e.stopPropagation()
    hideTip()
    press.current = { x: e.clientX, y: e.clientY, ref, dragging: false }
    ;(e.currentTarget as Element).setPointerCapture(e.pointerId)
  }
  const pinMove = (e: ReactPointerEvent, start: () => PendingLink | null) => {
    const pr = press.current
    if (!pr) return
    if (!pr.dragging) {
      if (Math.hypot(e.clientX - pr.x, e.clientY - pr.y) < DRAG) return
      const pending = start()
      if (!pending) {
        press.current = null
        return
      }
      pr.dragging = true
      p.onPending(pending)
      setWire({ ...pending, to: toCanvas(e.clientX, e.clientY) })
      return
    }
    setWire((w) => (w ? { ...w, to: toCanvas(e.clientX, e.clientY) } : w))
  }
  const pinUp = (e: ReactPointerEvent, click: () => void) => {
    const pr = press.current
    press.current = null
    if (!pr) return
    if (!pr.dragging) {
      click()
      return
    }
    const w = wire
    setWire(null)
    if (!w || !p.pending) return
    const under = document.elementFromPoint(e.clientX, e.clientY)
    // On a lit pin: linked there.
    const pin = under?.closest<HTMLElement>('[data-pin-in][data-fits]')
    if (pin?.dataset.ref) {
      p.onConnect(p.pending.from, pin.dataset.ref, p.pending.exec)
      return
    }
    // On a card: its first input that takes the wire.
    const cardEl = under?.closest<HTMLElement>('[data-card-id]')
    if (cardEl?.dataset.cardId) {
      const n = byId[cardEl.dataset.cardId]
      const first = n && shapes[n.id]?.ins.find((r) => fitsPin(n, r))
      if (first) {
        p.onConnect(p.pending.from, `${n.id}.${first.name}`, p.pending.exec)
        return
      }
      // Refused: said, with the input aimed at (or the card's only one).
      const over = under?.closest<HTMLElement>('[data-pin-in]')?.dataset.ref
      const ins = (n && n.id !== pinOf(p.pending.from).node && shapes[n.id]?.ins.filter((r) => !r.exec)) || []
      const aimed = ins.find((r) => `${n.id}.${r.name}` === over) ?? (ins.length === 1 ? ins[0] : undefined)
      if (aimed && !p.pending.exec) p.onRefused?.(aimed.name, aimed.type, p.pending.type)
    }
    // In the void: the cards that take it.
    if (under && box.current?.contains(under) && (under === box.current || (under as Element).hasAttribute('data-background'))) {
      openQuick(e.clientX, e.clientY, { ref: p.pending.from, type: p.pending.type, exec: p.pending.exec, dir: 'out' })
    }
    p.onPending(null)
  }

  // ----- Tooltips and sheets -----

  const anchorOf = (el: Element): Anchor => {
    const r = el.getBoundingClientRect()
    return { x: r.left, y: r.top, w: r.width, h: r.height }
  }

  const pinTip = (el: Element, n: GraphNode, pin: { name: string; type: string; exec?: boolean; optional?: boolean }, side: 'in' | 'out') => {
    // An open sheet stays: the pins lie on the way from a card to its sheet.
    if (press.current || drag || menu || quick || tip?.kind === 'sheet') return
    const anchor = anchorOf(el)
    const ref = `${n.id}.${pin.name}`
    const linkIn = side === 'in' ? p.scope.links.find((l) => l.to === ref) : undefined
    const literal = side === 'in' && n.values && pin.name in n.values ? short(n.values[pin.name]) : null
    const { kind } = pin.exec ? { kind: 'exec' } : typeKind(pin.type)
    clearTimers()
    later(TIP_DELAY, () =>
      setTip({
        anchor,
        side: 'above',
        kind: 'tip',
        content: (
          <div className={styles.tipBody}>
            <span className={styles.tipHead}>
              <span className={styles.tipDot} data-type={kind} aria-hidden="true" />
              <strong>{pin.exec ? tw.sheet.runs : pinLabel(pin.name, false, pin.type)}</strong>
              {!pin.exec && <span className={styles.tipType} data-type={kind}>{typeLabel(pin.type)}</span>}
            </span>
            <span className={styles.tipLine}>
              {pin.exec
                ? side === 'in'
                  ? tw.tip.execIn
                  : tw.tip.execOut
                : linkIn
                  ? tw.tip.from(titleById(pinOf(linkIn.from).node))
                  : literal !== null
                    ? tw.tip.value(literal)
                    : side === 'out'
                      ? tw.tip.output
                      : pin.optional
                        ? tw.tip.optional
                        : tw.tip.input}
            </span>
            {linkIn && <span className={styles.tipHint}>{tw.tip.linked}</span>}
          </div>
        ),
      }),
    )
  }

  const cardTip = (el: Element, n: GraphNode) => {
    if (press.current || drag || menu || quick || pinned) return
    const card = p.cards[n.card]
    if (!card) return
    clearTimers()
    const title = titleById(n.id)
    const doc = p.docs?.[n.card]
    const err = p.infos[n.id]?.error
    const why = err ? (p.explainError?.(err) ?? { text: err.message }) : null
    later(TIP_DELAY + 200, () =>
      setTip({
        anchor: anchorOf(el),
        side: 'above',
        kind: 'tip',
        content: (
          <div className={styles.tipBody}>
            <strong>{title}</strong>
            {why ? (
              <>
                <span className={styles.tipError}>{why.text}</span>
                {why.fix && <span className={styles.tipLine}>{why.fix}</span>}
              </>
            ) : (
              doc?.what && <span className={styles.tipLine}>{doc.what}</span>
            )}
            <span className={styles.tipHint}>{tw.tip.more}</span>
          </div>
        ),
      }),
    )
    later(SHEET_DELAY, () => {
      const cardEl = el.closest('[data-card-id]') ?? el
      setTip({ anchor: anchorOf(cardEl), side: 'right', kind: 'sheet', content: <CardSheet card={card} info={p.infos[n.id]} doc={doc} locale={p.locale} /> })
    })
  }

  // ----- Context menus -----

  const cardMenu = (x: number, y: number, n: GraphNode) => {
    hideTip()
    p.onSelect(n.id)
    const links = p.scope.links.filter((l) => pinOf(l.from).node === n.id || pinOf(l.to).node === n.id).length
    const stopped = p.stops.has(n.id)
    setMenu({
      screen: { x, y },
      label: titleById(n.id),
      items: [
        {
          label: tw.menu.doc,
          icon: BookOpen,
          onSelect: () => {
            const el = box.current?.querySelector(`[data-card-id="${CSS.escape(n.id)}"]`)
            if (el) setPinned({ anchor: anchorOf(el), id: n.id })
          },
        },
        'separator',
        { label: tw.menu.duplicate, icon: CopyPlus, keys: 'Ctrl+D', onSelect: () => p.onDuplicate(n.id) },
        { label: tw.menu.frame, icon: Frame, keys: 'C', onSelect: () => frameChosenCards() },
        ...(p.onExtract
          ? [
              {
                label: tw.menu.toFunction(together(n.id) ? group.size : 1),
                icon: Workflow,
                onSelect: () => {
                  p.onExtract!(together(n.id) ? [...group] : [n.id])
                  setGroup(new Set())
                },
              },
            ]
          : []),
        { label: tw.menu.copy, icon: Copy, keys: 'Ctrl+C', onSelect: () => p.onCopy(n.id) },
        { label: tw.menu.unlinkAll(links), icon: Unlink, disabled: !links, onSelect: () => p.onDetach(n.id) },
        { label: stopped ? tw.menu.unstop : tw.menu.stop, icon: OctagonPause, onSelect: () => p.onToggleStop(n.id) },
        { label: tw.menu.comment, icon: MessageSquareText, onSelect: () => p.onComment(n.id) },
        'separator',
        { label: tw.menu.remove, icon: Trash2, keys: 'Suppr', danger: true, onSelect: () => p.onRemove(n.id) },
      ],
    })
  }

  const pinMenu = (x: number, y: number, n: GraphNode, pin: { name: string; type: string; exec?: boolean }, side: 'in' | 'out') => {
    hideTip()
    const ref = `${n.id}.${pin.name}`
    const mine = p.scope.links.filter((l) => (side === 'in' ? l.to === ref : l.from === ref))
    setMenu({
      screen: { x, y },
      label: pinLabel(pin.name, pin.exec, pin.type),
      items: [
        { label: tw.menu.addLinked, icon: SquarePlus, onSelect: () => openQuick(x, y, { ref, type: pin.exec ? 'exec' : pin.type, exec: !!pin.exec, dir: side === 'out' ? 'out' : 'in' }) },
        {
          label: tw.menu.unlinkAll(mine.length),
          icon: Unlink,
          disabled: !mine.length,
          onSelect: () => {
            for (const l of mine) p.onUnlink(l.to)
          },
        },
      ],
    })
  }

  const onGroundMenu = (e: ReactMouseEvent) => {
    if (!isGround(e)) return
    e.preventDefault()
    openQuick(e.clientX, e.clientY)
  }

  // ----- Drawing -----

  // Something under the pointer lights its own neighbours; the chosen card's run waits.
  const lighting0 = () => hoverLink !== null || !!hover

  // The neighbours of the card under the pointer, whose links stand out.
  const near = new Set<string>()
  if (hover) {
    near.add(hover)
    for (const l of p.scope.links) {
      const a = pinOf(l.from).node
      const b = pinOf(l.to).node
      if (a === hover) near.add(b)
      if (b === hover) near.add(a)
    }
  }

  if (hoverLink !== null && p.scope.links[hoverLink]) {
    near.clear()
    near.add(pinOf(p.scope.links[hoverLink].from).node)
    near.add(pinOf(p.scope.links[hoverLink].to).node)
  }
  // The run the chosen card belongs to: what leads to it and what follows, with the values they read.
  const run = new Set<string>()
  if (p.selected && !lighting0()) {
    const next = (id: string, back: boolean) =>
      p.scope.links.filter((l) => pinOf(l.to).pin === 'exec' && pinOf(back ? l.to : l.from).node === id).map((l) => pinOf(back ? l.from : l.to).node)
    for (const back of [false, true]) {
      const queue: string[] = [p.selected]
      while (queue.length) {
        const id: string = queue.shift()!
        if (run.has(id) && id !== p.selected) continue
        run.add(id)
        queue.push(...next(id, back).filter((x) => !run.has(x)))
      }
    }
    // The values read along the run, one step back.
    for (const l of p.scope.links) if (pinOf(l.to).pin !== 'exec' && run.has(pinOf(l.to).node)) run.add(pinOf(l.from).node)
    if (run.size < 2) run.clear()
  }
  const fold = (x: string) => x.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase()
  const matches = find?.q.trim() ? p.scope.nodes.filter((n) => fold(titleOf(n, p.cards, p.locale)).includes(fold(find.q.trim()))).map((n) => n.id) : []
  const hotPins = new Set(hoverLink !== null && p.scope.links[hoverLink] ? [p.scope.links[hoverLink].from, p.scope.links[hoverLink].to] : [])
  const lighting = (hoverLink !== null && !!p.scope.links[hoverLink]) || (!!hover && near.size > 1)
  // The wires that stand out, drawn again above the cards while they do.
  const onTop = hoverLink !== null ? [hoverLink] : hover && near.size > 1 ? p.scope.links.flatMap((l, i) => (pinOf(l.from).node === hover || pinOf(l.to).node === hover ? [i] : [])) : []

  const b = bounds(p.scope.nodes, shapes, p.scope.comments)
  const wireFrom = wire ? (() => {
    const a = pinOf(wire.from)
    const n = byId[a.node]
    const s = shapes[a.node]
    return n && s ? pinPoint(n.at ?? [0, 0], s, 'out', a.pin) : null
  })() : null
  const hint = p.pending
    ? tw.hint.linking
    : group.size > 1
      ? tw.hint.group(group.size)
      : frameChosen !== null
        ? tw.hint.comment
      : !p.scope.nodes.length
        ? tw.hint.empty
        : p.selected
          ? tw.hint.selected
          : tw.hint.idle

  return (
    <div
      ref={box}
      className={styles.canvas}
      onPointerDown={onBackgroundDown}
      onPointerMove={onBackgroundMove}
      onPointerUp={onBackgroundUp}
      onDoubleClick={(e) => isGround(e) && openQuick(e.clientX, e.clientY)}
      onContextMenu={onGroundMenu}
      onWheel={onWheel}
      onDragOver={(e) => {
        if (e.dataTransfer.types.includes('application/x-protoflix-card')) {
          e.preventDefault()
          e.dataTransfer.dropEffect = 'copy'
        }
      }}
      onDrop={(e) => {
        const kind = e.dataTransfer.getData('application/x-protoflix-card')
        const card = p.catalogue.find((c) => c.kind === kind)
        if (!card) return
        e.preventDefault()
        const [x, y] = toCanvas(e.clientX, e.clientY)
        p.onAdd(card, [Math.round((x - 40) / 8) * 8, Math.round((y - 16) / 8) * 8])
      }}
      data-linking={p.pending ? true : undefined}
      data-pending-type={pendingType}
      data-far={far || undefined}
      data-farther={view.zoom < FARTHER || undefined}
      role="application"
      aria-label={ts.canvas.label}
      aria-roledescription={ts.canvas.role}
      /* i18n-ignore: CSS values */
      style={{
        backgroundSize: `${GRID * view.zoom}px ${GRID * view.zoom}px`,
        backgroundPosition: `${view.x}px ${view.y}px`,
        ['--z' as string]: view.zoom,
      }}
    >
      {/* i18n-ignore: a CSS transform */}
      <div className={styles.plane} style={{ transform: `translate(${view.x}px, ${view.y}px) scale(${view.zoom})` }} data-background data-gliding={gliding || undefined}>
        {comments.map((c, i) => {
          const moving = frameDrag?.i === i ? frameDrag : null
          const [x, y] = c.at
          const [w, h] = c.size ?? [320, 200]
          const at = moving?.mode === 'move' ? [x + moving.dx, y + moving.dy] : [x, y]
          const size = moving?.mode === 'resize' ? [Math.max(160, w + moving.dx), Math.max(80, h + moving.dy)] : [w, h]
          return (
            <div
              key={i}
              className={styles.frame}
              /* i18n-ignore: CSS values */
              style={{ left: at[0], top: at[1], width: size[0], height: size[1] }}
              data-chosen={frameChosen === i || undefined}
            >
              <div
                className={styles.frameHead}
                onPointerDown={(e) => frameDown(e, i, 'move')}
                onPointerMove={frameMove}
                onPointerUp={frameUp}
                onDoubleClick={() => setRenaming(i)}
                onContextMenu={(e) => {
                  e.preventDefault()
                  e.stopPropagation()
                  setFrameChosen(i)
                  setMenu({
                    screen: { x: e.clientX, y: e.clientY },
                    label: c.text,
                    items: [{ label: tw.menu.removeComment, icon: Trash2, danger: true, keys: 'Suppr', onSelect: () => p.onEdit((s) => ({ ...s, comments: (s.comments ?? []).filter((_, j) => j !== i) })) }],
                  })
                }}
              >
                {renaming === i ? (
                  <input
                    className={styles.frameInput}
                    defaultValue={c.text}
                    aria-label={tw.hint.commentLabel}
                    autoFocus
                    onFocus={(e) => e.currentTarget.select()}
                    onPointerDown={(e) => e.stopPropagation()}
                    onBlur={(e) => rename(i, e.currentTarget.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') rename(i, e.currentTarget.value)
                      if (e.key === 'Escape') setRenaming(null)
                    }}
                  />
                ) : (
                  <span>{c.text}</span>
                )}
              </div>
              <div
                className={styles.frameResize}
                role="separator"
                aria-label={tw.hint.resizeComment}
                onPointerDown={(e) => frameDown(e, i, 'resize')}
                onPointerMove={frameMove}
                onPointerUp={frameUp}
              />
            </div>
          )
        })}
        {guides.x !== undefined && <div className={styles.guide} data-axis="x" style={{ left: guides.x }} aria-hidden="true" />}
        {guides.y !== undefined && <div className={styles.guide} data-axis="y" style={{ top: guides.y }} aria-hidden="true" />}
        <svg className={styles.links} aria-hidden="true">
          {p.scope.links.map((l, i) => {
            const d = linkPath(l)
            if (!d) return null
            const from = pinOf(l.from)
            const to = pinOf(l.to)
            const row = shapes[from.node]?.outs.find((r) => r.name === from.pin)
            const kind = row?.exec ? 'exec' : typeKind(row?.type ?? 'any').kind
            const lit =
              hoverLink !== null ? (i === hoverLink ? 'on' : 'off') : hover && near.size > 1 ? (from.node === hover || to.node === hover ? 'on' : 'off') : undefined
            const flow = p.current && (to.node === p.current || from.node === p.current)
            return (
              <path
                key={`${l.from}>${l.to}`}
                d={d}
                className={styles.link}
                data-type={kind}
                data-lit={lit ?? (run.size && !(run.has(from.node) && run.has(to.node)) ? 'off' : undefined)}
                data-flow={flow || undefined}
                /* i18n-ignore: CSS values */
                style={{ ['--i' as string]: Math.min(i, 30) }}
              />
            )
          })}
          {/* What a double-click finds: a wide stroke along each wire, to put a point on it. */}
          {!far &&
            p.scope.links.map((l, i) => {
              const d = linkPath(l)
              if (!d) return null
              return (
                <path
                  key={`hit-${l.from}>${l.to}`}
                  d={d}
                  className={styles.linkHit}
                  onPointerEnter={() => setHoverLink(i)}
                  onPointerLeave={() => setHoverLink((h) => (h === i ? null : h))}
                  onDoubleClick={(e) => {
                    e.stopPropagation()
                    addVia(i, toCanvas(e.clientX, e.clientY))
                  }}
                >
                  <title>{`${titleById(pinOf(l.from).node)} → ${titleById(pinOf(l.to).node)}
${tw.hint.via}`}</title>
                </path>
              )
            })}
          {wire && wireFrom && <path className={styles.wire} data-type={wire.exec ? 'exec' : typeKind(wire.type).kind} d={curve(wireFrom[0], wireFrom[1], wire.to[0], wire.to[1])} />}
          {wire && <circle className={styles.wireEnd} data-type={wire.exec ? 'exec' : typeKind(wire.type).kind} cx={wire.to[0]} cy={wire.to[1]} r={5} />}
        </svg>
        {!far &&
          p.scope.links.map((l, i) =>
            viaOf(l).map(([vx, vy], k) => (
              <div
                key={`via-${i}-${k}`}
                className={styles.via}
                /* i18n-ignore: CSS values */
                style={{ left: vx, top: vy }}
                title={tw.hint.viaPoint}
                onPointerDown={(e) => {
                  if (e.button !== 0) return
                  e.stopPropagation()
                  e.currentTarget.setPointerCapture(e.pointerId)
                  setViaDrag({ link: i, k, at: [vx, vy] })
                }}
                onPointerMove={(e) => {
                  if (!viaDrag || viaDrag.link !== i || viaDrag.k !== k) return
                  const [x, y] = toCanvas(e.clientX, e.clientY)
                  setViaDrag({ link: i, k, at: [Math.round(x / 8) * 8, Math.round(y / 8) * 8] })
                }}
                onPointerUp={() => {
                  if (!viaDrag) return
                  const via = [...(l.via ?? [])]
                  via[k] = viaDrag.at
                  setViaDrag(null)
                  setVia(i, via)
                }}
                onDoubleClick={(e) => {
                  e.stopPropagation()
                  setVia(
                    i,
                    (l.via ?? []).filter((_, j) => j !== k),
                  )
                }}
              />
            )),
          )}
        {p.scope.nodes.map((raw, i) => {
          const n = nodeAt(raw)
          const info = p.infos[n.id]
          const s = shapes[n.id]
          const card = p.cards[n.card]
          if (!info || !s) return null
          const [x, y] = n.at ?? [0, 0]
          const title = titleOf(n, p.cards, p.locale)
          const family = familyOf(card)
          const Icon = familyIcon[family]
          const takes = !!p.pending && s.ins.some((pin) => fitsPin(n, pin))
          const isSource = !!p.pending && pinOf(p.pending.from).node === n.id
          return (
            <div
              key={n.id}
              className={styles.card}
              /* i18n-ignore: CSS values */
              style={{ left: x, top: y, width: s.width, height: s.height, ['--hue' as string]: hueOf(family), ['--i' as string]: Math.min(i, 12) }}
              data-card-id={n.id}
              data-role={s.role}
              data-selected={p.selected === n.id || undefined}
              data-current={p.current === n.id || undefined}
              data-error={info.error ? true : undefined}
              data-takes={takes || undefined}
              data-dragging={drag?.id === n.id || (drag && together(drag.id) && group.has(n.id)) || undefined}
              data-grouped={together(n.id) || undefined}
              data-dim={(p.pending && !takes && !isSource) || (lighting && !near.has(n.id) && !p.pending) || undefined}
              data-faint={(!lighting && run.size > 0 && !run.has(n.id)) || (matches.length > 0 && !matches.includes(n.id)) || undefined}
              data-match={matches.includes(n.id) || undefined}
              onPointerEnter={() => setHover(n.id)}
              onPointerLeave={() => {
                setHover((h) => (h === n.id ? null : h))
                clearTimers()
                setTip((t) => (t?.kind === 'sheet' ? t : null))
                hideSoon()
              }}
              onContextMenu={(e) => {
                if ((e.target as Element).closest('[data-pin]')) return
                e.preventDefault()
                e.stopPropagation()
                cardMenu(e.clientX, e.clientY, n)
              }}
            >
              {p.stops.has(n.id) && <span className={styles.stop} aria-hidden="true" />}
              {n.comment && (
                <p className={styles.note} onDoubleClick={() => p.onComment(n.id)}>
                  <MessageSquareText size={12} aria-hidden="true" />
                  <span>{n.comment}</span>
                </p>
              )}
              <button
                type="button"
                className={styles.header}
                /* i18n-ignore: CSS values */
                style={{ height: far ? '100%' : s.header }}
                onPointerDown={(e) => startDrag(e, n)}
                onPointerMove={moveDrag}
                onPointerUp={endDrag}
                onPointerEnter={(e) => cardTip(e.currentTarget, n)}
                onClick={(e) => {
                  // Shift and a click adds the card to those chosen together, or takes it out.
                  if (e.shiftKey) {
                    const next = new Set(group.size ? group : p.selected ? [p.selected] : [])
                    if (next.has(n.id)) next.delete(n.id)
                    else next.add(n.id)
                    setGroup(next)
                    return
                  }
                  setGroup(new Set())
                  p.onSelect(n.id)
                }}
                onKeyDown={(e) => {
                  if (e.key === 'ContextMenu' || (e.key === 'F10' && e.shiftKey)) {
                    e.preventDefault()
                    const r = e.currentTarget.getBoundingClientRect()
                    cardMenu(r.left + 16, r.bottom, n)
                    return
                  }
                  onCardKey(e, n)
                }}
                onFocus={(e) => e.currentTarget.matches(':focus-visible') && reveal(n)}
                aria-pressed={p.selected === n.id}
                aria-description={info.error ? ts.canvas.error(p.explainError?.(info.error).text ?? info.error.message) : p.docs?.[n.card]?.what}
                data-card={n.id}
              >
                <span className={styles.icon} aria-hidden="true">
                  <Icon size={s.role === 'pure' ? 13 : 15} strokeWidth={2} />
                </span>
                <span className={styles.title}>{title}</span>
                {family === 'network' && (
                  <span className={styles.badge} aria-label={ts.canvas.network} role="img">
                    <Globe size={12} aria-hidden="true" />
                  </span>
                )}
                {info.error && <span className={styles.alert} aria-hidden="true" />}
              </button>
              <div className={styles.pins}>
                <div className={styles.col}>
                  {s.ins.map((pin) => {
                    const ref = `${n.id}.${pin.name}`
                    const linked = linkedInputs.has(ref)
                    const fits = fitsPin(n, pin)
                    const value = p.values[ref]
                    const literal = n.values && pin.name in n.values
                    const { kind, list } = pin.exec ? { kind: 'exec', list: false } : typeKind(pin.type)
                    const name = pinLabel(pin.name, pin.exec, pin.type)
                    const lift = (): PendingLink | null => {
                      const l = p.scope.links.find((x) => x.to === ref)
                      if (!l) return null
                      const src = pinOf(l.from)
                      const row = shapes[src.node]?.outs.find((r) => r.name === src.pin)
                      p.onUnlink(ref)
                      return { from: l.from, type: row?.exec ? 'exec' : (row?.type ?? pin.type), exec: !!row?.exec }
                    }
                    return (
                      <div key={pin.name} className={styles.row}>
                        <button
                          type="button"
                          className={styles.pin}
                          data-pin
                          data-hot={hotPins.has(ref) || undefined}
                          data-pin-in
                          data-ref={ref}
                          data-type={kind}
                          data-list={list || undefined}
                          data-optional={pin.optional || undefined}
                          data-linked={linked || undefined}
                          data-fits={fits || undefined}
                          disabled={!!p.pending && !fits && !wire}
                          aria-label={pin.exec ? ts.canvas.execIn(title) : ts.canvas.input(name, typeLabel(pin.type), title)}
                          onPointerDown={(e) => inDown(e, ref)}
                          onPointerMove={(e) => pinMove(e, lift)}
                          onPointerUp={(e) => pinUp(e, () => {})}
                          onPointerEnter={(e) => pinTip(e.currentTarget, n, pin, 'in')}
                          onPointerLeave={hidePinTip}
                          onContextMenu={(e) => {
                            e.preventDefault()
                            e.stopPropagation()
                            pinMenu(e.clientX, e.clientY, n, pin, 'in')
                          }}
                          onClick={() => {
                            if (p.pending) {
                              if (fits) p.onConnect(p.pending.from, ref, pin.exec ?? false)
                              else if (!pin.exec && !p.pending.exec) p.onRefused?.(pin.name, pin.type, p.pending.type)
                            } else if (linked) p.onUnlink(ref)
                            else p.onSelect(n.id)
                          }}
                        >
                          {kind === 'secret' && <Lock size={8} strokeWidth={3} aria-hidden="true" />}
                        </button>
                        <span className={styles.name} data-optional={pin.optional || undefined}>
                          {pin.exec ? '' : name}
                          {literal && !linked && <span className={styles.literal}>{short(n.values![pin.name])}</span>}
                        </span>
                        {value !== undefined && <span className={styles.value}>{value}</span>}
                      </div>
                    )
                  })}
                </div>
                <div className={styles.col} data-side="out">
                  {s.outs.map((pin) => {
                    const ref = `${n.id}.${pin.name}`
                    const active = p.pending?.from === ref
                    const { kind, list } = pin.exec ? { kind: 'exec', list: false } : typeKind(pin.type)
                    const name = pinLabel(pin.name, pin.exec, pin.type, n.card)
                    const pick = () => p.onPending(active ? null : { from: ref, type: pin.type, exec: !!pin.exec })
                    return (
                      <div key={pin.name} className={styles.row} data-side="out">
                        <span className={styles.name} data-exec={pin.exec || undefined}>
                          {pin.exec && pin.name === 'then' ? '' : name}
                        </span>
                        <button
                          type="button"
                          className={styles.pin}
                          data-pin
                          data-hot={hotPins.has(ref) || undefined}
                          data-type={kind}
                          data-list={list || undefined}
                          data-active={active || undefined}
                          data-linked={p.scope.links.some((l) => l.from === ref) || undefined}
                          disabled={!!p.pending && !active && !wire}
                          aria-label={pin.exec ? ts.canvas.execOut(name, title) : ts.canvas.output(name, typeLabel(pin.type), title)}
                          aria-pressed={active}
                          onPointerDown={(e) => outDown(e, ref)}
                          onPointerMove={(e) => pinMove(e, () => ({ from: ref, type: pin.exec ? 'exec' : pin.type, exec: !!pin.exec }))}
                          onPointerUp={(e) => pinUp(e, pick)}
                          onPointerEnter={(e) => pinTip(e.currentTarget, n, pin, 'out')}
                          onPointerLeave={hidePinTip}
                          onContextMenu={(e) => {
                            e.preventDefault()
                            e.stopPropagation()
                            pinMenu(e.clientX, e.clientY, n, pin, 'out')
                          }}
                          onClick={(e) => {
                            // The mouse is handled on release; the keyboard clicks.
                            if (e.detail === 0) pick()
                          }}
                        >
                          {kind === 'secret' && <Lock size={8} strokeWidth={3} aria-hidden="true" />}
                        </button>
                      </div>
                    )
                  })}
                </div>
              </div>
            </div>
          )
        })}
        {!!onTop.length && (
          <svg className={styles.linksTop} aria-hidden="true">
            {onTop.map((i) => {
              const l = p.scope.links[i]
              const d = l && linkPath(l)
              if (!d) return null
              const from = pinOf(l.from)
              const row = shapes[from.node]?.outs.find((r) => r.name === from.pin)
              return <path key={`top-${i}`} d={d} className={styles.link} data-type={row?.exec ? 'exec' : typeKind(row?.type ?? 'any').kind} data-lit="on" data-top />
            })}
          </svg>
        )}
      </div>

      {find && (
        <div className={styles.find} role="search" onPointerDown={(e) => e.stopPropagation()}>
          <input
            autoFocus
            value={find.q}
            placeholder={tw.find.placeholder}
            aria-label={tw.find.label}
            onChange={(e) => setFind({ q: e.target.value, i: 0 })}
            onKeyDown={(e) => {
              if (e.key === 'Escape') {
                setFind(null)
                return
              }
              if (e.key !== 'Enter' || !matches.length) return
              e.preventDefault()
              const i = (find.i + (e.shiftKey ? matches.length - 1 : 1)) % matches.length
              setFind({ ...find, i })
              center(matches[i])
              p.onSelect(matches[i])
            }}
          />
          <span className={styles.findCount} aria-live="polite">
            {find.q.trim() ? tw.find.count(matches.length) : tw.find.hint}
          </span>
          <button type="button" onClick={() => setFind(null)} aria-label={tw.find.close} title={tw.find.close}>
            <X size={14} aria-hidden="true" />
          </button>
        </div>
      )}

      {lasso && (
        <div
          className={styles.lasso}
          /* i18n-ignore: CSS values */
          style={{ left: Math.min(lasso.x1, lasso.x2), top: Math.min(lasso.y1, lasso.y2), width: Math.abs(lasso.x2 - lasso.x1), height: Math.abs(lasso.y2 - lasso.y1) }}
          aria-hidden="true"
        />
      )}

      {!p.scope.nodes.length && (
        <div className={styles.empty}>
          <span className={styles.emptyIcon} aria-hidden="true">
            <Zap size={22} />
          </span>
          <h3>{tw.empty.title}</h3>
          <p>{tw.empty.text}</p>
          <button
            type="button"
            className={styles.emptyButton}
            onClick={(e) => {
              const r = e.currentTarget.getBoundingClientRect()
              openQuick(r.left, r.bottom + 8, undefined, true)
            }}
          >
            {tw.empty.button}
          </button>
        </div>
      )}

      {/* Said when it helps: an empty canvas, a link being made, cards chosen together, a frame. The rest is under « ? ». */}
      {hint !== tw.hint.idle && hint !== tw.hint.selected && (
        <p className={styles.hint} aria-live="polite">
          {hint}
        </p>
      )}

      {b && size.w > 0 && mapOpen && (
        <MiniMap
          nodes={p.scope.nodes}
          comments={comments}
          shapes={shapes}
          cards={p.cards}
          titleOf={(n) => titleOf(n, p.cards, p.locale)}
          view={view}
          size={size}
          onGo={(cx, cy) => setView((v) => ({ ...v, x: size.w / 2 - cx * v.zoom, y: size.h / 2 - cy * v.zoom }))}
        />
      )}

      <div className={styles.zoom} role="toolbar" aria-label={ts.canvas.zoomBar}>
        <button type="button" onClick={() => zoomAt(view.zoom / 1.2)} aria-label={ts.canvas.zoomOut} title={ts.canvas.zoomOut}>
          <Minus size={14} aria-hidden="true" />
        </button>
        <button type="button" className={styles.level} onClick={() => zoomAt(1)} aria-label={ts.canvas.zoomLevel(Math.round(view.zoom * 100))} title={ts.canvas.reset}>
          {Math.round(view.zoom * 100)} %
        </button>
        <button type="button" onClick={() => zoomAt(view.zoom * 1.2)} aria-label={ts.canvas.zoomIn} title={ts.canvas.zoomIn}>
          <Plus size={14} aria-hidden="true" />
        </button>
        <span className={styles.zoomSep} aria-hidden="true" />
        <button type="button" onClick={() => fit(true)} aria-label={ts.canvas.fit} title={ts.canvas.fit} disabled={!b}>
          <Maximize size={14} aria-hidden="true" />
        </button>
        <button type="button" onClick={() => setMapOpen(!mapOpen)} aria-label={ts.canvas.mapToggle} title={ts.canvas.mapToggle} aria-pressed={mapOpen} disabled={!b}>
          <MapIcon size={14} aria-hidden="true" />
        </button>
        <button
          ref={keysButton}
          type="button"
          aria-label={tw.keys.open}
          title={tw.keys.open}
          aria-expanded={!!keysAt}
          onClick={(e) => {
            const r = e.currentTarget.getBoundingClientRect()
            setKeysAt(keysAt ? null : { x: r.left, y: r.top, w: r.width, h: r.height })
          }}
        >
          <Keyboard size={14} aria-hidden="true" />
        </button>
      </div>
      {keysAt && (
        <Floating anchor={keysAt} side="above" kind="sheet" gap={10} interactive>
          <div className={styles.keys} role="dialog" aria-label={tw.keys.title} data-keys>
            <h3>{tw.keys.title}</h3>
            <dl>
              {tw.keys.list.map(([k, what]) => (
                <div key={k}>
                  <dt>{what}</dt>
                  <dd>
                    <kbd>{k}</kbd>
                  </dd>
                </div>
              ))}
            </dl>
          </div>
        </Floating>
      )}

      {tip && !menu && !quick && (
        <Floating
          anchor={tip.anchor}
          side={tip.side}
          kind={tip.kind}
          gap={tip.kind === 'sheet' ? 14 : 8}
          interactive={tip.kind === 'sheet'}
          onPointerEnter={stay}
          onPointerLeave={() => tip.kind === 'sheet' && setTip(null)}
        >
          {tip.content}
        </Floating>
      )}
      {pinned && p.cards[byId[pinned.id]?.card ?? ''] && (
        <Floating anchor={pinned.anchor} side="right" kind="sheet" gap={14} interactive>
          <div data-pinned-sheet>
            <CardSheet card={p.cards[byId[pinned.id].card]} info={p.infos[pinned.id]} doc={p.docs?.[byId[pinned.id].card]} locale={p.locale} />
          </div>
        </Floating>
      )}
      {menu && <ContextMenu at={menu.screen} items={menu.items} label={menu.label} onClose={() => setMenu(null)} />}
      {quick && (
        <QuickAdd
          at={quick.screen}
          cards={quick.events ? p.catalogue.filter((c) => c.event) : p.catalogue}
          locale={p.locale}
          inFunction={p.inFunction}
          from={quick.lead ? ({ type: quick.lead.type, exec: quick.lead.exec, dir: quick.lead.dir } satisfies From) : null}
          docs={p.docs}
          onClose={() => setQuick(null)}
          onPick={(card) => {
            const q = quick
            setQuick(null)
            p.onAdd(card, q.at, q.lead)
          }}
        />
      )}
    </div>
  )
}

const MAP_W = 176
const MAP_H = 112

/** The whole graph in small, with the part in view; a press takes the view there. */
function MiniMap({
  nodes,
  comments,
  shapes,
  cards,
  titleOf,
  view,
  size,
  onGo,
}: {
  nodes: GraphNode[]
  comments: GraphComment[]
  shapes: Record<string, Shape>
  cards: Record<string, Card>
  titleOf: (n: GraphNode) => string
  view: { x: number; y: number; zoom: number }
  size: { w: number; h: number }
  onGo: (x: number, y: number) => void
}) {
  const ts = t.server.studio
  const dragging = useRef(false)
  const b = bounds(nodes, shapes, comments)!
  // The map holds the cards and the part in view, with a margin.
  const vx = -view.x / view.zoom
  const vy = -view.y / view.zoom
  const vw = size.w / view.zoom
  const vh = size.h / view.zoom
  const x1 = Math.min(b.x, vx) - 40
  const y1 = Math.min(b.y, vy) - 40
  const x2 = Math.max(b.x + b.w, vx + vw) + 40
  const y2 = Math.max(b.y + b.h, vy + vh) + 40
  const k = Math.min(MAP_W / (x2 - x1), MAP_H / (y2 - y1))
  const ox = (MAP_W - (x2 - x1) * k) / 2
  const oy = (MAP_H - (y2 - y1) * k) / 2
  const at = (e: ReactPointerEvent<SVGSVGElement>) => {
    const r = e.currentTarget.getBoundingClientRect()
    onGo((e.clientX - r.left - ox) / k + x1, (e.clientY - r.top - oy) / k + y1)
  }
  return (
    <svg
      className={styles.map}
      width={MAP_W}
      height={MAP_H}
      role="img"
      aria-label={ts.canvas.map}
      onPointerDown={(e) => {
        e.stopPropagation()
        dragging.current = true
        e.currentTarget.setPointerCapture(e.pointerId)
        at(e)
      }}
      onPointerMove={(e) => dragging.current && at(e)}
      onPointerUp={() => (dragging.current = false)}
    >
      {comments.map((c, i) => (
        <rect
          key={`c${i}`}
          className={styles.mapFrame}
          x={ox + (c.at[0] - x1) * k}
          y={oy + (c.at[1] - y1) * k}
          width={(c.size?.[0] ?? 320) * k}
          height={(c.size?.[1] ?? 200) * k}
          rx={3}
        />
      ))}
      {nodes.map((n) => {
        const s = shapes[n.id]
        if (!s) return null
        const [x, y] = n.at ?? [0, 0]
        return (
          <rect
            key={n.id}
            x={ox + (x - x1) * k}
            y={oy + (y - y1) * k}
            width={Math.max(2, s.width * k)}
            height={Math.max(2, s.height * k)}
            rx={2}
            /* i18n-ignore: CSS values */
            style={{ fill: hueOf(familyOf(cards[n.card])) }}
            className={styles.mapCard}
          />
        )
      })}
      {/* The names that help find one's way: the frames, then the starting points not in a frame. */}
      {comments.map((c, i) =>
        (c.size?.[0] ?? 320) * k > 36 && (c.size?.[1] ?? 200) * k > 14 ? (
          <text key={`ct${i}`} className={styles.mapLabel} x={ox + (c.at[0] - x1) * k + 3} y={oy + (c.at[1] - y1) * k + 9}>
            {c.text}
          </text>
        ) : null,
      )}
      {/* Without frames, the starting points are named, when few enough to be read. */}
      {!comments.length &&
        nodes.filter((n) => shapes[n.id]?.role === 'event').length <= 6 &&
        nodes
          .filter((n) => shapes[n.id]?.role === 'event')
          .map((n) => (
            <text key={`nt${n.id}`} className={styles.mapLabel} x={ox + ((n.at?.[0] ?? 0) - x1) * k} y={oy + ((n.at?.[1] ?? 0) - y1) * k - 2}>
              {titleOf(n)}
            </text>
          ))}
      <rect className={styles.mapView} x={ox + (vx - x1) * k} y={oy + (vy - y1) * k} width={vw * k} height={vh * k} rx={3} />
    </svg>
  )
}
