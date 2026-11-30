/* Interface text: tv. French is the reference; en/tv.ts must say the same keys. */
import { word } from '../plural'

const tv = {
  title: 'TV en direct',
  off: 'Module désactivé par l’administrateur.',
  notAllowed: 'La TV en direct n’est pas ouverte à ce compte : demandez-le à l’administrateur.',
  loading: 'Chargement des chaînes…',
  noChannels: 'Aucune chaîne pour l’instant : elles apparaîtront ici dès que le serveur en aura importé.',
  /** Channel themes, by category id. */
  categories: {
    all: 'Toutes',
    tnt: 'TNT',
    general: 'Généralistes',
    movies: 'Cinéma',
    series: 'Séries',
    news: 'Info',
    sport: 'Sport',
    docs: 'Découverte',
    kids: 'Jeunesse',
    music: 'Musique',
    regional: 'Régions',
    international: 'International',
    iptv: 'Listes IPTV',
  },
  themes: 'Thèmes',
  channels: 'Chaînes',
  searchPlaceholder: 'Chaîne ou numéro',
  searchLabel: 'Chercher une chaîne',
  clearSearch: 'Effacer la recherche',
  noMatch: 'Aucune chaîne ne correspond.',
  noProgramme: 'Programme non renseigné',

  /** The page's head. */
  lineup: (n: number) => `${n} ${word('fr', n, 'chaîne', 'chaînes')}`,
  freebox: 'Freebox (multiposte)',
  demo: 'démonstration',
  zapHint: '↑ ↓ pour zapper',
  noTF1: 'TF1, M6 et leurs chaînes : Player Freebox seulement, Free ne les partage pas en multiposte.',
  demoNotice: 'Chaînes de démonstration : associez une Freebox dans Gestion du serveur › Serveur pour regarder la TV.',
  releasing: 'Libération de la chaîne précédente…',

  /** The hero: the selected channel. */
  onAir: 'En direct',
  at: (time: string) => `À ${time}`,
  watch: 'Regarder',
  watchChannel: 'Regarder la chaîne',
  upNextOn: (channel: string) => `À suivre sur ${channel}`,
  nextOn: (channel: string) => `Ensuite sur ${channel}`,

  /** Sections below. */
  onNow: 'En ce moment',
  count: (n: number) => `${n} ${word('fr', n, 'chaîne', 'chaînes')}`,
  forQuery: (query: string) => `pour « ${query} »`,
  guide: 'Guide des programmes',
  now: 'Maintenant',

  /** The channel drawer inside the player. */
  drawer: {
    close: 'Fermer la liste des chaînes',
    current: 'En cours',
  },

  /** The live player. */
  player: {
    label: (channel: string) => `${channel} en direct`,
    failed: 'Le flux ne vient pas. La chaîne est peut-être absente du multiposte, ou la source est occupée.',
    behindLabel: (lag: string) => `En différé de ${lag}, revenir au direct`,
    live: 'En direct',
    behind: 'En différé',
    backToLive: 'Revenir au direct',
    autoQuality: 'Qualité automatique',
    close: 'Fermer le direct',
    pickChannel: 'Choisir une chaîne',
    play: 'Lecture',
    pause: 'Pause',
    mute: 'Couper le son',
    unmute: 'Rétablir le son',
    volume: 'Volume',
    next: 'Ensuite',
    previousChannel: 'Chaîne précédente',
    nextChannel: 'Chaîne suivante',
    fullscreen: 'Plein écran',
    exitFullscreen: 'Quitter le plein écran',
    soundOn: 'Activer le son',
  },
}

export default tv
