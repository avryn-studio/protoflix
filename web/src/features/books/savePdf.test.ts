// @vitest-environment jsdom
import { expect, it } from 'vitest'
import { lay } from './savePdf'

it('puts every chapter on paper, with its pictures and its links', () => {
  const doc = document.implementation.createHTMLDocument('')
  const page = { styles: ['p{color:red;background:url("pf-res:7")}'], resources: [3, 7] }
  lay(
    doc,
    [
      { ...page, html: '<p id="b-n1">One <a data-chapter="1" data-anchor="n1">note</a></p><img data-res="3"><img data-res="9">', body_class: 'text' },
      { ...page, html: '<p id="b-n1">Two <a data-chapter="0">back</a></p>', language: 'ar', direction: 'rtl' },
    ],
    new Map([[3, 'blob:three'], [7, 'blob:seven']]),
    { title: 'The Sea', language: 'fr' },
  )
  const [one, two] = doc.querySelectorAll('section')
  expect(doc.title).toBe('The Sea')
  expect(one.className).toBe('text')
  expect(one.querySelector('a')!.getAttribute('href')).toBe('#c1-b-n1')
  expect(doc.getElementById('c1-b-n1')!.textContent).toMatch(/^Two/)
  expect(two.querySelector('a')!.getAttribute('href')).toBe('#c0')
  expect([two.lang, two.dir, one.dir]).toEqual(['ar', 'rtl', 'ltr'])
  // A picture the book lacks leaves no hole; a sheet shared by the chapters comes once.
  expect([...one.querySelectorAll('img')].map((i) => i.src)).toEqual(['blob:three'])
  expect([...doc.querySelectorAll('style')].filter((s) => s.textContent!.includes('blob:seven'))).toHaveLength(1)
})
