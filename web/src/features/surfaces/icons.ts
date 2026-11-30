import {
  AlertTriangle,
  Bell,
  BookOpen,
  Calendar,
  Check,
  Circle,
  Clock,
  Download,
  Film,
  Folder,
  Heart,
  History,
  Image as ImageIcon,
  Info,
  List as ListIcon,
  Music,
  Pause,
  Play,
  Plus,
  Radio,
  RefreshCw,
  Search,
  Settings,
  Sparkles,
  Star,
  Subtitles,
  Trash2,
  Tv,
  Upload,
  User,
  Users,
  X,
  Zap,
} from 'lucide-react'
import type { LucideIcon, LucideProps } from 'lucide-react'
import { createElement, forwardRef } from 'react'
import type { Accent, Tone } from './types'

// The fixed list of the contract (x-icons); an unknown name becomes a neutral mark.
const icons: Record<string, LucideIcon> = {
  'alert-triangle': AlertTriangle,
  bell: Bell,
  'book-open': BookOpen,
  calendar: Calendar,
  check: Check,
  clock: Clock,
  download: Download,
  film: Film,
  folder: Folder,
  heart: Heart,
  history: History,
  image: ImageIcon,
  info: Info,
  list: ListIcon,
  music: Music,
  pause: Pause,
  play: Play,
  plus: Plus,
  radio: Radio,
  'refresh-cw': RefreshCw,
  search: Search,
  settings: Settings,
  sparkles: Sparkles,
  star: Star,
  subtitles: Subtitles,
  'trash-2': Trash2,
  tv: Tv,
  upload: Upload,
  user: User,
  users: Users,
  x: X,
  zap: Zap,
}
/**
 * A module's colour: its own when the site knows it, else one of the
 * content colours, always the same for the same module. Its pages wear it.
 */
// i18n-ignore: CSS values
const known: Record<string, string> = { downloads: 'var(--hue-downloads)', 'debrid.megadebrid': 'var(--hue-debrid)', 'livetv.freebox': 'var(--hue-freebox)', 'livetv.iptv': 'var(--hue-iptv)' }
// i18n-ignore: CSS values
const palette = ['var(--hue-series)', 'var(--hue-music)', 'var(--hue-iptv)', 'var(--hue-tmdb)', 'var(--hue-personal)', 'var(--hue-debrid)', 'var(--hue-downloads)']
export function hueOf(module: string) {
  if (known[module]) return known[module]
  let h = 0
  for (let i = 0; i < module.length; i++) h = (h * 31 + module.charCodeAt(i)) | 0
  return palette[Math.abs(h) % palette.length]
}

export const iconOf = (name?: string): LucideIcon => (name && icons[name]) || Circle

const drawn = new Map<string, LucideIcon>()

/**
 * A surface's icon: the module's own drawing when it has one (ADR 0058, SVG
 * path data in a 24×24 box, checked by the server), stroked like the built-in
 * icons in the current colour; else the built-in icon it names.
 */
export function surfaceIcon(name?: string, paths?: string[]): LucideIcon {
  if (!paths?.length) return iconOf(name)
  const key = paths.join('|')
  let icon = drawn.get(key)
  if (!icon) {
    const Drawn = forwardRef<SVGSVGElement, LucideProps>(({ size = 24, strokeWidth = 2, color = 'currentColor', absoluteStrokeWidth: _abs, ...rest }, ref) =>
      createElement(
        'svg',
        {
          ref,
          xmlns: 'http://www.w3.org/2000/svg', // i18n-ignore: SVG namespace
          width: size,
          height: size,
          viewBox: '0 0 24 24', // i18n-ignore: SVG box
          fill: 'none',
          stroke: color,
          strokeWidth,
          strokeLinecap: 'round',
          strokeLinejoin: 'round',
          ...rest,
        },
        paths.map((d, i) => createElement('path', { key: i, d })),
      ),
    )
    Drawn.displayName = 'ModuleIcon'
    icon = Drawn as unknown as LucideIcon
    drawn.set(key, icon)
  }
  return icon
}

export const toneLabel = (tone?: Tone) => (tone && tone !== 'neutral' ? tone : undefined)

/** The site's hue for a colour of the contract's palette. */
// i18n-ignore: CSS values
const accents: Record<Accent, string> = {
  blue: 'var(--hue-downloads)',
  teal: 'var(--hue-iptv)',
  green: 'var(--success)',
  amber: 'var(--warning)',
  // i18n-ignore: CSS value
  orange: 'color-mix(in oklab, var(--warning) 55%, var(--danger))',
  red: 'var(--danger)',
  pink: 'var(--hue-music)',
  violet: 'var(--violet)',
  gray: 'var(--hue-private)',
}
export const accentHue = (a?: Accent) => (a && accents[a]) || undefined
