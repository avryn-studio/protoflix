import { count } from '../plural'

/** « de Jellyfin », « d’Emby » : the elision before a vowel. */
const de = (s: string) => (/^[aeiouyéèêàâîôû]/i.test(s) ? `d’${s}` : `de ${s}`)

/* Interface text: migration from Jellyfin, Emby, Plex (ADR 0031). French is the reference; en/migration.ts must say the same keys. */
const migration = {
  title: 'Venir de Jellyfin ou d’Emby',
  description: 'Reprenez ce que chacun a vu, où il en est et ses favoris. L’ancien serveur n’est jamais modifié.',
  /** The kinds of source; Jellyfin and Emby are open. */
  kinds: { jellyfin: 'Jellyfin', emby: 'Emby', plex: 'Plex' },
  soon: 'bientôt',
  source: {
    title: (s: string) => `Serveur ${s}`,
    kind: 'Logiciel du serveur',
    url: 'Adresse',
    urlHint: 'Celle que vous ouvrez dans le navigateur, par exemple http://192.168.1.20:8096',
    key: 'Clé d’API',
    keyHint: { jellyfin: 'Dans Jellyfin : Tableau de bord, Clés API, puis +. Elle n’est jamais enregistrée ici.', emby: 'Dans Emby : Tableau de bord, puis Clés API. Elle n’est jamais enregistrée ici.' },
    showKey: 'Afficher la clé',
    hideKey: 'Masquer la clé',
    preview: 'Aperçu à blanc',
    previewAgain: 'Relancer l’aperçu',
    /** After source_is_jellyfin or source_is_emby: the other source, then the same dry run. */
    switchTo: (s: string) => `Choisir ${s} et relancer`,
    reading: (s: string) => `Lecture ${de(s)}…`,
    scanFirst: 'Analysez d’abord vos bibliothèques ProtoFlix : un fichier qu’elles n’ont pas encore vu ne trouvera pas sa correspondance.',
  },
  summary: {
    title: 'Ce que l’import ferait',
    dryRun: (s: string) => `Aperçu à blanc : rien n’a été écrit, ni ici ni sur ${s}.`,
    server: (name: string, s: string, version: string) => `${name}, ${s} ${version}`,
    total: 'Films, séries et épisodes',
    byPath: 'Par leur chemin',
    byIDs: 'Par TMDB, IMDb ou TVDB',
    byName: 'Par le nom du fichier',
    unmatched: 'Sans correspondance',
  },
  folders: {
    title: 'Dossiers',
    hint: (s: string) => `Si ${s} voit vos fichiers sous un autre chemin que ProtoFlix, dites où se trouve chaque dossier ici.`,
    found: 'Trouvé dans une bibliothèque',
    notFound: 'Aucune bibliothèque ProtoFlix ici',
    create: 'Créer cette bibliothèque',
    createNamed: (name: string) => `Créer la bibliothèque « ${name} »`,
    created: 'Bibliothèque créée, scan en cours',
    createdHint: 'Une fois le scan terminé (Tâches), relancez l’aperçu : les titres trouveront leur correspondance par leur chemin.',
    addElsewhere: 'Ajouter dans Bibliothèques',
    from: (s: string) => `Chemin vu par ${s}`,
    to: 'Chemin vu par ProtoFlix',
    proposed: 'proposé',
    add: 'Ajouter une réécriture',
    remove: 'Retirer cette réécriture',
  },
  users: {
    title: 'Comptes',
    hint: (s: string) => `Chaque utilisateur ${de(s)} rejoint un compte ProtoFlix. Ceux qui n’en ont pas encore sont laissés de côté.`,
    admin: 'admin',
    disabled: 'désactivé',
    account: (name: string) => `Compte ProtoFlix pour ${name}`,
    skip: 'Ne pas reprendre',
    byName: 'trouvé par le nom',
    createThem: 'Invitez-les depuis Utilisateurs, puis relancez l’aperçu une fois leur compte créé.',
    you: 'proposé : votre compte',
    played: 'Vus',
    inProgress: 'En cours',
    favorites: 'Favoris',
    nothing: 'Rien de vu, rien en cours, aucun favori',
    ratio: (matched: number, total: number) => `${matched} sur ${total}`,
    notTaken: (n: number) => count('fr', n, 'épisode favori sans place dans Ma liste', 'épisodes favoris sans place dans Ma liste'),
  },
  unmatched: {
    title: 'Sans correspondance',
    none: 'Tout a trouvé sa correspondance.',
    more: (n: number) => `et ${count('fr', n, 'autre', 'autres')}`,
    tried: 'Cherché ici :',
    episode: (series: string, season: number, number: number) => `${series}, saison ${season}, épisode ${number}`,
    kinds: { movie: 'Film', series: 'Série', episode: 'Épisode' },
  },
  run: {
    import: 'Importer',
    importing: 'Import en cours…',
    done: 'Import terminé',
    written: (progress: number, history: number, list: number) =>
      `${count('fr', progress, 'état de lecture', 'états de lecture')}, ${count('fr', history, 'lecture dans l’historique', 'lectures dans l’historique')}, ${count('fr', list, 'œuvre dans Ma liste', 'œuvres dans Ma liste')}.`,
    kept: (n: number) => `${count('fr', n, 'état déjà à jour dans ProtoFlix gardé', 'états déjà à jour dans ProtoFlix gardés')}.`,
    again: 'Vous pouvez relancer l’import sans risque : il n’écrit jamais deux fois la même chose, et garde ce que ProtoFlix a de plus récent.',
    noAccount: 'Aucun utilisateur n’a de compte ProtoFlix : rien ne serait importé.',
  },
  notTaken: {
    title: 'Ce qui ne vient pas',
    text: (s: string) => `Les mots de passe (illisibles chez ${s}), les appareils et les sessions, les extensions et leurs réglages, la TV en direct. Les comptes, bibliothèques, listes de lecture, collections et métadonnées verrouillées viendront dans une prochaine version.`,
  },
  errors: {
    source_unauthorized: (s: string) => `${s} refuse cette clé d’API.`,
    source_forbidden: (s: string) => `Cette clé n’a pas les droits d’administration ${de(s)}.`,
    source_unreachable: (s: string) => `${s} ne répond pas à cette adresse.`,
    source_unexpected: (s: string) => `Cette adresse ne répond pas comme un serveur ${s}.`,
    /** The other product answers: said before the key is ever tried (review V1, 6.8). */
    source_is_jellyfin: (s: string) => `Ce serveur est un Jellyfin, pas un ${s} : choisissez Jellyfin comme source.`,
    source_is_emby: (s: string) => `Ce serveur est un Emby, pas un ${s} : choisissez Emby comme source.`,
    source_not_supported: () => 'Cette source n’est pas encore prise en charge.',
    migration_running: () => 'Une migration est déjà en cours.',
    bad_request: () => 'L’adresse doit commencer par http:// ou https://, et la clé ne peut pas être vide.',
  },
  offline: 'La migration se fait sur un serveur ProtoFlix : connectez-vous avec un compte administrateur.',
}

export default migration
