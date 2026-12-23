import { useCallback, useEffect, useRef, useState } from 'react'
import type { RefObject } from 'react'
import { getLocale } from '../../i18n'
import type { Passage, Shown, ViewHandle } from './view'

/*
 * The book read aloud by the voices of the device. Only those that speak on the device
 * itself: the others send the text to their maker, and nothing of a book leaves (ADR 0073).
 */

const KEY = 'protoflix.books.voice' // i18n-ignore: storage key
export const rates = [0.75, 0.9, 1, 1.15, 1.3, 1.5, 1.75, 2]
export type Rest = 'off' | '15' | '30' | 'chapter'
type Kept = { voice: string; rate: number }

function kept(): Kept {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? '{}') as Partial<Kept>
    return { voice: typeof v.voice === 'string' ? v.voice : '', rate: rates.includes(v.rate as number) ? (v.rate as number) : 1 }
  } catch {
    return { voice: '', rate: 1 }
  }
}

/** The voices of the device that speak the language of the book, its own country first. */
export function voicesFor<V extends { lang: string; localService: boolean }>(all: V[], language: string) {
  const norm = (l: string) => l.toLowerCase().replace('_', '-')
  const want = norm(language)
  const base = want.split('-')[0]
  return all.filter((v) => v.localService && norm(v.lang).split('-')[0] === base).sort((a, b) => Number(norm(b.lang) === want) - Number(norm(a.lang) === want))
}

const speech = () => (typeof window !== 'undefined' && 'speechSynthesis' in window ? window.speechSynthesis : null)

export function useAloud(view: RefObject<ViewHandle | null>, shown: Shown | null, language: string, chapters: number) {
  const [voices, setVoices] = useState<SpeechSynthesisVoice[]>([])
  const [choice, setChoice] = useState(kept)
  const [state, setState] = useState<'off' | 'playing' | 'paused'>('off')
  const [rest, setRest] = useState<Rest>('off')
  const [until, setUntil] = useState(0)
  const at = useRef({ run: 0, place: -1, list: [] as Passage[], i: 0, waiting: false })
  const now = useRef({ shown, choice, voices, rest, until })
  useEffect(() => {
    now.current = { shown, choice, voices, rest, until }
  })

  useEffect(() => {
    const s = speech()
    if (!s) return
    const read = () => setVoices(voicesFor(s.getVoices(), language || getLocale()))
    read()
    s.addEventListener?.('voiceschanged', read)
    return () => {
      s.removeEventListener?.('voiceschanged', read)
      s.cancel()
    }
  }, [language])

  const quiet = () => {
    at.current.run++
    speech()?.cancel()
  }
  const stop = useCallback(() => {
    quiet()
    at.current.place = -1
    at.current.waiting = false
    view.current?.speak(null)
    setState('off')
    setRest('off')
  }, [view])

  const say = useRef<(i: number) => void>(() => {})
  useEffect(() => {
    say.current = (i) => {
      const a = at.current
      const s = speech()
      const { choice: c, voices: v, rest: r, until: u } = now.current
      if (!s || !v.length) return stop()
      quiet()
      if ((r === '15' || r === '30') && Date.now() > u) return stop()
      if (i >= a.list.length) {
        if (r === 'chapter' || a.place >= chapters - 1) return stop()
        a.place++
        a.waiting = true
        view.current?.go({ place: a.place, offset: 0, turn: 1 })
        return
      }
      a.i = Math.max(0, i)
      const p = a.list[a.i]
      const run = a.run
      view.current?.speak(p)
      const u1 = new SpeechSynthesisUtterance(p.text)
      u1.voice = v.find((x) => x.name === c.voice) ?? v[0]
      u1.lang = u1.voice.lang
      u1.rate = c.rate
      const next = () => at.current.run === run && say.current(a.i + 1)
      u1.onend = next
      u1.onerror = (e) => at.current.run === run && (e.error === 'canceled' || e.error === 'interrupted' ? undefined : stop())
      s.speak(u1)
    }
  })

  const begin = useCallback(
    async (offset?: number) => {
      const s = now.current.shown
      if (!s || !view.current) return
      quiet()
      const run = at.current.run
      const list = await view.current.sentences()
      if (at.current.run !== run) return
      const from = offset ?? s.offset
      const i = list.findIndex((p) => p.offset + p.length > from)
      at.current = { ...at.current, place: s.place, list, waiting: false }
      setState('playing')
      say.current(i < 0 ? list.length : i)
    },
    [view],
  )

  // The next chapter is there: on with it. Gone elsewhere in the book: silence.
  const place = shown?.place
  useEffect(() => {
    const a = at.current
    if (a.place < 0 || place === undefined) return
    if (a.waiting && place === a.place) void begin(0)
    else if (!a.waiting && place !== a.place) stop()
  }, [place, begin, stop])

  const keep = (patch: Partial<Kept>) => {
    const c = { ...choice, ...patch }
    setChoice(c)
    now.current.choice = c
    try {
      localStorage.setItem(KEY, JSON.stringify(c))
    } catch {
      // for this visit only
    }
    if (state === 'playing') say.current(at.current.i)
  }
  return {
    can: voices.length > 0,
    voices,
    voice: voices.find((v) => v.name === choice.voice)?.name ?? voices[0]?.name ?? '',
    rate: choice.rate,
    state,
    rest,
    keep,
    start: begin,
    stop,
    // Stopped short and said again: pausing a voice does not work on every device.
    toggle: () => {
      if (state === 'playing') {
        quiet()
        setState('paused')
      } else {
        setState('playing')
        say.current(at.current.i)
      }
    },
    step: (by: 1 | -1) => {
      setState('playing')
      say.current(Math.max(0, at.current.i + by))
    },
    sleep: (r: Rest) => {
      setRest(r)
      setUntil(r === '15' || r === '30' ? Date.now() + Number(r) * 60_000 : 0)
    },
  }
}
export type Aloud = ReturnType<typeof useAloud>
