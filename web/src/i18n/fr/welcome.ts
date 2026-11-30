/*
 * Interface text: the welcome of friends and family (ADR 0040). Read only where
 * the module is on, so it travels with its feature (features/welcome/text.ts),
 * not in the first load. en/welcome.ts must say the same keys.
 */
const welcome = {
  // The administrator's side: sharing an invitation.
  share: 'Partager',
  shareTitle: 'Envoyer l’invitation',
  shareLead: 'Envoyez ce message, ou faites scanner le QR code avec le téléphone de la personne.',
  copyMessage: 'Copier le message',
  copyLink: 'Copier le lien',
  copied: 'Copié',
  qrLabel: 'QR code du lien d’invitation',
  message: (from: string, word: string, link: string) =>
    `${from} t’invite sur ProtoFlix pour regarder films et séries.${word ? `\n\n${word}` : ''}\n\nCrée ton compte ici : ${link}`,
  linkOnce: 'Le lien n’est montré qu’à sa création : gardez ce message ou envoyez-le maintenant.',
  speedOf: (rate: string, where: string) => `${rate} ${where}`,
  remote: 'à distance',
  local: 'à la maison',
  // The guest's side.
  invitedBy: 'Un mot de la personne qui vous invite',
  title: 'Bienvenue !',
  lead: 'Deux minutes pour que tout marche bien : on mesure votre connexion, puis on installe ProtoFlix sur l’appareil de votre choix.',
  speed: {
    title: 'Votre connexion',
    start: 'Mesurer ma connexion',
    again: 'Mesurer à nouveau',
    running: 'Mesure en cours…',
    failed: 'La mesure n’a pas abouti. Vérifiez votre connexion, puis réessayez.',
    result: (rate: string, ms: string) => `${rate}, temps de réponse ${ms}`,
    verdict: {
      uhd: 'Parfait : la 4K passe sans souci.',
      fhd: 'Très bien : la Full HD (1080p) passe sans souci.',
      hd: 'Bien : la HD (720p) passe ; la Full HD peut attendre un peu.',
      low: 'Juste : ProtoFlix baissera la qualité pour que la lecture reste fluide.',
    },
    kept: 'Le résultat est envoyé à la personne qui vous invite, pour qu’elle règle au mieux votre qualité.',
  },
  devices: {
    title: 'Sur quel appareil regarder ?',
    label: 'Choisir un appareil',
    tv: 'TV Android',
    phone: 'Téléphone Android',
    computer: 'Ordinateur',
    other: 'Autre TV, iPhone, iPad',
  },
  address: 'Adresse du serveur',
  copyAddress: 'Copier l’adresse',
  guide: {
    tv: [
      'Sur la TV, installez l’application ProtoFlix : téléchargez-la ci-dessous sur une clé USB, ou depuis le navigateur de la TV.',
      'Ouvrez l’application : elle trouve le serveur toute seule à la maison. Ailleurs, entrez l’adresse ci-dessus.',
      'La TV affiche un code : ouvrez la page Associer un appareil sur votre téléphone ou ordinateur, et entrez-le.',
    ],
    phone: [
      'Téléchargez l’application ProtoFlix ci-dessous et installez-la (Android demande d’autoriser l’installation).',
      'Ouvrez-la, puis connectez-vous avec votre adresse e-mail et votre mot de passe.',
      'Ou, plus vite : sur un ordinateur déjà connecté, ouvrez votre compte et scannez le QR code de connexion.',
    ],
    computer: ['Rien à installer : ProtoFlix se regarde dans le navigateur.', 'Gardez cette adresse dans vos favoris pour revenir.'],
    other: [
      'Sur un iPhone, un iPad ou une TV sans Android, ouvrez ProtoFlix dans le navigateur, à l’adresse ci-dessus.',
      'Pour la TV du salon, un boîtier Android TV ou un Chromecast avec Google TV fait l’affaire, avec l’application ProtoFlix.',
    ],
  },
  downloadTv: 'Télécharger l’application TV',
  downloadPhone: 'Télécharger l’application',
  pair: 'Associer un appareil',
  done: 'C’est parti',
}

export default welcome
