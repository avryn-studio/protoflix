/* Interface text: shell. French is the reference; en/shell.ts must say the same keys. */
const shell = {
  /** Account roles (lib/household roleLabel), shown outside the console too (sign-in, profile menu). */
  roles: { admin: 'Admin', adult: 'Adulte', child: 'Enfant' },
  /** The signed-in account, as every page knows it (lib/household): seen now, on this browser. */
  member: { now: 'Maintenant', thisBrowser: 'Ce navigateur' },
  /** The sections: rail entries and the tab's titles. */
  nav: {
    home: 'Accueil',
    films: 'Films',
    series: 'Séries',
    search: 'Recherche',
    tv: 'TV en direct',
    music: 'Musique',
    myLibrary: 'Ma bibliothèque',
    downloads: 'Téléchargements',
    myList: 'Ma liste',
    history: 'Historique',
    account: 'Compte',
    login: 'Connexion',
    invite: 'Invitation',
    welcome: 'Bienvenue',
    /** The management console, as a whole. */
    admin: 'Gestion du serveur',
    /** « Tâches · Gestion », a console page's tab title. */
    adminPage: (page: string) => `${page} · Gestion`,
    overview: 'Vue d’ensemble',
    sessions: 'Lectures en cours',
    libraries: 'Bibliothèques',
    identify: 'À identifier',
    jobs: 'Tâches',
    users: 'Utilisateurs',
    server: 'Serveur',
    modules: 'Modules',
  },
  /** The side rail. */
  rail: {
    toCheck: 'à vérifier',
    backToApp: 'Retour à ProtoFlix',
    search: 'Rechercher (raccourci /)',
    searchAdmin: 'Rechercher dans la gestion',
    main: 'Navigation principale',
    notifications: 'Notifications',
    notificationsUnread: (n: number) => `Notifications (${n} non lues)`,
    profile: 'Profil',
    profileOf: (name: string) => `Profil : ${name}`,
    profileMenu: 'Menu du profil',
  },
  skipToContent: 'Aller au contenu',
  logo: {
    collapse: 'Replier le menu',
    expand: 'Déplier le menu',
    home: 'ProtoFlix — accueil',
  },
  notifications: {
    title: 'Notifications',
    readAll: 'Tout marquer comme lu',
    filter: 'Filtrer les notifications',
    all: 'Toutes',
    unread: 'Non lues',
    today: 'Aujourd’hui',
    earlier: 'Plus tôt',
    markRead: (title: string) => `Marquer « ${title} » comme lue`,
    emptyTitle: 'Vous êtes à jour.',
    emptyText: 'Les nouveaux épisodes et ajouts à la bibliothèque apparaîtront ici.',
  },
  userMenu: {
    links: 'Liens entre serveurs',
    account: 'Mon compte',
    connectTv: 'Connecter une TV',
    playback: 'Préférences de lecture',
    /** « VO · Sous-titres français »: the subtitle label comes capitalised. */
    playbackDetail: (audio: string, subtitles: string) => `${audio} · Sous-titres ${subtitles.toLowerCase()}`,
    original: 'VO',
    child: 'contenus adaptés',
    autoplay: 'Épisode suivant automatique',
    autoplayOn: 'Enchaîne après le générique',
    autoplayOff: 'Désactivé',
    switchAccount: 'Changer de compte',
    switchHint: 'Reste mémorisé sur cet appareil',
    signOut: 'Se déconnecter',
  },
  backHome: 'Retour à l’accueil',
  browseFilms: 'Parcourir les films',
  /** A page that broke while rendering. */
  error: {
    title: 'Cette page s’est arrêtée en cours de route.',
    text: 'Rien n’est perdu : vos bibliothèques et vos positions de lecture sont sur le serveur. Rechargez la page, ou repartez de l’accueil.',
    reload: 'Recharger',
    hideDetail: 'Masquer le détail',
    showDetail: 'Détail technique',
  },
  notFound: {
    pageTitle: 'Page introuvable',
    title: 'Cette scène a été coupée au montage.',
    text: 'La page demandée n’existe pas, ou plus. Le reste de la bibliothèque est toujours là.',
  },
  /** No server answers, in a build without the demo. */
  unreachable: {
    title: 'Le serveur ne répond pas',
    text: 'ProtoFlix n’arrive pas à joindre son serveur. Vérifiez qu’il est démarré et que cet appareil est sur le même réseau.',
    auto: 'Cette page réessaie toute seule toutes les 5 secondes : un serveur qui démarre ou redémarre revient tout seul ici.',
  },
  /** The public demo of protoflix.club/essayer/ (VITE_DEMO=open): its bar, on every page. */
  openDemo: {
    label: 'Démonstration',
    what: 'La vraie interface, sans serveur : les titres sont des films libres, les comptes et les chiffres sont inventés.',
    credit: 'Films : Blender Foundation, sous licence Creative Commons Attribution.',
    install: 'Installer ProtoFlix',
    site: 'Retour au site',
    hide: 'Masquer',
    show: 'Démonstration',
  },
}

export default shell
