import { count } from '../plural'

/** « de Jellyfin », « d’Emby » : the elision before a vowel. */
const de = (s: string) => (/^[aeiouyéèêàâîôû]/i.test(s) ? `d’${s}` : `de ${s}`)

/* Interface text: migration from Jellyfin, Emby, Plex (ADR 0031). French is the reference; en/migration.ts must say the same keys. */
const migration = {
  title: 'Venir de Jellyfin, d’Emby ou de Plex',
  description: 'Reprenez ce que chacun a vu, où il en est, ses favoris et vos corrections de métadonnées. L’ancien serveur n’est jamais modifié.',
  /** The kinds of source. */
  kinds: { jellyfin: 'Jellyfin', emby: 'Emby', plex: 'Plex' },
  source: {
    title: (s: string) => `Serveur ${s}`,
    kind: 'Logiciel du serveur',
    url: 'Adresse',
    urlHint: { jellyfin: 'Celle que vous ouvrez dans le navigateur, par exemple http://192.168.1.20:8096', emby: 'Celle que vous ouvrez dans le navigateur, par exemple http://192.168.1.20:8096', plex: 'Celle du serveur sur votre réseau, port 32400, par exemple http://192.168.1.20:32400 (pas app.plex.tv)' },
    key: { jellyfin: 'Clé d’API', emby: 'Clé d’API', plex: 'Jeton Plex (X-Plex-Token)' },
    keyHint: {
      jellyfin: 'Dans Jellyfin : Tableau de bord, Clés API, puis +. Elle n’est jamais enregistrée ici.',
      emby: 'Dans Emby : Tableau de bord, puis Clés API. Elle n’est jamais enregistrée ici.',
      plex: 'Celui du propriétaire du serveur. Dans Plex Web, ouvrez un film, ⋯, Obtenir des informations, puis Afficher le XML : le jeton est la fin de l’adresse, après X-Plex-Token=. Il n’est jamais enregistré ici, et plex.tv n’est jamais contacté.',
    },
    showKey: 'Afficher la clé',
    hideKey: 'Masquer la clé',
    preview: 'Aperçu à blanc',
    previewAgain: 'Relancer l’aperçu',
    /** After source_is_jellyfin or source_is_emby: the other source, then the same dry run. */
    switchTo: (s: string) => `Choisir ${s} et relancer`,
    reading: (s: string) => `Lecture ${de(s)}…`,
    /** Plex: one GET to plex.tv for the friends' tokens, only if the administrator agrees. */
    plexTV: 'Demander aussi à plex.tv les positions des amis',
    plexTVHint: 'Une seule lecture chez plex.tv, avec votre jeton : elle donne le jeton de chaque ami pour ce serveur. Rien n’y est écrit, et ces jetons ne sont pas gardés. Gratuit, sans Plex Pass. Les utilisateurs gérés (Plex Home) n’y sont pas : pour eux, seulement leurs vus.',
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
    /** Works whose metadata the source locked, found here: they become manual corrections. */
    locked: 'Métadonnées verrouillées',
    /** How asking plex.tv went, when it did not work: the migration went on without it. */
    plexTV: {
      refused: 'plex.tv a refusé votre jeton (serveur non réclamé, ou jeton d’un autre compte) : les amis n’ont que leurs vus.',
      unreachable: 'plex.tv n’a pas répondu : les amis n’ont que leurs vus.',
    },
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
    /** The only administrator on both sides: linked without a name in common. */
    byAdmin: 'seul administrateur des deux côtés',
    createThem: 'Invitez-les depuis Utilisateurs, puis relancez l’aperçu une fois leur compte créé.',
    you: 'proposé : votre compte',
    played: 'Vus',
    inProgress: 'En cours',
    favorites: 'Favoris',
    nothing: 'Rien de vu, rien en cours, aucun favori',
    ratio: (matched: number, total: number) => `${matched} sur ${total}`,
    /** Plex accounts other than the owner: the server's history only. */
    partial: (s: string) => `${s} ne donne que ses vus et leurs dates, pas ses positions de reprise.`,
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
    written: (progress: number, history: number, list: number, locked = 0) =>
      `${count('fr', progress, 'état de lecture', 'états de lecture')}, ${count('fr', history, 'lecture dans l’historique', 'lectures dans l’historique')}, ${count('fr', list, 'œuvre dans Ma liste', 'œuvres dans Ma liste')}` +
      (locked > 0 ? `, ${count('fr', locked, 'métadonnée verrouillée', 'métadonnées verrouillées')}.` : '.'),
    kept: (n: number) => `${count('fr', n, 'état déjà à jour dans ProtoFlix gardé', 'états déjà à jour dans ProtoFlix gardés')}.`,
    again: 'Vous pouvez relancer l’import sans risque : il n’écrit jamais deux fois la même chose, et garde ce que ProtoFlix a de plus récent.',
    noAccount: 'Aucun utilisateur n’a de compte ProtoFlix : rien ne serait importé.',
  },
  notTaken: {
    title: 'Ce qui ne vient pas',
    text: (s: string) => `Les mots de passe (illisibles chez ${s}), les appareils et les sessions, les extensions et leurs réglages, la TV en direct, les images choisies. Les comptes eux-mêmes ne sont pas créés : invitez chacun avant. Les listes de lecture et les collections viendront dans une prochaine version.`,
    plex: 'Les mots de passe et les comptes plex.tv (invitez chacun avant), les positions de reprise des comptes autres que le propriétaire, la Watchlist et les notes, les réglages, la TV en direct, les images choisies. Plex n’a pas de favoris. Les listes de lecture et les collections viendront dans une prochaine version.',
  },
  errors: {
    source_unauthorized: (s: string) => `${s} refuse cette clé d’API.`,
    source_forbidden: (s: string) => `Cette clé n’a pas les droits d’administration ${de(s)}.`,
    source_unreachable: (s: string) => `${s} ne répond pas à cette adresse.`,
    source_unexpected: (s: string) => `Cette adresse ne répond pas comme un serveur ${s}.`,
    /** The other product answers: said before the key is ever tried (review V1, 6.8). */
    source_is_jellyfin: (s: string) => `Ce serveur est un Jellyfin, pas un ${s} : choisissez Jellyfin comme source.`,
    source_is_emby: (s: string) => `Ce serveur est un Emby, pas un ${s} : choisissez Emby comme source.`,
    source_not_plex: () => 'Ce serveur n’est pas un Plex Media Server. Pour Jellyfin ou Emby, choisissez-les comme source.',
    source_not_supported: () => 'Cette source n’est pas encore prise en charge.',
    migration_running: () => 'Une migration est déjà en cours.',
    bad_request: () => 'L’adresse doit commencer par http:// ou https://, et la clé ne peut pas être vide.',
  },
  offline: 'La migration se fait sur un serveur ProtoFlix : connectez-vous avec un compte administrateur.',
}

export default migration
