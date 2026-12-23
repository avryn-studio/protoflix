import { count, word } from '../plural'

/* Interface text: title. French is the reference; en/title.ts must say the same keys. */

const title = {
  /** The top of a title's page (TitlePage). */
  /** A film still downloading (ADR 0048). */
  arrival: {
    line: (percent: number) => `En cours de téléchargement · ${percent} %`,
    now: 'à regarder dès maintenant',
    in: (minutes: number) => `à regarder sans attendre dans ${minutes} min`,
    paused: 'téléchargement en pause : on peut regarder ce qui est arrivé',
    unknown: 'on peut regarder ce qui est arrivé',
  },
  hero: {
    play: 'Lecture',
    playFirst: (season: number, episode: number) => `Lecture : S${season} Ép. ${episode}`,
    resume: 'Reprendre',
    audio: 'Audio',
    subtitles: 'Sous-titres',
    fromStart: 'Reprendre depuis le début',
    progress: 'Progression',
    /** « S2 Ép. 4 · Le Retour ». */
    episode: (season: number, episode: number, name: string) => `S${season} Ép. ${episode} · ${name}`,

  },
  /** How this title will play here, under the hero's buttons (the server's forecast). */
  fidelity: {
    label: 'Sur ce navigateur',
    direct: 'Original, lu tel quel',
    remux: 'Original, sans réencodage',
    audio: 'Image d’origine, son converti',
    converted: 'Converti pour ce navigateur',
    details: 'Détails',
  },
  /** The bar that docks once the hero is gone (StickyBar). */
  sticky: { list: 'Ma liste', listed: 'Dans ma liste' },
  /** A series' progress card. */
  progress: {
    title: 'Votre progression',
    seen: (seen: number, total: number) => `${seen} épisodes vus sur ${total}`,
    seasons: (seasons: number, done: number) => `${count('fr', seasons, 'saison', 'saisons')} · ${done} ${word('fr', done, 'terminée', 'terminées')}`,
    resume: 'Reprendre',
    upNext: 'À suivre',
    /** A series nobody has started here: its size, not a 0 %. */
    notStarted: 'Pas encore commencée',
    size: (episodes: number, seasons: number) => `${count('fr', episodes, 'épisode', 'épisodes')} · ${count('fr', seasons, 'saison', 'saisons')}`,
    start: 'Commencer',
    /** « S2 · Ép. 4 · Le Retour ». */
    episode: (season: number, episode: number, name: string) => `S${season} · Ép. ${episode} · ${name}`,
  },
  episodes: {
    title: 'Épisodes',
    pickSeason: 'Choisir la saison',
    season: (n: number) => `Saison ${n}`,
    seasonDone: 'Saison terminée',
    seen: (seen: number, total: number) => `${seen} / ${total} vus`,
    watched: 'Vu',
    label: (season: number, episode: number, name: string, runtime: string, watched: boolean) =>
      `Saison ${season}, épisode ${episode} : ${name}, ${runtime}${watched ? ', vu' : ''}`,
  },
  about: {
    label: 'Informations',
    title: 'À propos',
    genres: 'Genres',
    firstAired: 'Première diffusion',
    released: 'Sortie',
    seasons: 'Saisons',
    runtime: 'Durée',
    originalTitle: 'Titre original',
    rating: 'Public',
    ratings: { all: 'Tous publics', '10': 'Déconseillé aux moins de 10 ans', '12': 'Déconseillé aux moins de 12 ans', '16': 'Déconseillé aux moins de 16 ans', '18': 'Interdit aux moins de 18 ans' },
  },
  missing: {
    title: 'Titre introuvable',
    text: 'Il a peut-être été retiré de la bibliothèque, ou sa source est hors ligne.',
  },
  similar: 'Dans le même esprit',
  /** The end of a title's page: others of its first genre, from the server. */
  sameGenre: (genre: string) => `Aussi en ${genre.toLocaleLowerCase('fr')}`,
  /** The technical sheet (TechSheet). */
  subtitles: {
    title: 'Sous-titres',
    note: 'Gardés sur ce serveur, pas dans la bibliothèque, et proposés à tous à la lecture.',
    languages: 'Langues',
    search: 'Chercher',
    searching: 'Recherche…',
    none: 'Aucun sous-titre trouvé dans ces langues.',
    noName: 'Sans nom',
    add: 'Ajouter',
    adding: 'Ajout…',
    added: 'Ajouté',
    pickEpisode: 'Épisode',
    episode: (s: number, e: number, title: string) => `S${s} · É${e}${title ? ` — ${title}` : ''}`,
    spent: (at: string) =>
      `Les téléchargements de sous-titres du jour sont épuisés${at ? ` jusqu’à ${at}` : ''}. Sans compte, le service en permet peu : un compte, même gratuit, se règle dans le module.`,
    quota: (n: number, at: string) =>
      `${n === 0 ? 'Plus aucun téléchargement' : count('fr', n, 'téléchargement restant', 'téléchargements restants')} aujourd’hui${at ? `, renouvelés à ${at}` : ''}.`,
    remove: 'Retirer',
    exact: 'fait pour ce fichier',
    sdh: 'pour sourds et malentendants',
    machine: 'traduit par une machine',
    downloads: (n: number) => `${count('fr', n, 'téléchargement', 'téléchargements')}`,
    language: (code: string) => {
      try {
        return new Intl.DisplayNames(['fr'], { type: 'language' }).of(code) ?? code
      } catch {
        return code
      }
    },
    errors: {
      subtitles_unavailable: 'Le module de sous-titres n’est pas activé, ou ne répond pas.',
      subtitles_full: 'Trop de sous-titres gardés pour ce fichier : retirez-en un d’abord.',
      subtitles_not_text: 'Le fichier reçu n’est pas un fichier de sous-titres lisible.',
      subtitles_duplicate: 'Ces sous-titres sont déjà ajoutés.',
      subtitles_busy: 'Le service de sous-titres reçoit trop de demandes de ce serveur : réessayez dans un instant.',
      subtitles_login: 'Le service de sous-titres refuse l’identifiant ou le mot de passe réglés dans le module.',
      forbidden: 'Ajouter des sous-titres est réservé aux administrateurs et aux comptes qui peuvent télécharger.',
    } as Record<string, string>,
  },
  tech: {
    title: 'Fiche technique',
    note: 'Établie par l’analyse du fichier, pas par ses métadonnées.',
    versions: 'Versions',
    image: 'Image',
    dynamic: 'Dynamique',
    standardRange: 'Gamme standard',
    highRange: 'Contraste étendu',
    sound: 'Son',
    stereo: 'Stéréo',
    languages: 'Langues',
    subtitles: 'Sous-titres',
    file: 'Fichier',
    /** The picture's shape: « 2,39:1 ». */
    ratio: (r: string) => `${r}:1`,
    forecast: 'Prévision sur ce navigateur',
    impossible: 'Impossible sur ce navigateur',
    forecastNote: 'prévision : le plan réel peut différer si le serveur est très sollicité.',
  },
  cast: 'Distribution',
  gallery: 'Images',
  chapters: { title: 'Chapitres', note: 'Reprenez à un moment précis.', at: (name: string, time: string) => `${name}, à ${time}` },
  /** A server title's people and saga (sections: Credits, SagaCard). */
  credits: {
    title: 'Distribution et équipe',
    /** The label of one makers' line, for the roles its people share: « Réalisation et scénario ». */
    makers: (roles: ('creator' | 'director' | 'writer')[]) => {
      const names = { creator: 'création', director: 'réalisation', writer: 'scénario' }
      const words = roles.map((r) => names[r])
      const line = words.length > 1 ? `${words.slice(0, -1).join(', ')} et ${words[words.length - 1]}` : (words[0] ?? '')
      return line.charAt(0).toUpperCase() + line.slice(1)
    },
    makersLabel: 'Équipe',
    actors: 'Interprètes',
    /** A portrait's link: « Zendaya, dans le rôle de Chani ». */
    actor: (name: string, character?: string) => (character ? `${name}, dans le rôle de ${character}` : name),
    saga: 'Saga',
    /** The saga's link: « Saga : Dune ». */
    sagaLink: (name: string) => `Saga : ${name}`,
  },
  /** A person's page (/personne/:id). */
  person: {
    works: (n: number) => count('fr', n, 'titre', 'titres'),
    /** What a person did on a work: shown under its poster, and in the head of the page. */
    roles: { actor: 'Interprète', director: 'Réalisation', writer: 'Scénario', creator: 'Création' } as Record<string, string>,
    born: 'Naissance',
    died: 'Décès',
    /** « 3 avril 1973, à Santa Cruz » */
    bornAt: (date: string, place: string) => `${date}, à ${place}`,
    readMore: 'Lire la suite',
    readLess: 'Réduire',
    worksLabel: (name: string) => `Titres avec ${name}`,
    missingTitle: 'Personne introuvable',
    missingText: 'Aucun titre avec cette personne n’est visible dans vos bibliothèques.',
  },
  /** A saga's page (/saga/:id). */
  saga: {
    kicker: 'Saga',
    works: (n: number) => count('fr', n, 'titre', 'titres'),
    /** « 2 films sur 27 dans vos bibliothèques » */
    owned: (here: number, all: number) => `${here} sur ${all} dans vos bibliothèques`,
    absent: 'Pas dans vos bibliothèques',
    absentLabel: (title: string, year: number | null) => `${title}${year ? `, ${year}` : ''} : pas dans vos bibliothèques`,
    worksLabel: (name: string) => `Titres de la saga ${name}`,
    missingTitle: 'Saga introuvable',
    missingText: 'Aucun titre de cette saga n’est visible dans vos bibliothèques.',
    inWishes: 'Dans vos envies',
    wish: 'Garder dans mes envies',
    unwish: 'Retirer de mes envies',
    wished: (title: string) => `« ${title} » gardé dans vos envies`,
    unwished: (title: string) => `« ${title} » retiré de vos envies`,
    download: 'Chercher à télécharger',
  },
  /** Both pages, when the server does not answer. */
  failedTitle: 'Cette page n’a pas pu être chargée',
  noWorks: 'Aucun titre à afficher pour l’instant.',
  trailer: {
    button: 'Bande-annonce',
    of: (name: string) => `Bande-annonce de ${name}`,
    consentTitle: 'Cette bande-annonce est hébergée sur YouTube',
    consentText: 'La lire chargera du contenu depuis youtube-nocookie.com. Rien n’est chargé avant votre accord.',
    play: 'Lire',
    alwaysAllow: 'Toujours autoriser',
    others: 'Autres vidéos',
    background: (name: string, trailer: string) => `${name} · ${trailer} (arrière-plan)`,
    unmute: 'Activer le son de la bande-annonce',
    mute: 'Couper le son de la bande-annonce',
    muted: 'Son coupé',
    soundOn: 'Son activé',
    extras: 'Bandes-annonces',
    extrasNote: 'Fournies par la source de métadonnées · lues depuis YouTube',
    extrasNoteLocal: 'Fichiers de votre bibliothèque',
    extrasNoteBoth: 'Fichiers de votre bibliothèque, et vidéos YouTube connues de la source de métadonnées',
  },
  /** « Changer les images » (EditImages). */
  images: {
    title: 'Changer les images',
    sub: 'Images proposées par le fournisseur de métadonnées. Celle choisie est gardée quand la fiche est rapprochée à nouveau.',
    kind: 'Type d’image',
    kinds: { poster: 'Affiche', backdrop: 'Fond', logo: 'Logo' },
    chosen: {
      poster: 'Affiche choisie, gardée au prochain rapprochement.',
      backdrop: 'Fond choisi, gardé au prochain rapprochement.',
      logo: 'Logo choisi, gardé au prochain rapprochement.',
    },
    backToAuto: 'Retour au choix automatique.',
    auto: 'Revenir au choix automatique',
    none: 'Aucune image de ce type',
    noneText: 'Le fournisseur n’en propose pas pour cette œuvre.',
    noText: 'Sans texte',
    /** « Affiche 3, Français, 2000 × 3000, affichée ». */
    choice: (kind: string, n: number, language: string, size: string, shown: boolean) =>
      `${kind} ${n}, ${language}${size ? `, ${size}` : ''}${shown ? ', affichée' : ''}`,
    chosenBadge: 'Choisie',
    shownBadge: 'Affichée',
  },
  /** « Conseiller à un proche » (AdviseTitle) : envoyer ce titre à un autre compte du serveur. */
  advise: {
    button: 'Conseiller à un proche',
    title: (name: string) => `Conseiller « ${name} »`,
    text: 'Le titre apparaît en tête de l’accueil de cette personne, si son compte y a accès.',
    to: 'À qui ?',
    note: 'Un mot (facultatif)',
    placeholder: 'Pourquoi ce titre lui plairait',
    left: (n: number) => `${count('fr', n, 'caractère restant', 'caractères restants')}`,
    send: 'Envoyer',
    sent: (title: string, name: string) => `« ${title} » est envoyé à ${name}.`,
    tooMany: 'Vous avez déjà envoyé 30 conseils en 24 heures. Réessayez demain.',
  },
  /** Supprimer un film du serveur (DeleteTitle), pour un administrateur. */
  remove: {
    button: 'Supprimer le film',
    title: (name: string) => `Supprimer « ${name} » ?`,
    text: 'Les fichiers vidéo du film sont effacés du disque du serveur, et le film quitte la bibliothèque pour tous les comptes. Ce n’est pas réversible.',
    confirm: 'Supprimer du disque',
    removed: (name: string) => `« ${name} » est supprimé.`,
  },
  /** « Corriger la fiche » (EditTitle). */
  edit: {
    title: 'Corriger la fiche',
    sub: 'Chaque valeur modifiée est verrouillée : elle l’emporte sur les fichiers NFO et le fournisseur, et aucun scan ne la réécrit.',
    match: {
      unmatched: 'Pas rapprochée d’une fiche du fournisseur',
      auto: 'Rapprochée automatiquement',
      pending_review: 'En attente de votre choix (À identifier)',
      manual: 'Corrigée à la main',
    },
    tmdb: (id: string) => `fiche TMDB ${id}`,
    loading: 'Chargement de la fiche…',
    fields: {
      title: 'Titre',
      originalTitle: 'Titre original',
      year: 'Année',
      genres: 'Genres',
      ageRating: 'Âge minimum',
      synopsis: 'Synopsis',
    },
    yearBad: 'Une année entre 1880 et 2200.',
    genresHint: 'Séparés par des virgules.',
    ratings: {
      '': 'Inconnu',
      all: 'Tous publics',
      '10': '10 ans et plus',
      '12': '12 ans et plus',
      '16': '16 ans et plus',
      '18': '18 ans et plus',
    },
    willReset: 'Reviendra à la valeur des fichiers ou du fournisseur.',
    manual: 'Corrigé à la main',
    reset: 'Revenir à l’automatique',
    undoReset: 'Annuler le retour',
    saved: 'Fiche corrigée. Ces valeurs ne seront plus réécrites automatiquement.',
  },
}

export default title
