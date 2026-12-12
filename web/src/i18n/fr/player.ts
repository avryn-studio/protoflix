/* Interface text: player. French is the reference; en/player.ts must say the same keys. */

const player = {
  /** PlayerPage: a title that cannot be played. */
  missing: 'Ce titre n’est pas disponible.',
  backHome: 'Retour à l’accueil',
  /** « S2 · Ép. 3 · Chapitre 11 », under the title. */
  episodeLine: (season: number, episode: number, title: string) => `S${season} · Ép. ${episode} · ${title}`,

  /** The demo's qualities (playback.ts). The label keeps « résolution · débit ». */
  demoQualities: {
    original: { label: 'Original', detail: 'Fichier d’origine, sans réencodage vidéo' },
    '1080-20': { label: '1080p · 20 Mb/s', detail: 'Réencodé par le serveur' },
    '1080-8': { label: '1080p · 8 Mb/s', detail: 'Réencodé par le serveur' },
    '720-4': { label: '720p · 4 Mb/s', detail: 'Pour une connexion lente' },
  },
  /** The server's qualities (serverPlayback.ts). */
  serverQualities: {
    auto: { label: 'Automatique', detail: 'Le fichier tel quel quand l’appareil le lit, sinon la meilleure conversion' },
    original: { label: 'Original', detail: 'Jamais réduit : converti seulement si le navigateur ne le lit pas' },
    '1080p': { label: '1080p', detail: 'Réencodé par le serveur' },
    '720p': { label: '720p', detail: 'Pour une connexion moyenne' },
    '480p': { label: '480p', detail: 'Pour une connexion lente' },
  },
  /** The automatic quality changing during playback (ADR 0026). */
  adaptive: {
    slow: 'Connexion plus lente',
    stalls: 'Lecture saccadée',
    down: (why: string, to: string) => `${why} : qualité réduite à ${to}`,
    downPlain: (why: string) => `${why} : qualité réduite`,
    up: (to: string) => `Connexion meilleure : qualité remontée à ${to}`,
    upOriginal: 'Connexion meilleure : retour au fichier d’origine',
    now: (to: string) => `En ce moment ${to}, selon votre connexion`,
    nowReduced: 'Réduite en ce moment, selon votre connexion',
  },

  /** The playback plan, as the info panel shows it. */
  plan: {
    modes: { direct_play: 'Lecture directe', remux: 'Remux', transcode: 'Transcodage' },
    /** The pill at the top of the player, in the title page's words. */
    seal: { original: 'Original', sound: 'Son converti', converted: 'Converti' },
    softwareFallback: 'Le matériel du serveur n’a pas pu convertir cette vidéo : son processeur a pris le relais, plus lentement.',
    audioTranscode: 'Transcodage audio',
    preparing: 'Préparation',
    preparingReason: 'Le serveur choisit comment lire ce fichier sur ce navigateur.',
    directReason: 'Le fichier convient tel quel à ce navigateur : il est lu sans aucune transformation.',
    remuxReason: 'Le navigateur ne lit pas le conteneur MKV : les pistes sont placées dans un flux compatible (remux).',
    audioReason: (codec: string) => `${codec} n’est pas décodé par le navigateur : l’audio est converti en AAC 5.1.`,
    qualityReason: 'Qualité réduite à votre demande : la vidéo est réencodée.',
    hdrReason: 'Le HDR est converti en SDR (tone mapping) pendant le réencodage.',
    copy: 'Copie du flux d’origine',
    video: 'Vidéo',
    audio: 'Audio',
    channels: (n: number) => `${n} canaux`,
    /** A conversion's target rate, « 8,5 Mb/s » given. */
    target: (rate: string) => `cible ${rate}`,
    fileBitrate: 'Débit du fichier',
    software: 'Logiciel (libx264)',
    hardware: 'Carte graphique ou puce vidéo',
  },

  /** Chapters: the demo's, and the name of a server chapter without a title (chapter). */
  chapters: {
    recap: 'Précédemment',
    opening: 'Générique d’ouverture',
    episode: 'Épisode',
    credits: 'Générique de fin',
    chapter: (n: number) => `Chapitre ${n}`,
  },

  /** What the engine reports. */
  engine: {
    failed: 'Le navigateur n’a pas pu lire ce flux.',
    notBurnt: 'Le serveur n’a pas incrusté ces sous-titres.',
  },

  /** The player's view (PlayerView). */
  view: {
    offerSub: (label: string) => `Sous-titres « ${label} » disponibles dans Audio et sous-titres : la vidéo sera réencodée pour les afficher.`,
    serverBehind: 'Le serveur ne convertit pas assez vite : la lecture attend qu’il rattrape.',
    lowered: (height: number) => `Définition réduite (${height}p) pour éviter les pauses`,
    audio: (name: string) => `Audio : ${name}`,
    backToSource: 'Retour au flux d’origine…',
    convertingAudio: 'Conversion de la piste audio…',
    subsOff: 'Sous-titres désactivés',
    subs: (label: string) => `Sous-titres : ${label}`,
    burning: 'Incrustation des sous-titres…',
    notBurnt: (why: string) => `Sous-titres non incrustés : ${why}`,
    unchanged: (why: string) => `Sous-titres inchangés : ${why}`,
    subsUnavailable: 'Ces sous-titres ne sont pas disponibles dans cette lecture',
    quality: (label: string) => `Qualité : ${label}`,
    backToOriginal: 'Retour au fichier d’origine…',
    reencoding: 'Le serveur réencode le flux…',
    normalSpeed: 'Vitesse normale',
    speed: (x: string) => `Vitesse ×${x}`,
    serverPreparing: 'Le serveur prépare la lecture…',
    backToTitle: 'Retour au titre',
    backTo: (title: string) => `Retour à ${title}`,
    downloading: (percent: number) => `Téléchargement en cours · ${percent} % disponible`,
    skipIntro: 'Passer le générique',
    play: 'Lecture',
    pause: 'Pause',
    back10: 'Reculer de 10 secondes',
    forward10: 'Avancer de 10 secondes',
    mute: 'Couper le son',
    unmute: 'Rétablir le son',
    volume: 'Volume',
    endsAt: (time: string) => `Fin à ${time}`,
    nextEpisode: 'Épisode suivant',
    episodes: 'Épisodes',
    tracks: 'Audio et sous-titres',
    qualitySpeed: 'Qualité et vitesse',
    info: 'Informations de lecture',
    fullscreen: 'Plein écran',
    exitFullscreen: 'Quitter le plein écran',
  },

  /** The settings sheet (panels). */
  /** « Toujours utiliser cette langue »: the track picked by hand becomes the account's first choice. */
  keep: {
    action: 'Toujours utiliser cette langue',
    audioLabel: (language: string) => `Toujours utiliser le son en ${language.toLocaleLowerCase('fr')}`,
    subtitlesLabel: (language: string) => `Toujours afficher les sous-titres en ${language.toLocaleLowerCase('fr')}`,
    done: 'Gardée pour les prochaines lectures',
  },
  sheet: {
    label: 'Réglages de lecture',
    tabs: { tracks: 'Audio et sous-titres', quality: 'Qualité et vitesse', chapters: 'Chapitres', info: 'Lecture' },
    /** A chapter in the list: « Chapitre 4, à 12:40 ». */
    chapterAt: (name: string, time: string) => `${name}, à ${time}`,
    audio: 'Audio',
    subtitles: 'Sous-titres',
    off: 'Désactivés',
    audioConverted: (output: string) => `Cette piste audio est convertie pour ce navigateur (${output}).`,
    look: 'Apparence des sous-titres',
    preview: 'Aperçu des sous-titres',
    size: 'Taille',
    sizeLabel: 'Taille des sous-titres',
    background: 'Fond derrière le texte',
    remembered: 'Mémorisé pour tous vos titres.',
    quality: 'Qualité',
    speed: 'Vitesse',
    normal: 'Normale',
    plan: 'Plan de lecture',
    video: 'Vidéo',
    kept: 'Conservé',
    converted: 'Converti',
    bitrate: 'Débit',
    client: 'Client',
    browser: 'Navigateur web',
    encoder: 'Encodeur',
  },

  /** Overlays: pause screen, credits, end screen. */
  overlays: {
    watching: 'Vous regardez',
    remainingEndsAt: (remaining: string, time: string) => `${remaining} · fin à ${time}`,
    watchCredits: 'Regarder le générique',
    nextIn: (seconds: number) => `Épisode suivant dans ${seconds} s`,
    nextEpisode: 'Épisode suivant',
    episodeShort: (season: number, episode: number) => `S${season} · Ép. ${episode}`,
    playNow: 'Lire maintenant',
    finished: 'Lecture terminée',
    replay: 'Revoir',
    backToPage: 'Revenir à la fiche',
  },

  /** The episodes drawer. */
  episodes: {
    title: 'Épisodes',
    close: 'Fermer la liste des épisodes',
    seasons: 'Saisons',
    season: (n: number) => `Saison ${n}`,
    current: 'En cours',
    watched: 'Vu',
    begun: 'Reprendre',
  },

  /** The timeline. */
  scrubber: {
    position: 'Position',
    valueText: (at: string, of: string) => `${at} sur ${of}`,
    seekingTo: (time: string) => `Vers ${time}…`,
  },

  /** The keyboard shortcuts dialog. */
  shortcuts: {
    title: 'Raccourcis clavier',
    or: 'ou',
    groups: { playback: 'Lecture', sound: 'Son et image', panels: 'Panneaux' },
    keys: { space: 'Espace', escape: 'Échap' },
    playPause: 'Lecture / pause',
    back10: 'Reculer de 10 s',
    forward10: 'Avancer de 10 s',
    nextEpisode: 'Épisode suivant',
    volume: 'Volume',
    mute: 'Couper le son',
    fullscreen: 'Plein écran',
    subtitles: 'Sous-titres français / désactivés',
    info: 'Informations de lecture',
    help: 'Ces raccourcis',
    closePanel: 'Fermer le panneau',
  },

  /** The music mini player at the bottom of every page. */
  mini: {
    label: 'Lecteur audio',
    play: 'Lecture',
    pause: 'Pause',
    position: 'Position dans le morceau',
    valueText: (at: string, of: string) => `${at} sur ${of}`,
    volume: 'Volume',
    volumeText: (percent: number) => `${percent} %`,
    close: 'Fermer le lecteur',
    shuffle: 'Lecture aléatoire',
    repeat: { off: 'Répéter : non', all: 'Répéter : tout', one: 'Répéter : ce titre' },
    autoplay: 'Lecture auto : la radio suit',
    like: "J'aime",
    unlike: "Je n'aime plus",
    notThis: 'Pas ce titre',
  },

  /** The server's music queue, seen and edited (ADR 0057, lot 3). */
  queue: {
    open: "File d'attente",
    title: "File d'attente",
    close: 'Fermer la file',
    none: 'Rien ne joue depuis la file du serveur.',
    now: 'En cours',
    end: "Rien ne suit : la musique s'arrêtera après ce titre.",
    coming: 'À venir',
    endRadio: "Rien ne suit pour l'instant : la radio arrive.",
    parts: {
      next_up: 'À suivre',
      context: 'Ce que vous avez lancé',
      contextOf: (what: string) => `De « ${what} »`,
      auto: 'La radio',
      offline: 'Sur cet appareil',
    },
    clear: 'Vider la suite',
    up: (title: string) => `Monter « ${title} »`,
    down: (title: string) => `Descendre « ${title} »`,
    remove: (title: string) => `Retirer « ${title} »`,
    playNext: (title: string) => `Lire « ${title} » ensuite`,
    queued: (title: string) => `À suivre : ${title}`,
    devices: 'Vos autres appareils',
    otherDevice: 'Un autre appareil',
    nothingThere: 'Rien en cours',
    resumeHere: 'Reprendre ici',
    playThere: 'Écouter là-bas',
    sentTo: (name: string) => `La musique continue sur ${name}`,
    transferFailed: "La musique n'a pas pu changer d'appareil.",
    resumeFrom: (title: string, device: string) => `Reprendre « ${title} » (${device})`,
  },

  /** The sleep timer of the music (lot 5). */
  sleep: {
    off: 'Minuterie : non',
    left: (min: number) => `Arrêt dans ${min} min`,
    endOfSong: 'Arrêt à la fin du titre',
    next: (s: number | 'song' | null) => (s === null ? 'Appuyer pour arrêter la minuterie' : s === 'song' ? 'Appuyer pour arrêter à la fin du titre' : `Appuyer pour arrêter dans ${s} min`),
    leftShort: (min: number) => `${min} min`,
    endShort: 'fin du titre',
  },

  /** The words of the song playing (lot 6). */
  lyrics: {
    open: 'Paroles',
    title: 'Paroles',
    close: 'Fermer les paroles',
    loading: 'Chargement des paroles…',
    none: "Pas de paroles pour ce titre. Posez un fichier .lrc (synchronisé) ou .txt du même nom à côté du morceau.",
    failed: "Les paroles n'ont pas pu être lues.",
    notHere: 'Pas de paroles pour ce titre.',
    fromYouTube: (by?: string) => (by ? `Paroles de YouTube Music, fournies par ${by}` : 'Paroles de YouTube Music'),
  },

  /** The mixes of the day on the music page (lot 6). */
  mixes: {
    title: 'Mixes du jour',
    name: (n: number) => `Mix du jour ${n}`,
    badge: (n: number) => `Mix ${n}`,
    seed: (artist: string) => `${artist} et ses voisins`,
    play: (n: number, artist: string) => `Écouter le mix du jour ${n}, autour de ${artist}`,
    failed: "Ce mix n'a pas pu démarrer.",
  },
}

export default player
