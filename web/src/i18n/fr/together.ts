/*
 * Interface text: synced playback (ADR 0064). Read only where the module is
 * on, so it travels with its feature (features/together/text.ts), not in the
 * first load. en/together.ts must say the same keys.
 */
const together = {
  title: 'Regarder ensemble',
  lead: 'Ouvrez un salon : vos proches le rejoignent avec le code ou le lien, depuis leur compte et leur appareil. Pause, saut et reprise valent pour tous.',
  open: 'Ouvrir un salon',
  opening: 'Ouverture du salon…',
  code: 'Code du salon',
  copyLink: 'Copier le lien',
  copied: 'Lien copié',
  members: 'Dans le salon',
  you: 'vous',
  creator: 'a ouvert le salon',
  loading: 'charge…',
  waiting: (names: string) => `On attend ${names}…`,
  leave: 'Quitter le salon',
  speedOff: 'La vitesse de lecture reste normale dans un salon.',
  failed: 'Le salon n’a pas pu s’ouvrir.',
  off: 'La lecture synchronisée est éteinte : un administrateur l’allume dans Modules.',
  notice: {
    paused: (who: string) => `${who} a mis en pause`,
    played: (who: string) => `${who} a relancé la lecture`,
    seeked: (who: string, at: string) => `${who} est allé à ${at}`,
    item: (who: string) => `${who} passe à la suite`,
    joined: (who: string) => `${who} a rejoint le salon`,
    left: (who: string) => `${who} a quitté le salon`,
    waiting: (names: string) => `On attend ${names}`,
    ready: 'Tout le monde est prêt',
  },
  join: {
    title: 'Rejoindre un salon',
    lead: 'Entrez le code que vous a donné la personne qui a ouvert le salon.',
    label: 'Code du salon',
    submit: 'Rejoindre',
    joining: 'Entrée dans le salon…',
    notFound: 'Aucun salon avec ce code, ou vous n’avez pas accès à ce titre.',
    full: 'Ce salon est complet : 16 appareils au plus.',
    rate: 'Trop d’essais : réessayez dans une minute.',
    failed: 'Le salon n’a pas pu être rejoint.',
  },
  list: (names: string[]) => (names.length <= 1 ? names.join('') : `${names.slice(0, -1).join(', ')} et ${names[names.length - 1]}`),
}

export default together
