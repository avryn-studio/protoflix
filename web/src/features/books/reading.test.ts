// @vitest-environment jsdom
import { expect, it } from 'vitest'
import { voicesFor } from './aloud'
import { dayOf, spent, streak, week } from './days'
import { flatten, paperNow, parseLook, spans, usual } from './look'
import { noteText, wordsFrom } from './noteText'
import { learn, minutesLeft } from './pace'
import type { Shown } from './view'

const shown = (p: Partial<Shown>): Shown => ({ place: 0, offset: 0, until: 1000, percent: 0, page: 0, pages: 3, end: false, text: '', ...p })

it('learns the pace from pages turned one after the other, and from nothing else', () => {
  const next = shown({ offset: 1000, until: 2000, page: 1 })
  expect(learn(1000, shown({}), next, 30_000)).toBe(1150) // 2000 a minute, a little
  expect(learn(1000, shown({}), next, 1000)).toBe(1000) // leafed through
  expect(learn(1000, shown({}), next, 3_600_000)).toBe(1000) // gone for a coffee
  expect(learn(1000, shown({}), shown({ offset: 5000, page: 4 }), 30_000)).toBe(1000) // jumped
  expect(learn(1000, next, shown({}), 30_000)).toBe(1000) // back
  expect(learn(1000, shown({ page: 2 }), shown({ place: 1 }), 30_000)).toBe(1150) // the next chapter
})

it('says what is left of the chapter and of the book', () => {
  expect(minutesLeft([2000, 3000, 1000], shown({ place: 1, offset: 1000 }), 1000)).toEqual({ chapter: 2, book: 3 })
  expect(minutesLeft([2000], shown({ offset: 1500, end: true }), 1000)).toEqual({ chapter: 0, book: 0 })
})

it('measures each entry of the contents up to the next one', () => {
  const lines = flatten([{ title: 'I', chapter: 0, offset: 0, children: [{ title: 'I.1', chapter: 0, offset: 40 }] }, { title: '?', chapter: -1, offset: 0 }, { title: 'II', chapter: 1, offset: 0 }])
  expect(spans(lines, [100, 50])).toEqual([40, 60, 0, 50])
})

it('reads a footnote where the book puts it', () => {
  const li = '<p>Texte<a href="#" id="b-r1">1</a></p><ol><li id="b-n1"><p>Une vraie note. <a href="#">↩</a></p></li></ol>'
  expect(noteText(li, 'n1')).toBe('Une vraie note.')
  expect(noteText('<div><a id="b-n2">2</a> Note près de son numéro.</div>', 'n2')).toBe('2 Note près de son numéro.')
  expect(noteText('<dl><dt id="b-n3">3</dt><dd>À côté.</dd></dl>', 'n3')).toBe('À côté.')
  expect(noteText(li, 'absent')).toBe('')
  expect(noteText(`<p id="b-x">${'long '.repeat(600)}</p>`, 'x')).toBe('')
  expect(noteText('<p id="b-x">a <img src="x" onerror="alert(1)"> bc def</p>', 'x')).toBe('a bc def')
})

it('reads aloud with the voices of the device alone, in the language of the book', () => {
  const v = (name: string, lang: string, localService = true) => ({ name, lang, localService })
  const all = [v('a', 'fr-CA'), v('b', 'en-US'), v('c', 'fr_FR'), v('d', 'fr-FR', false)]
  expect(voicesFor(all, 'fr-FR').map((x) => x.name)).toEqual(['c', 'a'])
  expect(voicesFor(all, 'de')).toEqual([])
})

it('follows the device, and keeps a look from before', () => {
  expect(paperNow('auto', true)).toBe('dark')
  expect(paperNow('auto', false)).toBe('light')
  expect(paperNow('night', false)).toBe('night')
  expect(parseLook('{"theme":"sepia","size":120}')).toEqual({ ...usual, theme: 'sepia', size: 120 })
  expect(parseLook('{"bright":0,"warm":9,"turn":"curl","airy":"yes"}')).toEqual(usual)
})

it('says the week and the days in a row, by the clock of the reader', () => {
  const now = new Date(2026, 2, 1, 0, 30)
  const days = [
    { day: '2026-02-25', seconds: 900 },
    { day: '2026-02-27', seconds: 1300 },
    { day: '2026-02-28', seconds: 700 },
  ]
  expect(dayOf(now)).toBe('2026-03-01')
  expect(week(days, now).map((d) => d.seconds)).toEqual([0, 0, 900, 0, 1300, 700, 0])
  expect(streak(days, 0, now)).toBe(2) // today may still come
  expect(streak([...days, { day: '2026-03-01', seconds: 61 }], 0, now)).toBe(3)
  expect(streak(days, 20, now)).toBe(0)
  expect(streak([], 0, now)).toBe(0)
  expect(spent(1000, 4000)).toBe(3000)
  expect(spent(0, 9_000_000)).toBe(300_000)
})

it('shows the words of a place, paragraphs apart', () => {
  const body = new DOMParser().parseFromString('<h1>Un</h1><p>Le <em>phare</em> tourne.</p><p>La mer monte.</p>', 'text/html').body
  expect(wordsFrom(body, 0)).toBe('Un Le phare tourne. La mer monte.')
  expect(wordsFrom(body, 3)).toBe('phare tourne. La mer monte.')
  expect(wordsFrom(body, 6, 12)).toBe('tourne. La m')
})
