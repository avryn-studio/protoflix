/*
 * Interface text: the playback doctor (ADR 0040). Read only where the module
 * is on, so it travels with its feature (features/doctor/text.ts), not in the
 * first load. en/doctor.ts must say the same keys.
 */
const doctor = {
  ask: 'Pourquoi ça saccade ?',
  askAdmin: 'Diagnostic',
  title: 'Docteur de lecture',
  reading: 'Examen de la lecture…',
  again: 'Examiner à nouveau',
  failed: 'Le diagnostic n’a pas pu être fait.',
  verdict: {
    smooth: 'La lecture est fluide.',
    stalled: (n: number, total: string) => (n === 1 ? `Une attente pendant la lecture (${total}).` : `${n} attentes pendant la lecture (${total} en tout).`),
    unknown: 'Pas encore assez de mesures : regardez une minute, puis examinez à nouveau.',
  },
  nothing: 'Rien à signaler : le fichier est lu sans conversion lourde.',
  cause: {
    network: 'Réseau',
    server: 'Serveur',
    client: 'Appareil',
    file: 'Fichier',
    settings: 'Réglages',
  },
  severity: {
    info: 'Bon à savoir',
    warning: 'À surveiller',
    problem: 'Problème',
  },
  finding: {
    network_too_slow: (got: string, need: string) =>
      need
        ? `La connexion est descendue à ${got}, sous les ${need} que demande cette qualité.`
        : `La connexion est descendue à ${got}, trop peu pour cette qualité.`,
    server_too_slow: 'Le serveur ne convertissait pas assez vite : le lecteur a attendu des images pas encore prêtes.',
    device_struggles: 'Le réseau et le serveur suivaient : c’est l’appareil qui a peiné à lire.',
    hardware_gave_way: 'L’accélération matérielle a lâché pendant la lecture : le processeur a pris le relais, plus lentement.',
    chain_busy: (chain: string, reason: string) =>
      reason === 'cards_full_hybrid'
        ? `Les cartes étaient pleines : la lecture a été décodée par le processeur, puis encodée par ${chain}.`
        : reason === 'cards_full_processor'
          ? 'Les cartes étaient pleines : la lecture a été convertie par le processeur seul.'
          : `La carte la mieux placée pour cette lecture était pleine : elle est passée par ${chain}.`,
    /** What the player said failed (client_error): its code, then its own words. */
    client_error: (error: string, detail: string) => {
      const what =
        error === 'decoder_failed'
          ? 'Le décodeur vidéo de l’appareil a échoué'
          : error === 'audio_failed'
            ? 'L’appareil n’a pas pu lire le son'
            : error === 'no_picture'
              ? 'L’appareil recevait la vidéo sans afficher d’image'
              : 'Le lecteur de l’appareil a signalé une erreur'
      return detail ? `${what} (${detail}).` : `${what}.`
    },
  },
  fix: {
    lower_quality_or_move_closer: 'Baissez la qualité, ou rapprochez-vous du routeur (un câble fait encore mieux).',
    lower_quality_remote: 'À distance, le débit montant de la box du serveur limite : baissez la qualité.',
    enable_hardware_or_direct_play: 'Activez l’accélération matérielle du serveur, ou lisez sur un appareil qui lit ce fichier tel quel.',
    server_busy: 'Le serveur était occupé ailleurs : d’autres lectures ou une analyse en cours.',
    restart_or_other_device: 'Relancez l’application, ou essayez un autre appareil.',
    check_hardware_acceleration: 'Vérifiez l’accélération matérielle dans Serveur, puis relancez la lecture.',
    device_cannot_read: 'Un appareil qui lit ce format éviterait la conversion.',
    quality_choice: 'Une qualité plus haute est possible si la connexion le permet.',
    account_limit: 'Une limite fixée pour ce compte : un administrateur peut la changer.',
    pick_text_subtitles: 'Des sous-titres en texte (SRT) éviteraient de les incruster dans l’image.',
  },
  measures: {
    title: 'Mesures',
    throughput: 'Débit reçu',
    throughputValue: (min: string, avg: string) => `${min} au plus bas, ${avg} en moyenne`,
    needed: 'Débit demandé',
    buffer: 'Réserve la plus basse',
    speed: 'Vitesse de conversion',
    speedValue: (min: string, avg: string) => `×${min} au plus bas, ×${avg} en moyenne`,
    samples: 'Mesures',
  },
  live: 'En cours',
  off: 'Le Docteur de lecture est éteint : un administrateur l’allume dans Modules.',
}

export default doctor
