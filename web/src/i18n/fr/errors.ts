/* Interface text: errors (api/errors.ts). French is the reference; en/errors.ts must say the same keys. */
const errors = {
  /** Not an answer from the server (network, bug). */
  noAnswer: 'Le serveur n’a pas répondu.',
  /** An unknown code: never the server's raw text. */
  refused: 'Le serveur a refusé la demande.',
  /** A server error's text, then its reference for the admin (ADR 0053). */
  withReference: (text: string, ref: string) => `${text} Référence : ${ref}`,

  /* The client's own failures (lib/api.ts). */
  api: {
    network: 'Le serveur ne répond pas.',
    status: (status: number) => `Erreur ${status}`,
    notJson: 'Réponse inattendue du serveur.',
  },

  /** Meaningful wherever they come from, by server code. */
  shared: {
    network: 'Le serveur ne répond pas.',
    rateLimited: (minutes: number) => `Trop de tentatives. Réessayez dans ${minutes} min.`,
    unauthenticated: 'Votre session a expiré : reconnectez-vous.',
    forbidden: 'Ce compte n’a pas le droit de faire cela.',
    notFound: 'Introuvable : l’élément a peut-être été supprimé.',
    csrfRejected: 'La page a expiré : rechargez-la puis recommencez.',
    moduleDisabled: 'Ce module est désactivé dans la gestion du serveur.',
    remoteAccessDenied: 'Possible uniquement depuis le réseau de la maison.',
    httpsRequired: 'Hors de la maison, un mot de passe ne passe qu’en HTTPS : ouvrez ce serveur par son adresse HTTPS, ou depuis le réseau de la maison (un VPN suffit). Son administrateur peut aussi l’autoriser en HTTP simple.',
    lastAdmin: 'C’est le dernier administrateur actif : il ne peut pas perdre ce rôle ni être désactivé.',
    resourcesExhausted: 'Le serveur est occupé. Réessayez dans un instant.',
    sessionLimitReached: 'Trop de lectures en même temps sur ce compte : arrêtez-en une.',
    moduleUnavailable: 'Ce module ne peut pas fonctionner sur ce serveur.',
    passwordRequired: 'Entrez votre mot de passe pour confirmer.',
    confirmationRequired: 'Cette action doit être confirmée.',
    storageOffline: 'Le disque concerné est hors ligne.',
    libraryReadOnly: 'Le serveur n’a pas le droit d’écrire dans le dossier de cette bibliothèque. Un administrateur peut le lui ouvrir (sur Linux : ReadWritePaths= dans un complément de l’unité systemd, voir le guide).',
    unavailable: 'Le service est momentanément indisponible.',
    internal: 'Le serveur a rencontré une erreur. Réessayez ; si elle revient, consultez ses journaux.',
    badRequest: 'Demande mal formée : rechargez la page.',
  },

  /** The identity service's field texts, said for a person. */
  fields: {
    passwordTooShort: 'Le mot de passe doit faire 8 caractères au moins.',
    passwordTooCommon: 'Mot de passe trop courant ou trop facile à deviner : choisissez-en un autre.',
  },

  accounts: {
    invalidCredentials: 'Mot de passe incorrect.',
    emailTaken: 'Un compte utilise déjà cette adresse e-mail.',
    invitationExpired: 'Cette invitation a expiré ou a déjà servi.',
    quickCodeNotAllowed: 'Le code rapide n’est pas autorisé pour ce compte.',
    invalidField: 'Un champ n’est pas valide : vérifiez la saisie.',
  },
  browse: {
    forbidden: 'Zone protégée : ProtoFlix n’ouvre pas ce dossier.',
    permissionDenied: 'Le compte du serveur n’a pas le droit d’ouvrir ce dossier.',
    notFound: 'Ce dossier n’existe pas ou plus.',
    invalidPath: 'Ce chemin n’est pas valide : indiquez un chemin complet.',
  },
  libraries: {
    invalidSource: 'Ce dossier ne peut pas servir de source : vérifiez le chemin.',
    lastSource: 'Une bibliothèque garde au moins un dossier : supprimez plutôt la bibliothèque.',
    nameTaken: 'Une bibliothèque porte déjà ce nom.',
  },
  downloads: {
    moduleDisabled: 'Le module Téléchargements est désactivé.',
    forbidden: 'Les téléchargements ne sont pas autorisés pour ce compte.',
    destinationNotAllowed: 'Cette bibliothèque n’accepte pas les téléchargements : choisissez-en une autre, ou demandez à l’administrateur de l’ouvrir.',
    debridRouteDisabled: 'L’administrateur a coupé le passage par Mega-Debrid pour ce type de lien.',
    tooMany: 'Trop de téléchargements en attente : laissez-en se terminer avant d’en ajouter.',
    linkForbidden: 'Ce lien n’est pas autorisé par le serveur.',
    torrentsUnavailable: 'Les torrents passent par Mega-Debrid, par le module BitTorrent ou par un client de téléchargement : activez l’un de ces modules.',
    searchUnavailable: 'Aucun module de recherche n’est activé.',
    searchFailed: 'Le module de recherche ne répond pas.',
    searchResultGone: 'Ce résultat n’est plus connu du serveur : relancez la recherche.',
    torrentFileUnavailable: (why: string) => `Le fichier .torrent n’a pas pu être récupéré. ${why}`,
    torrentFileUnreadable: 'Ce fichier .torrent est illisible.',
    debridNotLinked: 'Aucun compte Mega-Debrid lié, ou module Mega-Debrid désactivé.',
    debridBadCredentials: 'Identifiant ou mot de passe Mega-Debrid refusé.',
    debridNotPremium: 'Ce compte Mega-Debrid n’est pas premium : seuls les comptes premium fonctionnent.',
    debridTokenExpired: 'La session Mega-Debrid a expiré : reliez le compte à nouveau.',
    /** Mega-Debrid's own wording, said as such. */
    debridSays: (message: string) => `Mega-Debrid indique : ${message}`,
    debridRefused: 'Mega-Debrid a refusé la demande.',
    debridUnavailable: 'Mega-Debrid ne répond pas. Réessayez plus tard.',
    invalidLink: 'Lien non valide : collez un lien http(s) ou un lien magnet.',
    notFound: 'Bibliothèque ou téléchargement introuvable.',
  },
  playback: {
    transcoderUnavailable: 'Ce fichier doit être converti pour ce navigateur, mais le moteur de conversion du serveur est indisponible.',
    hdrTonemapUnavailable:
      'Ce film est en HDR et ce navigateur ne sait pas l’afficher. La conversion des couleurs n’existe pas encore : ProtoFlix préfère ne pas montrer des couleurs fausses.',
    resourcesExhausted: 'Le serveur est occupé par d’autres conversions. Réessayez dans un instant.',
    analysisPending: 'Le fichier est encore en cours d’analyse par le serveur. Réessayez dans quelques secondes.',
    storageOffline: 'Le disque qui contient ce titre est hors ligne.',
    mediaUnavailable: 'Ce fichier est introuvable sur le serveur.',
    mediaUnreadable: 'Ce fichier est illisible sur le serveur.',
    noCompatiblePlan: 'Aucune façon de lire ce fichier sur ce navigateur n’a été trouvée.',
    transcodeFailed: 'La conversion a échoué sur le serveur.',
    sessionEnded: 'La lecture s’est interrompue : elle reprend.',
    sessionStopped: 'Un administrateur a arrêté cette lecture.',
  },
  catalog: {
    moduleDisabled: 'Aucun fournisseur de métadonnées n’est activé : activez TMDB dans Gestion, Bibliothèques, Sources de métadonnées.',
    providerUnavailable: 'Le fournisseur de métadonnées ne répond pas. Réessayez dans un instant.',
    rejected: 'Le serveur a refusé ce choix : œuvre pas encore identifiée, ou image inconnue.',
    notFound: 'Cette œuvre n’existe plus sur le serveur.',
  },
  modules: {
    dependency: 'Ce module en demande un autre : activez-le d’abord.',
    invalidValue: 'Une valeur n’est pas acceptée pour ce réglage.',
    busy: 'Une autre opération sur les modules est en cours.',
    capabilitiesChanged: 'Ce module a changé depuis que vous l’avez lu : relancez une recherche et relisez-le.',
    riskNotAccepted: 'Ce module n’est pas officiel : il faut accepter le risque.',
    idTaken: 'Un autre module porte déjà cet identifiant.',
    otherSource: 'Ce module a été installé depuis une autre source.',
    downgrade: 'Cette version est plus ancienne qu’une version déjà installée.',
    noPrevious: 'Il n’y a pas de version précédente.',
    unknownKey: 'Ce fichier est signé par une clé que ce serveur ne connaît pas.',
    refused: (why: string) => `Module refusé : ${why}`,
    noPlatform: 'Ce module n’existe pas pour cette machine.',
    unreachable: 'Le dépôt ne répond pas ou ses informations ne sont plus valables.',
    rolledBack: (why: string) => `La mise à jour n’a pas fonctionné, la version précédente a repris. ${why}`,
    tooManySources: 'Il y a trop de sources.',
    dataTooLarge: 'Les données de ce module sont trop volumineuses pour en garder une copie. Libérez de la place, ou effacez le module.',
  },

  /** Why the server refuses a folder (FolderReason). */
  folders: {
    relativePath: 'Indiquez un chemin complet, depuis la racine du disque.',
    wholeDrive: 'Un disque entier ne peut pas être une bibliothèque : ouvrez-le et choisissez un dossier.',
    systemFolder: 'Dossier système : ProtoFlix ne l’utilise pas.',
    dataDirectory: 'Contient les données de ProtoFlix lui-même.',
    overlapsSource: 'Déjà couvert par une bibliothèque (ce dossier, un parent ou un sous-dossier).',
    overlapsRequest: 'Ces dossiers se chevauchent.',
    unavailable: 'Dossier introuvable : le disque ou le partage est-il branché ?',
    permissionDenied: 'Le compte du serveur n’a pas le droit de lire ce dossier.',
    ioError: 'Le dossier renvoie des erreurs de lecture (disque fatigué ?).',
    invalidPath: 'Ce chemin n’est pas utilisable.',
    other: 'Ce dossier ne peut pas être utilisé.',
  },

  /** Why a download failed (ApiDownload.error). */
  downloadFailures: {
    uploadWaiting: 'Envoi interrompu : redéposez les mêmes fichiers pour reprendre.',
    linkDead: 'Le lien ne répond plus : fichier retiré, accès refusé ou lien expiré.',
    linkRefused: "Lien refusé : il mène à une adresse privée ou locale, ou n'est pas en http(s). Un site connu qui mène à la machine elle-même est souvent bloqué par la box ou le fournisseur d'accès : pour un hébergeur (turbobit, 1fichier…), passez par le débrideur.",
    notAFile: 'Le lien mène à une page, pas à un fichier.',
    notMedia: 'Le fichier reçu n’est ni une vidéo ni un son lisible : il n’a pas été rangé.',
    tooLarge: 'Le fichier est plus gros que ce que le serveur accepte.',
    diskFull: 'Plus assez de place sur le disque de destination.',
    libraryReadOnly: 'Le serveur n’a pas le droit d’écrire dans le dossier de la bibliothèque. Un administrateur peut le lui ouvrir.',
    badLink: 'Lien non valide.',
    badPayload: 'Le site a envoyé une réponse inattendue.',
    compressedResponse: 'Le site a envoyé une réponse compressée au lieu du fichier.',
    forbidden: 'Ce compte ne peut plus télécharger vers cette bibliothèque : droit retiré, ou bibliothèque fermée aux téléchargements.',
    torrentsUnavailable: 'Les torrents passent par Mega-Debrid, par le module BitTorrent ou par un client, et aucun n’est actif.',
    moduleTooOld: 'Ce torrent demande une version plus récente du module : un administrateur peut la mettre à jour dans Gestion › Modules, puis relancez le téléchargement.',
    torrentUnreadable: 'Ce torrent est illisible : essayez un autre lien ou un autre fichier.',
    clientRefused: 'Le client de téléchargement a refusé ce torrent.',
    clientUnavailable: 'Le client de téléchargement ne répond pas.',
    clientFileMissing: 'Le client annonce un fichier absent du dossier réglé : vérifiez ce réglage.',
    clientFileRefused: 'Un fichier du client n’a pas pu être lu dans le dossier réglé.',
    moduleDisabled: 'Le module Téléchargements a été désactivé.',
    sourceUnreadable: 'Le lien enregistré ne peut plus être relu par le serveur.',
    debridNotLinked: 'Aucun compte Mega-Debrid lié.',
    debridTokenExpired: 'La session Mega-Debrid a expiré : l’administrateur doit relier le compte.',
    debridNotPremium: 'Le compte Mega-Debrid n’est plus premium.',
    debridHostBusy: 'Mega-Debrid n’a eu aucun serveur libre pour cet hébergeur pendant une journée. Réessayez plus tard.',
    failedAfterRetries: 'Le téléchargement a échoué après plusieurs essais.',
    debridRefused: 'Mega-Debrid a refusé ce lien.',
    debridNoSource: 'Mega-Debrid n’a trouvé aucune source pour ce torrent.',
    failed: 'Le téléchargement a échoué.',
    /** A passing failure: another attempt follows. */
    retrying: 'Échec passager : nouvel essai dans un instant.',
  },

  /** Why bitmap subtitles cannot be burnt into this playback (ends a sentence). */
  burn: {
    noEncoder: 'le serveur n’a pas d’encodeur vidéo pour les incruster',
    hdrVideo: 'les incruster dans une vidéo HDR n’est pas encore possible',
    noVideo: 'ce fichier n’a pas de piste vidéo où les incruster',
    other: 'le serveur ne peut pas les incruster dans cette lecture',
  },

  /**
   * Why the server's plan touches a track (PlanReason). `it`: who plays it,
   * as the subject (« Ce navigateur », « L’appareil »).
   */
  plan: {
    self: 'Ce navigateur',
    device: 'L’appareil',
    videoCodec: (it: string, codec: string) => `${it} ne lit pas la vidéo ${codec} : elle est convertie en H.264.`,
    videoProfile: (self: boolean, bitDepth: string) =>
      `Profil vidéo non pris en charge par ${self ? 'ce navigateur' : 'l’appareil'}${bitDepth ? ` (${bitDepth} bits)` : ''} : la vidéo est convertie.`,
    resolution: 'Définition au-delà de ce que l’appareil affiche : l’image est réduite.',
    hdrUnsupported: (it: string) => `${it} n’affiche pas ce HDR.`,
    hdrToneMapped: (it: string) => `${it} n’affiche pas ce HDR : le serveur le convertit en SDR, couleurs ajustées.`,
    hdrTonemapUnavailable: 'HDR que l’appareil ne peut pas afficher, et conversion des couleurs pas encore disponible.',
    fileArriving: 'Le film est encore en téléchargement : le serveur le lit au fur et à mesure.',
    notArrivedYet: (minutes: number) => `Pas encore téléchargé : lecture à ${minutes} min.`,
    interlaced: 'Vidéo entrelacée : elle est désentrelacée pour un affichage propre.',
    refusedByDevice: 'Cet appareil n’a jamais montré cette image : le serveur la convertit.',
    userPolicy: 'Qualité limitée par les droits du compte (lecture à distance).',
    bitrate: 'Débit au-delà de la limite : la vidéo est réencodée plus légère.',
    audioCodec: (it: string, codec: string) => `${it} ne lit pas le son ${codec} : il est converti en AAC.`,
    audioChannels: (it: string, max: string) => `${it} ne gère que ${max} canaux : le son est réduit.`,
    audioTrack: 'Une autre piste audio que celle par défaut est choisie : le fichier est réassemblé.',
    audioObjects: 'Le son spatial (Atmos…) est lu sans ses métadonnées.',
    container: (it: string, container: string) => `${it} n’ouvre pas les fichiers ${container} : les pistes sont copiées dans un flux compatible (remux).`,
    subtitleConverted: (codec: string) => `Sous-titres ${codec} convertis en WebVTT pour le lecteur.`,
    subtitleStyleLost: (codec: string) => `Sous-titres ${codec} convertis en WebVTT : leur mise en forme est perdue.`,
    burnIn: (codec: string) => `Sous-titres ${codec} (en image) incrustés dans la vidéo : elle est réencodée.`,
    burnInUnavailable: (codec: string, why: string) => `Sous-titres ${codec} (en image) non affichés : ${why}.`,
    subtitleNotYet: (codec: string) => `Sous-titres ${codec} (image) pas encore pris en charge.`,
    profileFallback: 'Appareil non reconnu : le profil le plus prudent est appliqué.',
    requestedQuality: (height: string) => `Qualité choisie${height ? ` (${height})` : ''} : l’image est réduite.`,
    serverLimit: (height: string) =>
      `Le serveur réduit l’image${height ? ` à ${height}` : ''} : au-delà, il ne la convertirait pas assez vite pour une lecture sans attente.`,
    serverTooSlow: (speed: string) =>
      `Le processeur du serveur ne convertira pas cette vidéo assez vite${speed ? ` (environ ${speed} fois le temps réel)` : ''} : la lecture s’arrêtera souvent pour charger.`,
    unknownReason: (code: string) => `Une autre raison, que cette version de ProtoFlix ne sait pas encore dire (${code}).`,
    /** The MP4 text subtitle format (mov_text). */
    movText: 'MP4 texte',
  },
}

export default errors
