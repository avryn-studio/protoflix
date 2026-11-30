/*
 * Module surfaces (ADR 0030): the shapes of api/surfaces/schema.json, blocks
 * version 2. A module describes what it shows with these blocks; the web
 * draws them in its own design. Additive: an unknown field is ignored, an
 * unknown block is skipped (or said to need an update when `essential`).
 */

/** The version of the blocks this client knows how to draw. */
export const BLOCKS_VERSION = 2

export type Placement = 'nav' | 'home' | 'title' | 'title.action' | 'player' | 'settings'
export type Tone = 'neutral' | 'ok' | 'progress' | 'warning' | 'error'
/** A colour of a closed palette (x-accents): the site draws it with its own hues. */
export type Accent = 'blue' | 'teal' | 'green' | 'amber' | 'orange' | 'red' | 'pink' | 'violet' | 'gray'

export type SurfaceSummary = {
  module: string
  /** Whose screen it is (audit V1, 5.3): the module’s name, shown on its pages and forms; absent: its id. */
  module_name?: string
  /** « official », or the repository it came from: said next to the name when not official. */
  module_source?: string
  name: string
  /** An unknown placement (a later version) is left out by the client. */
  placement: Placement | string
  label: string
  icon?: string
  /** The module's own drawing (ADR 0058): SVG path data, 24×24; icon is the built-in fallback. */
  icon_paths?: string[]
  refresh_s: number
}

/** Always a path of this server: the client fetches it with its own session. */
export type Image = { url: string }
export type Params = Record<string, string>

export type Action =
  | { type: 'open_item'; item_id: string }
  | { type: 'play'; item_id: string }
  | { type: 'open_surface'; surface: string; params?: Params }
  | { type: 'invoke'; action: string; params?: Params; confirm?: string; destructive?: boolean }

export type Field = {
  key: string
  label: string
  help?: string
  type: 'bool' | 'int' | 'text' | 'choice' | 'file'
  value?: boolean | number | string | null
  required?: boolean
  min?: number
  max?: number
  max_length?: number
  placeholder?: string
  /** For a file: the extensions it takes (« .torrent ») and its size, 2 MiB at most. */
  accept?: string[]
  max_bytes?: number
  clients?: Client[]
  choices?: { value: string; label: string }[]
}

type Base = { since?: number; essential?: boolean; clients?: Client[] }

/** Pairs of a row or a card: library, account, rate, time left. */
export type Meta = { label: string; value: string; icon?: string }[]
/** A work's large picture: its poster or its backdrop. */
export type Media = { image: Image; shape: 'poster' | 'wide' | 'square' }
/** What can be done with a row or a card: 4 at most. */
export type RowAction = { label: string; icon?: string; action: Action }

/** What a row, a card, a figure or the feature have that /live can change. */
type Rich = { progress_label?: string; meta?: Meta; media?: Media; actions?: RowAction[]; live?: boolean }

export type ListItem = Rich & { id: string; title: string; detail?: string; value?: string; progress?: number; tone?: Tone; image?: Image; action?: Action }
export type CardItem = Rich & { id: string; title: string; subtitle?: string; badge?: string; progress?: number; tone?: Tone; image?: Image; action?: Action }
export type StatItem = { id?: string; label: string; value: string; tone?: Tone; live?: boolean }
export type Button = { label: string; icon?: string; style?: 'primary' | 'secondary' | 'selected'; action: Action }

export type Invoke = Extract<Action, { type: 'invoke' }>
export type FormBlock = Base & { type: 'form'; id: string; fields: Field[]; submit: { label: string; action: Invoke } }

export type HeaderBlock = Base & { type: 'header'; title: string; subtitle?: string; icon?: string; art?: Image; accent?: Accent; stats?: StatItem[]; actions?: RowAction[] }
export type FeatureBlock = Base &
  Rich & { type: 'feature'; id: string; title: string; subtitle?: string; text?: string; art?: Image; badge?: string; progress?: number; tone?: Tone; action?: Action }
export type TabsBlock = Base & { type: 'tabs'; param: string; selected: string; items: { value: string; label: string; icon?: string; badge?: string }[] }
export type SearchBlock = Base & { type: 'search'; param: string; value?: string; placeholder?: string; min_length?: number; debounce_ms?: number }
export type InputBlock = Base & { type: 'input'; id: string; field: Field; choice?: Field; submit: { label: string; action: Invoke } }
export type ChartBlock = Base & { type: 'chart'; id: string; label: string; unit?: string; step_s?: number; points: number[]; value?: string; accent?: Accent; live?: boolean }

export type Block =
  | (Base & { type: 'section'; title: string; subtitle?: string; blocks: Block[] })
  | (Base & { type: 'list'; items: ListItem[] })
  | (Base & { type: 'cards'; shape: 'poster' | 'wide' | 'square'; items: CardItem[] })
  | (Base & { type: 'stats'; items: StatItem[] })
  | (Base & { type: 'text'; text: string })
  | (Base & { type: 'actions'; items: Button[] })
  | FormBlock
  | (Base & { type: 'empty'; title: string; text?: string })
  | (Base & { type: 'notice'; text: string; tone?: Tone })
  | HeaderBlock
  | FeatureBlock
  | TabsBlock
  | SearchBlock
  | InputBlock
  | ChartBlock

/** A block of a later version, as it may come: only its type and version are known. */
export type LaterBlock = Base & { type: string }

export type SurfacePage = { title?: string; refresh_s?: number; live_s?: number; stale?: boolean; blocks: (Block | LaterBlock)[] }

/** GET …/live: what changed of the page's `live` elements, by id; `reload` when more than that changed. */
export type LivePatch = { id: string; progress?: number; progress_label?: string; value?: string; detail?: string; tone?: Tone; badge?: string; points?: number[] }
export type LivePatches = { patches: LivePatch[]; reload?: boolean }

/** A file field's value, sent within the action. */
export type FileValue = { name: string; data_base64: string }

/** Where it is drawn: the title for title, title.action and player; the position for player. */
export type Context = { item_id?: string; position_ms?: number }

export type ActionResult =
  | { type: 'toast'; text: string; tone?: Tone }
  | { type: 'refresh' }
  | { type: 'open_surface'; surface: string; params?: Params }
  | { type: 'open_item'; item_id: string }
  | { type: 'form'; form: FormBlock }

/* ---------- Administration (« Dans les applications ») ---------- */

export type Audience = string // everyone, admins, or a permission (downloads_allowed…)
export type Client = 'web' | 'tv' | 'mobile'

export type AdminSurfaceClient = { enabled: boolean; audience: Audience; default: { enabled: boolean; audience: Audience } }

export type AdminSurface = {
  module: string
  name: string
  placement: string
  label: string
  icon: string
  icon_paths?: string[]
  module_enabled: boolean
  audiences?: Audience[]
  clients: Partial<Record<Client, AdminSurfaceClient>>
}
