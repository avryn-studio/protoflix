import { count } from '../plural'
import type fr from '../fr/downloadSearch'

const search: typeof fr = {
  title: 'Search',
  placeholder: 'Search your indexers',
  submit: 'Search',
  searching: 'Searching…',
  none: 'Nothing found.',
  pick: 'Choose',
  failed: (names: string) => `No answer from: ${names}.`,
  pickThis: (title: string) => `Choose ${title}`,
  noneHere: 'No result with these filters.',
  grabs: (n: number) => `downloaded ${count('en', n, 'time', 'times')}`,
  cols: { health: 'Reliability', seeders: 'Seeders', leechers: 'Leechers', size: 'Size', age: 'Added' },
  set: 'Collection',
  health: { unknown: 'Sources unknown', dead: 'No source', weak: 'Risky', fair: 'Fair', good: 'Reliable' },
  kind: 'Type',
  kinds: { movie: 'Films', series: 'Series', music: 'Music', other: 'Other' },
  quality: 'Quality',
  qualities: { '2160p': '4K', '1080p': '1080p', '720p': '720p', sd: 'SD' },
  language: 'Language',
  languages: { fr: 'French', vost: 'French subtitles' },
  sort: 'Sort by',
  sorts: { seeders: 'Reliability', leechers: 'Most wanted', recent: 'Newest', smallest: 'Smallest', largest: 'Largest' },
  pages: 'Result pages',
  range: (from: number, to: number, all: number, more: boolean) => `${from} to ${to} of ${all}${more ? ', more to load' : ''}`,
  way: {
    label: 'Download with',
    auto: 'Automatic',
    debrid: 'Mega-Debrid',
    direct: 'BitTorrent',
    client: 'Your client',
    install: 'Install BitTorrent',
    debridOnly: 'Through Mega-Debrid only: if it fails, nothing goes to BitTorrent.',
  },
}

export default search
