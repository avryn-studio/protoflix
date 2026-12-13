/* The search of the downloads page, loaded with it: the first load stays light. */
const search = {
  title: 'Chercher',
  placeholder: 'Chercher dans vos indexeurs',
  submit: 'Chercher',
  searching: 'Recherche…',
  none: 'Rien trouvé.',
  pick: 'Choisir',
  failed: (names: string) => `Sans réponse : ${names}.`,
  pickThis: (title: string) => `Choisir ${title}`,
  noneHere: 'Aucun résultat avec ces filtres.',
  grabs: (n: number) => `téléchargé ${n} fois`,
  // The columns, and the same words for who cannot see them.
  cols: { health: 'Fiabilité', seeders: 'Partagent', leechers: 'Téléchargent', size: 'Taille', age: 'Ajouté' },
  set: 'Collection',
  health: { unknown: 'Sources inconnues', dead: 'Aucune source', weak: 'Risqué', fair: 'Correct', good: 'Fiable' },
  kind: 'Type',
  kinds: { movie: 'Films', series: 'Séries', music: 'Musique', other: 'Autres' },
  quality: 'Qualité',
  qualities: { '2160p': '4K', '1080p': '1080p', '720p': '720p', sd: 'SD' },
  language: 'Langue',
  languages: { fr: 'Français', vost: 'VOSTFR' },
  sort: 'Trier par',
  sorts: { seeders: 'Fiabilité', leechers: 'Plus demandés', recent: 'Plus récents', smallest: 'Plus légers', largest: 'Plus gros' },
  pages: 'Pages de résultats',
  range: (from: number, to: number, all: number, more: boolean) => `${from} à ${to} sur ${all}${more ? ', et d’autres à charger' : ''}`,
  // By what a torrent is fetched, chosen in the form.
  way: {
    label: 'Télécharger avec',
    auto: 'Automatique',
    debrid: 'Mega-Debrid',
    direct: 'BitTorrent',
    client: 'Votre client',
    install: 'Installer BitTorrent',
    debridOnly: 'Par Mega-Debrid seulement : s’il n’y arrive pas, rien ne part en BitTorrent.',
  },
}

export default search
