/* The editor's sheet of each card (ADR 0038): what it does, when to use it, how. Loaded with the editor only. */
export type CardDoc = {
  /** One sentence: what the card does, as a beginner would say it. */
  what: string
  /** When to reach for it: the situation, in one or two sentences. */
  when: string
  /** How to use it: 2 to 4 short steps or facts (what to link, what to set). */
  how: string[]
  /** For the pins whose meaning is not obvious: pin name → what it carries (only the useful ones). */
  pins?: Record<string, string>
  /** A tiny concrete example, in words (e.g. « Lire un flux RSS, puis Pour chaque élément… »). */
  example?: string
  /** A pitfall or limit worth knowing (an error case, a budget, a secret rule). */
  tip?: string
}

export const cardDocs: Record<string, CardDoc> = {
  // Événements et réponses.
  'event.surface_render': {
    what: 'Point de départ : s’exécute quand quelqu’un ouvre une des surfaces (écrans) du module.',
    when: 'Pour chaque surface déclarée dans l’onglet Module : c’est ici que vous construisez ce qu’elle affiche.',
    how: [
      'Choisissez la surface dans le réglage « surface ».',
      'Reliez « ensuite » aux cartes qui préparent la page.',
      'Terminez chaque chemin par « Rendre une page ».',
    ],
    pins: {
      params: 'Les paramètres donnés à la surface, tous des textes.',
      item: 'L’œuvre à l’écran, quand la surface est placée sur la fiche d’une œuvre ou dans le lecteur.',
      position_ms: 'La position de lecture, en millisecondes, quand la surface est dans le lecteur.',
      locale: 'La langue de la personne, par exemple « fr ».',
      audience: '« admin » pour un administrateur, « member » pour un membre.',
    },
    example: 'À l’affichage de « accueil », lire un flux, faire une rangée de cartes, puis « Rendre une page ».',
    tip: 'Une surface a un seul événement d’affichage. Il dispose de 1,8 seconde : un chemin qui ne rend rien est une erreur.',
  },
  'event.surface_action': {
    what: 'Point de départ : s’exécute quand quelqu’un appuie sur un bouton ou envoie un formulaire du module.',
    when: 'Pour réagir à une action que vous avez créée avec « Action du module » ou « Formulaire ».',
    how: [
      'Réglez « surface » et « action » : le même nom que dans « Action du module ».',
      'Lisez ce qui a été envoyé dans « valeurs » avec « Lire un champ ».',
      'Terminez par une réponse : « Rendre un message », « Relire la surface », « Ouvrir une page du module »…',
    ],
    pins: {
      values: 'Ce que la personne a rempli dans le formulaire, une valeur par clé de champ.',
      params: 'Les paramètres de l’action, tous des textes.',
      item: 'L’œuvre à l’écran, s’il y en a une.',
    },
    example: 'Sur l’action « enregistrer », garder la valeur reçue avec « Garder une valeur », puis « Rendre un message ».',
    tip: 'Une seule carte par couple surface et action. Elle dispose de 1,8 seconde et doit finir par une réponse.',
  },
  'event.settings_changed': {
    what: 'Point de départ : s’exécute quand l’administrateur enregistre les réglages du module.',
    when: 'Pour préparer quelque chose dès que les réglages changent, par exemple vider des valeurs gardées devenues fausses.',
    how: [
      'Reliez « ensuite » aux cartes à exécuter.',
      'Lisez les nouveaux réglages avec « Lire un réglage ».',
      'Aucune réponse n’est attendue à la fin.',
    ],
    tip: 'Une seule par module. Elle dispose de 8 secondes.',
  },
  'event.timer': {
    what: 'Point de départ : s’exécute tout seul, à intervalle régulier.',
    when: 'Pour un travail de fond, comme relire un flux toutes les heures et garder le résultat pour l’affichage.',
    how: [
      'Réglez « every_min » : le nombre de minutes entre deux exécutions, de 15 à 10 080 (une semaine).',
      'Reliez « ensuite » au travail à faire.',
      'Gardez le résultat avec « Garder une valeur » ou une variable gardée.',
    ],
    example: 'Toutes les 60 minutes, une « Requête HTTP » puis « Garder une valeur » pour la page d’accueil.',
    tip: 'La première exécution arrive après le premier intervalle, pas au démarrage. 4 au plus par module, 30 secondes chacune.',
  },
  'event.check': {
    what: 'Point de départ : s’exécute quand le serveur demande si le module est en état de marche.',
    when: 'Pour dire à l’administrateur qu’un réglage manque ou que le service contacté ne répond plus.',
    how: [
      'Reliez « ensuite » aux vérifications, par exemple « Lire un réglage » puis « Est vide ».',
      'Terminez chaque chemin par « Rendre l’état ».',
      'Sans cette carte, le module est considéré en bon état.',
    ],
    example: 'Si l’adresse du flux est vide, « Rendre l’état » sur « setup_needed » ; sinon « ok ».',
    tip: 'Une seule par module, 8 secondes. Une erreur non rattrapée donne l’état « error » avec son message.',
  },
  'return.screen': {
    what: 'Termine l’affichage d’un écran dessiné dans l’onglet Écrans, en lui donnant ses valeurs.',
    when: 'Quand l’écran est dessiné dans l’onglet Écrans : la logique n’a plus qu’à calculer ce qu’il affiche.',
    how: [
      'Choisissez l’écran dans le réglage « surface ».',
      'Ses broches sont les valeurs déclarées dans « Cet écran » : reliez chacune à ce qui la calcule.',
      'Rien ne s’exécute après cette carte.',
    ],
    example: 'Lire un flux RSS, puis relier ses « éléments » à la valeur « articles » de l’écran.',
    tip: 'Ajoutez ou renommez une valeur dans l’onglet Écrans : les broches de cette carte suivent.',
  },
  'return.page': {
    what: 'Termine l’affichage d’une surface en envoyant la page construite.',
    when: 'À la fin de chaque chemin de « À l’affichage d’une surface ».',
    how: [
      'Reliez « blocs » à vos blocs, souvent passés par « Assembler des blocs ».',
      'Donnez un « titre » si la page en a besoin.',
      'Rien ne s’exécute après cette carte.',
    ],
    tip: 'Seulement après « À l’affichage d’une surface ». 200 blocs au plus ; le titre est coupé à 120 caractères.',
  },
  'return.toast': {
    what: 'Termine une action en affichant un court message à la personne.',
    when: 'Pour confirmer qu’une action a marché, ou dire pourquoi elle n’a pas marché.',
    how: [
      'Écrivez le message dans « texte ».',
      'Choisissez au besoin un « ton » : neutral, ok, progress, warning ou error.',
    ],
    example: '« Rendre un message » avec le texte « Enregistré » et le ton « ok ».',
    tip: 'Seulement après « À une action de surface ». Le texte est coupé à 200 caractères ; un ton inconnu est une erreur.',
  },
  'return.refresh': {
    what: 'Termine une action en demandant de réafficher la surface.',
    when: 'Quand l’action a changé ce que la page montre : la page se reconstruit avec les nouvelles données.',
    how: [
      'Placez-la à la fin du chemin de « À une action de surface ».',
      'Elle n’a aucune broche à relier.',
    ],
    example: 'Bouton « Recharger » : son action vide une valeur gardée, puis « Relire la surface ».',
    tip: 'Seulement après « À une action de surface ».',
  },
  'return.open_surface': {
    what: 'Termine une action en ouvrant une autre page du module.',
    when: 'Quand une action doit mener ailleurs, par exemple après un choix vers une page de détail.',
    how: [
      'Choisissez la page dans le réglage « surface ».',
      'Passez-lui au besoin des « paramètres », faits par « Faire un enregistrement ».',
    ],
    pins: { params: 'Les paramètres donnés à la page ouverte : 10 au plus, des noms en minuscules, des valeurs texte.' },
    tip: 'Seulement après « À une action de surface ». Pour un bouton qui ouvre une page, prenez l’autre « Ouvrir une page du module », de l’interface.',
  },
  'return.open_item': {
    what: 'Termine une action en ouvrant la fiche d’une œuvre du catalogue.',
    when: 'Quand l’action a trouvé une œuvre à montrer, par exemple un tirage au hasard.',
    how: [
      'Reliez « œuvre » à l’identifiant de l’œuvre.',
      'Un texte devient une œuvre avec « Convertir » réglé sur « item ».',
    ],
    tip: 'Seulement après « À une action de surface ». Une œuvre vide est une erreur.',
  },
  'return.form': {
    what: 'Termine une action en affichant un formulaire à remplir.',
    when: 'Quand l’action doit demander quelque chose avant de continuer, par exemple une confirmation ou un nom.',
    how: [
      'Construisez le formulaire avec « Formulaire » et ses « Champ de formulaire ».',
      'Reliez ses « blocs » à « formulaire ».',
      'L’envoi du formulaire déclenche l’action réglée dans son bouton.',
    ],
    tip: 'Seulement après « À une action de surface ». Des blocs sans formulaire donnent une erreur.',
  },
  'return.check': {
    what: 'Termine la vérification en donnant l’état du module.',
    when: 'À la fin de chaque chemin de « À la vérification du module ».',
    how: [
      'Réglez « state » : ok (tout va bien), setup_needed (à configurer) ou error (en panne).',
      'Expliquez dans « message » ce qu’il faut faire, surtout si ce n’est pas « ok ».',
    ],
    example: 'Clé d’accès vide : « setup_needed » avec « Renseignez la clé dans les réglages. »',
    tip: 'Seulement après « À la vérification du module ». Le message est coupé à 500 caractères.',
  },

  // Déroulement.
  'flow.sequence': {
    what: 'Exécute plusieurs suites de cartes l’une après l’autre, dans l’ordre.',
    when: 'Pour garder un graphe lisible quand plusieurs étapes indépendantes se suivent.',
    how: [
      'Réglez « count » : le nombre de sorties, de 2 à 16.',
      'Reliez chaque sortie numérotée à une suite de cartes.',
      'La sortie 1 se termine entièrement avant la 2.',
    ],
    tip: 'Si une suite se termine par une réponse (« Rendre… »), l’exécution s’arrête là et les suivantes ne se font pas.',
  },
  'flow.if': {
    what: 'Choisit le chemin à suivre selon une condition vraie ou fausse.',
    when: 'Dès que la suite dépend d’une situation : une valeur vide, un nombre trop grand, une requête échouée.',
    how: [
      'Reliez « condition » à une valeur oui ou non, par exemple « Est vide » ou « Comparer des nombres ».',
      'Reliez « si oui » au chemin quand c’est vrai, « sinon » au chemin quand c’est faux.',
    ],
    example: '« Requête HTTP », puis « Si » sur sa sortie « réussi » : lire la réponse, sinon un avertissement.',
    tip: 'Pour choisir seulement une valeur, sans changer de chemin, « Choisir une valeur » est plus simple.',
  },
  'flow.switch': {
    what: 'Choisit un chemin parmi plusieurs selon un texte.',
    when: 'Quand un texte peut prendre plusieurs valeurs connues, chacune avec sa propre suite.',
    how: [
      'Écrivez les cas dans « cases », un texte par ligne (64 au plus).',
      'Reliez « valeur » au texte à comparer.',
      'Chaque cas a sa sortie ; « default » sert quand aucun ne correspond.',
    ],
    example: 'Selon le paramètre « vue » : « liste » vers une liste, « grille » vers une rangée de cartes.',
    tip: 'La comparaison est exacte : majuscules et espaces comptent. « Transformer un texte » aide à nettoyer avant.',
  },
  'flow.for_each': {
    what: 'Répète une suite de cartes pour chaque élément d’une liste.',
    when: 'Pour traiter tous les articles d’un flux, toutes les lignes d’une réponse, toutes les clés gardées.',
    how: [
      'Reliez « liste » à la liste à parcourir.',
      'Reliez « pour chacun » aux cartes à répéter ; elles lisent « élément » et « rang ».',
      'Reliez « à la fin » à la suite, exécutée une fois la liste finie.',
      'Pour réunir des résultats, utilisez « Ajouter à une liste » et « Changer une variable ».',
    ],
    pins: {
      item: 'L’élément du tour en cours.',
      index: 'Sa place dans la liste, en commençant à 0.',
    },
    example: 'Pour chaque article du flux : faire une « Carte », l’ajouter à la variable « cartes ».',
    tip: '10 000 éléments au plus. Chaque carte de chaque tour compte dans le budget de 10 000 cartes par exécution.',
  },
  'flow.try': {
    what: 'Essaie une suite de cartes et, si l’une échoue, exécute un autre chemin au lieu de tout arrêter.',
    when: 'Autour de ce qui peut rater sans que ce soit grave : une requête, une lecture de JSON, une conversion.',
    how: [
      'Reliez la sortie de l’essai (affichée « pour chacun ») aux cartes qui peuvent échouer.',
      'Reliez « en cas d’erreur » à ce qu’il faut faire alors ; « erreur » donne le message.',
      'Reliez « ensuite » à la suite, exécutée dans les deux cas.',
    ],
    pins: { error: 'Le message de l’erreur, à afficher ou à écrire au journal.' },
    example: 'Essayer de lire le flux ; en cas d’erreur, « Écrire au journal » puis un « Avertissement ».',
    tip: 'Un budget dépassé (trop de cartes, de temps, de mémoire ou de requêtes) ne se rattrape pas : l’exécution s’arrête.',
  },
  'flow.fail': {
    what: 'Arrête l’exécution avec un message d’erreur que vous écrivez.',
    when: 'Quand la suite n’a pas de sens, par exemple une réponse inattendue d’un service.',
    how: [
      'Écrivez la raison dans « message ».',
      'Dans « Essayer », l’erreur est rattrapée et « en cas d’erreur » s’exécute.',
      'Sinon l’exécution échoue ; dans la vérification, l’état devient « error » avec ce message.',
    ],
    tip: 'Rien de ce que l’exécution voulait garder n’est écrit quand elle échoue.',
  },

  // Données : oui ou non, conversion.
  'bool.logic': {
    what: 'Combine deux conditions oui ou non en une seule.',
    when: 'Quand il faut deux conditions à la fois, ou au moins une des deux.',
    how: [
      'Réglez « op » : and (les deux vraies), or (au moins une vraie), xor (une seule des deux).',
      'Reliez « a » et « b » aux deux conditions.',
    ],
    example: 'Réglage rempli « and » requête réussie, puis « Si ».',
    tip: 'Avec and, « b » n’est pas calculé si « a » est faux ; avec or, pas si « a » est vrai.',
  },
  'bool.not': {
    what: 'Inverse une condition : vrai devient faux, faux devient vrai.',
    when: 'Quand vous avez la condition contraire de celle qu’il vous faut, par exemple « n’est pas vide ».',
    how: ['Reliez « a » à une valeur oui ou non.', '« résultat » donne l’inverse.'],
  },
  'convert.to': {
    what: 'Change une valeur d’un type à un autre : texte, nombre, oui ou non, œuvre, date, JSON ou fiche.',
    when: 'Quand deux broches n’ont pas le même type, par exemple un champ JSON à placer dans une œuvre ou un nombre lu comme texte.',
    how: [
      'Réglez « to » sur le type voulu.',
      'Reliez « valeur » à la valeur à convertir.',
      'Vers oui ou non : « true », « 1 », « oui » donnent vrai ; « false », « 0 », « non » ou vide, faux.',
    ],
    example: 'Un identifiant lu dans du JSON, converti en « item », puis « Ouvrir une œuvre ».',
    tip: 'Une conversion impossible est une erreur, que « Essayer » peut rattraper. Pour un nombre écrit par une personne, « Lire un nombre » est plus tolérant.',
  },

  // Données : dates.
  'date.add': {
    what: 'Avance ou recule une date d’une quantité de temps.',
    when: 'Pour calculer une échéance, une date limite ou « il y a une semaine ».',
    how: [
      'Réglez « unit » : seconds, minutes, hours ou days.',
      'Reliez « date » et « quantité » ; une quantité négative recule.',
    ],
    example: '« Maintenant » moins 7 jours, pour ne garder que les articles récents.',
  },
  'date.diff': {
    what: 'Calcule le temps écoulé entre deux dates.',
    when: 'Pour savoir depuis combien de temps une chose a eu lieu, ou combien il en reste.',
    how: [
      'Réglez « unit » : seconds, minutes, hours ou days.',
      'Reliez « de » à la première date et « à » à la seconde.',
      '« quantité » vaut « à » moins « de » : elle peut être négative ou à virgule.',
    ],
    tip: 'Arrondissez le résultat avec « Arrondir » avant de l’afficher.',
  },
  'date.format': {
    what: 'Écrit une date sous forme de texte.',
    when: 'Pour afficher une date, ou l’envoyer à un service qui attend un format précis.',
    how: [
      'Réglez « format » : date (2026-11-08), datetime (2026-11-08 14:30), time (14:30), rfc3339…',
      'unix_s, unix_ms et unix_ns écrivent le nombre de secondes, millisecondes ou nanosecondes depuis 1970.',
    ],
    tip: 'L’heure est toujours en temps universel (UTC), pas à l’heure de la personne.',
  },
  'date.now': {
    what: 'Donne la date et l’heure actuelles.',
    when: 'Pour dater ce que vous gardez, ou comparer une date avec maintenant.',
    how: ['Aucune entrée : reliez simplement « date » là où il faut.'],
    tip: 'C’est l’heure du début de l’exécution : elle ne change pas pendant l’exécution.',
  },
  'date.parse': {
    what: 'Lit une date écrite dans un texte.',
    when: 'Quand une date arrive en texte, d’une réponse JSON ou d’un réglage, et qu’il faut calculer avec.',
    how: [
      'Reliez « texte » à la date écrite.',
      'Formats lus : RFC 3339 (2026-11-08T14:30:00Z), RFC 1123 (celui des flux RSS) ou AAAA-MM-JJ.',
      '« réussi » est faux si le texte n’est pas une date.',
    ],
    tip: 'Une date sans fuseau est lue en temps universel.',
  },

  // Données : JSON.
  'json.get': {
    what: 'Va chercher une valeur à l’intérieur d’un document JSON, en suivant un chemin.',
    when: 'Après « Lire du JSON », pour prendre la partie de la réponse qui vous intéresse.',
    how: [
      'Écrivez le chemin dans « path » : des noms séparés par des points, comme « data.items ».',
      'Un nombre dans le chemin prend un élément d’un tableau : « items.0 » est le premier.',
      '« réussi » est faux si le chemin n’existe pas ou mène à null.',
    ],
    example: 'Chemin « data.title », puis « Convertir » en texte pour l’afficher.',
    tip: 'Le résultat reste du JSON : convertissez-le avec « Convertir » pour l’utiliser comme texte ou nombre.',
  },
  'json.items': {
    what: 'Transforme un tableau JSON en liste, pour le parcourir élément par élément.',
    when: 'Quand une réponse contient une liste de résultats à afficher ou à filtrer.',
    how: [
      'Reliez « JSON » à un tableau, souvent pris avec « Lire un chemin JSON ».',
      'Envoyez « liste » à « Pour chaque élément ».',
    ],
    tip: 'Si le JSON n’est pas un tableau, la liste est vide, sans erreur. 10 000 éléments au plus.',
  },
  'json.parse': {
    what: 'Lit un texte écrit en JSON pour pouvoir en extraire les valeurs.',
    when: 'Juste après une « Requête HTTP » vers un service qui répond en JSON.',
    how: [
      'Reliez « texte » au « corps » de la réponse.',
      'Utilisez ensuite « Lire un chemin JSON » ou « Éléments d’un tableau JSON ».',
    ],
    tip: 'Un texte qui n’est pas du JSON est une erreur : placez la lecture dans « Essayer » si la réponse peut être une page d’erreur.',
  },
  'json.stringify': {
    what: 'Écrit une valeur en texte JSON.',
    when: 'Pour envoyer des données dans le corps d’une requête, ou les écrire au journal pour les examiner.',
    how: [
      'Reliez « valeur » à une fiche, une liste ou toute autre valeur.',
      '« texte » donne le JSON correspondant.',
    ],
    example: '« Faire un enregistrement » avec « nom » et « note », puis « Écrire en JSON », puis le corps d’une requête POST.',
    tip: 'Un secret ne s’écrit jamais en JSON : pour un corps avec un secret, utilisez « Texte secret à trous ».',
  },

  // Données : listes.
  'list.append': {
    what: 'Ajoute un élément à la fin d’une liste et donne la nouvelle liste.',
    when: 'Pour réunir des résultats un par un, en général dans une boucle « Pour chaque élément ».',
    how: [
      'Reliez « liste » à la liste de départ et « élément » à ce qu’il faut ajouter.',
      'Gardez le résultat avec « Changer une variable » : la liste d’origine n’est pas modifiée.',
    ],
    example: 'Lire la variable « cartes », y ajouter la carte du tour, puis « Changer une variable » « cartes ».',
  },
  'list.concat': {
    what: 'Met deux listes bout à bout pour en faire une seule.',
    when: 'Pour réunir des résultats venus de deux sources, par exemple deux flux.',
    how: ['Reliez « a » puis « b » : les éléments de « a » viennent d’abord.'],
    tip: 'La liste obtenue a 10 000 éléments au plus.',
  },
  'list.contains': {
    what: 'Dit si une liste contient une valeur.',
    when: 'Pour vérifier qu’une chose est déjà connue, par exemple un identifiant déjà vu.',
    how: [
      'Reliez « liste » et « valeur ».',
      'Les nombres se comparent comme nombres, le reste comme texte exact.',
    ],
    example: 'La liste des clés gardées contient-elle l’identifiant de l’article ? Sinon, le garder.',
  },
  'list.count': {
    what: 'Compte les éléments d’une liste.',
    when: 'Pour afficher un total, ou savoir si une liste est vide ou trop longue.',
    how: ['Reliez « liste » ; « nombre » donne le compte.'],
  },
  'list.filter': {
    what: 'Garde seulement les éléments d’une liste qui répondent à une condition.',
    when: 'Pour enlever d’une liste ce qui ne vous intéresse pas : articles sans image, valeurs trop petites…',
    how: [
      'Réglez « op » : eq (égal), ne (différent), contains (contient), lt (plus petit), gt (plus grand)…',
      'Pour une liste de fiches, écrivez dans « field » le nom du champ à regarder.',
      'Reliez « valeur » à ce qui sert de comparaison (inutile pour empty et not_empty).',
    ],
    example: 'Articles d’un flux, « field » = « summary », op « not_empty » : seulement ceux qui ont un résumé.',
    tip: 'lt et gt comparent des nombres ou des dates entre eux ; sinon ils comparent les textes par ordre alphabétique.',
  },
  'list.get': {
    what: 'Prend un élément d’une liste par sa place.',
    when: 'Pour le premier résultat, le dernier, ou un élément précis.',
    how: [
      'Reliez « liste » et « rang » : 0 est le premier.',
      'Un rang négatif compte depuis la fin : −1 est le dernier.',
      '« réussi » est faux si la place n’existe pas ; l’élément est alors vide.',
    ],
  },
  'list.make': {
    what: 'Fabrique une liste à partir de valeurs reliées une à une.',
    when: 'Pour faire une petite liste fixe, comme les boutons d’une barre ou les choix d’un champ.',
    how: [
      'Réglez « count » : le nombre de broches d’entrée, de 0 à 32.',
      'Reliez chaque broche numérotée à un élément ; une broche vide est sautée.',
    ],
    example: 'Deux « Bouton » dans une liste, puis « Boutons ».',
  },
  'list.reverse': {
    what: 'Retourne une liste : le dernier élément devient le premier.',
    when: 'Pour montrer les plus récents d’abord, quand la liste arrive du plus ancien au plus récent.',
    how: ['Reliez « liste » ; la sortie est la liste à l’envers.'],
  },
  'list.slice': {
    what: 'Prend une partie d’une liste.',
    when: 'Pour limiter ou couper une longue liste : n’afficher que les premiers résultats, garder les derniers, ou paginer.',
    how: [
      'Reliez « début » : la place du premier élément gardé, 0 pour le premier.',
      'Reliez « nombre » pour en garder autant ; laissé vide, la partie va jusqu’au bout.',
      'Un début négatif compte depuis la fin : −5 prend les 5 derniers.',
    ],
    example: 'Début 0, nombre 10 : les dix premiers articles.',
  },
  'list.sort': {
    what: 'Range une liste dans l’ordre croissant ou décroissant.',
    when: 'Pour trier des articles par date, des résultats par note ou des noms par ordre alphabétique.',
    how: [
      'Réglez « order » : asc (croissant) ou desc (décroissant).',
      'Pour une liste de fiches, écrivez dans « field » le champ qui sert à trier.',
      'Les nombres et les dates se trient comme tels, le reste par ordre alphabétique.',
    ],
    example: 'Articles d’un flux, « field » = « published », « desc » : les plus récents d’abord.',
    tip: 'Deux éléments égaux gardent leur ordre. Trier une longue liste compte un peu plus dans le budget de cartes.',
  },

  // Données : nombres.
  'number.compare': {
    what: 'Compare deux nombres et dit si la comparaison est vraie.',
    when: 'Avant un « Si », pour savoir si une valeur dépasse une limite ou atteint un seuil.',
    how: [
      'Réglez « op » : eq (égal), ne (différent), lt (a < b), le (a ≤ b), gt (a > b) ou ge (a ≥ b).',
      'Reliez « a » et « b ».',
    ],
    example: '« statut » de la requête, « ge » 400 : la requête a échoué.',
  },
  'number.format': {
    what: 'Écrit un nombre sous forme de texte, dans le style choisi.',
    when: 'Pour afficher un nombre dans une page : un compte, un pourcentage, une durée.',
    how: [
      'Réglez « style » : plain (tel quel), integer (arrondi), fixed1 ou fixed2 (1 ou 2 chiffres après la virgule).',
      'percent multiplie par 100 : 0,25 donne « 25 % ».',
      'duration lit des millisecondes : 95 000 donne « 1:35 ».',
    ],
    tip: 'Le séparateur décimal est toujours le point.',
  },
  'number.math': {
    what: 'Fait un calcul entre deux nombres.',
    when: 'Pour additionner, soustraire, multiplier, diviser, ou garder le plus petit ou le plus grand.',
    how: [
      'Réglez « op » : add, sub, mul, div, mod (reste de la division), min ou max.',
      'Reliez « a » et « b » ; « résultat » donne a op b.',
    ],
    example: 'Position en millisecondes « div » 1000 : la position en secondes.',
    tip: 'Diviser par zéro est une erreur, comme un résultat qui n’est pas un nombre.',
  },
  'number.parse': {
    what: 'Lit un nombre écrit dans un texte.',
    when: 'Quand un nombre arrive en texte, par exemple un paramètre ou un champ de formulaire.',
    how: [
      'Reliez « texte » ; les espaces autour sont ignorés et la virgule vaut un point.',
      '« réussi » est faux si le texte n’est pas un nombre ; le nombre vaut alors 0.',
    ],
    tip: 'Contrairement à « Convertir », un texte qui n’est pas un nombre n’est pas une erreur.',
  },
  'number.round': {
    what: 'Arrondit un nombre, ou lui enlève son signe.',
    when: 'Pour obtenir un nombre entier avant de l’afficher ou de s’en servir comme rang.',
    how: [
      'Réglez « op » : round (au plus proche), floor (vers le bas), ceil (vers le haut), abs (sans signe).',
      'Reliez « a ».',
    ],
  },

  // Données : fiches.
  'record.get': {
    what: 'Lit un champ d’une fiche, par son nom.',
    when: 'Pour prendre une information dans une fiche : le titre d’un article, une valeur d’un formulaire, un paramètre.',
    how: [
      'Écrivez le nom du champ dans « field » et choisissez son type dans « type ».',
      'Reliez « fiche » à la fiche à lire.',
      '« réussi » est faux si le champ n’existe pas ; la valeur est alors vide.',
    ],
    example: 'Article d’un flux, champ « title » de type texte, puis « Carte ».',
    tip: 'Un champ présent mais d’un autre type est une erreur : choisissez le bon type, ou lisez-le en texte puis « Convertir ».',
  },
  'record.make': {
    what: 'Fabrique une fiche : un ensemble de valeurs, chacune sous un nom.',
    when: 'Pour préparer des paramètres, réunir plusieurs valeurs à garder ensemble, ou construire un corps JSON.',
    how: [
      'Écrivez les noms des champs dans « fields », un par ligne (32 au plus).',
      'Chaque nom devient une broche d’entrée : reliez-y la valeur.',
      'Une broche laissée vide n’ajoute pas de champ.',
    ],
    example: 'Champs « id » et « page » pour les paramètres de « Ouvrir une page du module ».',
  },
  'record.set': {
    what: 'Ajoute ou remplace un champ dans une fiche, et donne la nouvelle fiche.',
    when: 'Pour compléter une fiche existante sans tout refaire.',
    how: [
      'Écrivez le nom du champ dans « field ».',
      'Reliez « fiche » et « valeur ».',
      'La fiche d’origine n’est pas modifiée : utilisez la sortie.',
    ],
  },

  // Données : textes.
  'text.contains': {
    what: 'Dit si un texte contient un morceau de texte.',
    when: 'Pour repérer un mot dans un titre, une réponse ou un message.',
    how: ['Reliez « texte » et « morceau ».', '« résultat » est vrai si le morceau est trouvé.'],
    tip: 'Les majuscules comptent. Passez les deux par « Transformer un texte » sur lower pour les ignorer.',
  },
  'text.equals': {
    what: 'Dit si deux textes sont exactement les mêmes.',
    when: 'Pour comparer un paramètre, une réponse ou un réglage avec une valeur attendue.',
    how: ['Reliez « a » et « b ».', '« résultat » est vrai s’ils sont identiques.'],
    tip: 'Majuscules et espaces comptent. Pour plusieurs valeurs possibles, « Selon » est plus pratique.',
  },
  'text.format': {
    what: 'Écrit un texte avec des {trous}, remplis par les valeurs reliées.',
    when: 'Pour composer une phrase, un titre ou une adresse avec des valeurs qui changent.',
    how: [
      'Écrivez le modèle dans « template », par exemple « {nombre} articles ».',
      'Chaque {nom} devient une broche d’entrée : reliez-y une valeur, de n’importe quel type.',
      'Le modèle peut être écrit dans chaque langue ; la personne voit le sien.',
    ],
    example: '« Mis à jour le {date} » avec une date écrite par « Écrire une date ».',
    tip: 'Les noms des trous sont en minuscules, sans accent. Toutes les langues doivent avoir les mêmes trous.',
  },
  'text.join': {
    what: 'Assemble une liste de textes en un seul texte.',
    when: 'Pour faire une phrase à partir d’une liste : des noms séparés par des virgules, des lignes.',
    how: [
      'Reliez « liste » à la liste de textes.',
      'Mettez dans « séparateur » ce qui va entre deux éléments, par exemple « , ».',
      'Sans séparateur, les textes sont collés.',
    ],
  },
  'text.length': {
    what: 'Compte les caractères d’un texte.',
    when: 'Pour vérifier qu’un texte n’est pas trop long, ou qu’il n’est pas vide.',
    how: ['Reliez « texte » ; « longueur » donne le nombre de caractères.'],
  },
  'text.regex': {
    what: 'Cherche ou remplace dans un texte selon un motif (une expression régulière).',
    when: 'Quand une recherche simple ne suffit pas : extraire un numéro, vérifier une forme, nettoyer un texte.',
    how: [
      'Écrivez le motif dans « pattern ».',
      'Réglez « op » : match (correspond-il ?), find (la première trouvaille), find_all (toutes), replace.',
      'Avec find et find_all, si le motif a des parenthèses, c’est le contenu des premières qui est donné.',
      'Avec replace, « replacement » peut reprendre un groupe avec $1.',
    ],
    example: 'Motif « (\\d+) min », op find : le nombre de minutes dans « Durée : 42 min ».',
    tip: 'Le texte lu fait 1 Mio au plus. La syntaxe est RE2 : pas de retour arrière, le temps reste raisonnable.',
  },
  'text.repeat': {
    what: 'Répète un texte plusieurs fois.',
    when: 'Pour fabriquer un petit motif, comme des étoiles pour une note.',
    how: ['Reliez « texte » et « nombre » : combien de fois, de 0 à 1000.'],
    example: '« ★ » répété 4 fois pour une note de 4.',
    tip: 'Plus de 1000 fois, ou un nombre négatif, est une erreur.',
  },
  'text.replace': {
    what: 'Remplace partout dans un texte un morceau par un autre.',
    when: 'Pour corriger ou nettoyer un texte : enlever un mot, changer un séparateur.',
    how: [
      'Reliez « texte », puis « ancien » (ce qu’il faut chercher).',
      'Reliez « nouveau » ; laissé vide, l’ancien morceau est simplement enlevé.',
    ],
    tip: 'Si « ancien » est vide, le texte reste tel quel. Pour un motif plus souple, « Expression régulière ».',
  },
  'text.slice': {
    what: 'Prend une partie d’un texte, par la place de ses caractères.',
    when: 'Pour raccourcir un texte, ou prendre ses premiers ou derniers caractères.',
    how: [
      'Reliez « début » : 0 pour le premier caractère ; négatif, il compte depuis la fin.',
      'Reliez « nombre » pour prendre autant de caractères ; vide, jusqu’au bout.',
    ],
    example: 'Début 0, nombre 140 : un résumé coupé à 140 caractères.',
  },
  'text.split': {
    what: 'Découpe un texte en liste, à chaque séparateur.',
    when: 'Pour lire une liste écrite dans un seul texte : des mots-clés séparés par des virgules, des lignes.',
    how: [
      'Reliez « texte » et « séparateur », par exemple « , ».',
      '« liste » donne les morceaux, sans le séparateur.',
    ],
    example: 'Un réglage « action,comédie » découpé à « , » donne deux genres.',
    tip: 'Les espaces autour des morceaux restent : nettoyez-les avec « Transformer un texte » sur trim.',
  },
  'text.transform': {
    what: 'Met un texte en minuscules ou en majuscules, ou enlève les espaces au début et à la fin.',
    when: 'Avant de comparer des textes écrits par des personnes, ou pour nettoyer une valeur reçue.',
    how: ['Réglez « op » : trim (enlever les espaces autour), lower (minuscules) ou upper (majuscules).'],
  },
  'text.unique_id': {
    what: 'Fabrique un identifiant nouveau, au hasard, de 16 caractères.',
    when: 'Pour donner un nom unique à une chose que vous gardez, comme une note ou une entrée de liste.',
    how: ['Aucune entrée : reliez « identifiant » là où il faut.'],
    example: 'Clé « note: » suivie d’un identifiant nouveau, puis « Garder une valeur ».',
    tip: 'Chaque carte qui lit sa sortie reçoit un identifiant différent : pour le réutiliser, gardez-le d’abord dans une variable.',
  },

  // Données : valeurs.
  'value.is_empty': {
    what: 'Dit si une valeur est vide.',
    when: 'Pour vérifier qu’un réglage est rempli, qu’une liste a des éléments ou qu’une réponse contient quelque chose.',
    how: [
      'Reliez « valeur » à n’importe quelle valeur.',
      'Est vide : un texte vide, une liste ou une fiche vide, zéro, faux, ou rien.',
    ],
    example: '« Lire un réglage » de l’adresse, « Est vide », puis « Si » : demander de configurer le module.',
    tip: 'Attention : le nombre 0 et la valeur faux comptent comme vides.',
  },
  'value.select': {
    what: 'Donne une valeur ou une autre selon une condition.',
    when: 'Pour choisir un texte, un ton ou une image selon une situation, sans faire deux chemins.',
    how: [
      'Reliez « condition » à une valeur oui ou non.',
      'Reliez « si oui » et « si non » aux deux valeurs possibles, du même type.',
    ],
    example: 'Requête réussie : ton « ok », sinon ton « error ».',
    tip: 'Seule la valeur choisie est calculée.',
  },

  // Réseau.
  'http.request': {
    what: 'Contacte un service sur Internet ou sur le réseau local et lit sa réponse.',
    when: 'Pour récupérer des données d’un site ou d’une API, ou leur envoyer quelque chose.',
    how: [
      'Réglez « method » : GET pour lire, POST, PUT, PATCH ou DELETE pour envoyer.',
      'Écrivez « url » complète en https://, ou un réglage texte dans « setting » et un chemin dans « path ».',
      'Les {trous} de l’adresse, après l’hôte, deviennent des broches ; les noms de « headers » aussi.',
      'Lisez « statut », « réussi » et « corps » ; « corps » passe souvent par « Lire du JSON ».',
    ],
    pins: {
      status: 'Le code de réponse, par exemple 200 ou 404.',
      ok: 'Vrai si le code est entre 200 et 299.',
      body: 'Le corps de la réponse, en texte. À l’envoi, ce qu’il faut transmettre.',
      headers: 'Les en-têtes de la réponse, avec des noms en minuscules.',
    },
    example: 'GET https://exemple.org/api/{id}, puis « Lire du JSON » sur le corps.',
    tip: '20 requêtes par exécution, réponse de 4 Mio au plus. Un secret ne va que dans un en-tête ou le corps, jamais dans l’adresse.',
  },
  'rss.parse': {
    what: 'Lit un flux RSS ou Atom et donne la liste de ses articles.',
    when: 'Après une « Requête HTTP » vers l’adresse d’un flux de nouvelles, de podcast ou de blog.',
    how: [
      'Reliez « texte » au « corps » de la requête.',
      '« titre » donne le nom du flux, « éléments » la liste des articles.',
      'Chaque article est une fiche : title, link, summary, published (une date), id.',
    ],
    example: 'Requête, « Lire un flux RSS ou Atom », « Pour chaque élément », puis « Lire un champ » « title ».',
    tip: '500 articles au plus. Un article sans date n’a pas de champ « published ». Un texte qui n’est pas un flux est une erreur.',
  },
  'xml.parse': {
    what: 'Lit un document XML et le transforme en JSON pour en extraire les valeurs.',
    when: 'Quand un service répond en XML et que ce n’est pas un flux RSS ou Atom.',
    how: [
      'Reliez « texte » au corps de la réponse.',
      'Chaque élément devient un objet ; ses attributs s’appellent « @nom », son texte « #text ».',
      'Un élément qui ne contient que du texte devient ce texte ; des éléments répétés deviennent un tableau.',
      'Lisez ensuite avec « Lire un chemin JSON », en commençant par le nom de l’élément racine.',
    ],
    tip: '50 000 éléments et 64 niveaux d’imbrication au plus. Un texte qui n’est pas du XML est une erreur.',
  },

  // Stockage.
  'store.delete': {
    what: 'Efface une valeur gardée, par sa clé.',
    when: 'Pour oublier une chose gardée : une préférence remise à zéro, un élément retiré d’une liste.',
    how: [
      'Réglez « scope » : subject (la personne qui regarde) ou module (pour tous).',
      'Reliez « clé » à la clé de la valeur.',
    ],
    tip: 'L’effacement n’est fait qu’à la fin, si l’exécution réussit. subject n’est possible que depuis une surface.',
  },
  'store.get': {
    what: 'Lit une valeur gardée sous une clé.',
    when: 'Pour retrouver ce qu’une autre exécution a gardé : une préférence, un cache, un compteur.',
    how: [
      'Réglez « scope » : subject (pour la personne qui regarde, sous un pseudonyme) ou module (pour tous).',
      'Choisissez le « type » de la valeur, celui avec lequel elle a été gardée.',
      'Reliez « clé » ; « réussi » est faux si rien n’est gardé sous cette clé.',
    ],
    example: 'Lire « dernier_flux » (module), sinon faire la requête.',
    tip: 'Une valeur gardée avec un autre type donne une erreur. subject n’est possible que depuis une surface.',
  },
  'store.keys': {
    what: 'Donne la liste des clés gardées, éventuellement celles qui commencent par un préfixe.',
    when: 'Pour parcourir tout ce que vous avez gardé d’une même sorte, par exemple toutes les notes.',
    how: [
      'Réglez « scope » : subject ou module.',
      'Reliez « préfixe » pour ne garder que les clés qui commencent ainsi ; vide, toutes.',
      'Les clés sont rangées par ordre alphabétique.',
    ],
    example: 'Préfixe « note: », puis « Pour chaque élément » et « Lire une valeur gardée ».',
  },
  'store.set': {
    what: 'Garde une valeur sous une clé, pour la retrouver lors d’une prochaine exécution.',
    when: 'Pour mémoriser une préférence de la personne, un résultat de requête ou un compteur.',
    how: [
      'Réglez « scope » : subject (pour la personne qui regarde) ou module (pour tous).',
      'Reliez « clé », un nom de votre choix, et « valeur ».',
      'Relisez-la avec « Lire une valeur gardée », en choisissant le même type.',
    ],
    example: 'Dans « À intervalle régulier », garder les articles lus sous « articles » (module).',
    tip: 'Écrit à la fin, seulement si l’exécution réussit. 1000 clés au plus ; jamais de secret. subject exige une surface.',
  },
  'var.get': {
    what: 'Lit la valeur d’une variable.',
    when: 'Pour reprendre une valeur que vous avez mise de côté, par exemple une liste construite dans une boucle.',
    how: [
      'Créez d’abord la variable dans la liste des variables, avec son type, sa durée et sa valeur de départ.',
      'Choisissez-la dans le réglage « name ».',
      'La valeur lue est toujours la plus récente, même dans une boucle.',
    ],
    tip: 'Une variable de durée subject ne se lit que depuis une surface.',
  },
  'var.set': {
    what: 'Change la valeur d’une variable.',
    when: 'Pour mettre une valeur de côté et la reprendre plus loin, ou d’une exécution à l’autre.',
    how: [
      'Choisissez la variable dans le réglage « name ».',
      'Reliez « valeur » à la nouvelle valeur ; la sortie « valeur » la redonne.',
      'Durée run : oubliée à la fin. subject ou module : gardée, pour la personne ou pour tous.',
    ],
    example: 'Dans une boucle : « Lire une variable » « cartes », « Ajouter à une liste », puis « Changer une variable » « cartes ».',
    tip: 'Une variable gardée n’est écrite que si l’exécution réussit. Un secret ne va que dans une variable de durée run.',
  },

  // Réglages.
  'secret.format': {
    what: 'Comme « Texte à trous », mais le texte obtenu reste un secret.',
    when: 'Pour composer un en-tête d’autorisation ou un corps de requête qui contient une clé secrète.',
    how: [
      'Écrivez le modèle dans « template », par exemple « Bearer {key} ».',
      'Chaque {nom} devient une broche : reliez-y un secret, par exemple « Lire un réglage ».',
      'Reliez « secret » à un en-tête ou au corps d’une « Requête HTTP ».',
    ],
    tip: 'Le résultat ne peut aller que dans une requête : jamais dans une page, le journal ou ce qui est gardé.',
  },
  'settings.get': {
    what: 'Lit un réglage du module, rempli par l’administrateur.',
    when: 'Pour utiliser une adresse, une clé d’accès, un nombre ou une option que l’administrateur choisit.',
    how: [
      'Créez d’abord le réglage dans l’onglet Module.',
      'Choisissez-le dans « key ».',
      'Le type de « valeur » suit le réglage : texte, nombre, oui ou non, ou secret.',
    ],
    example: '« Lire un réglage » « feed_url », « Est vide », puis « Si » dans la vérification.',
    tip: 'Un réglage non rempli donne une valeur vide. Un réglage secret ne peut aller que dans un en-tête ou le corps d’une requête.',
  },

  // Interface : actions.
  'ui.action_invoke': {
    what: 'Prépare une action du module, à donner à un bouton, une carte, une ligne ou un formulaire.',
    when: 'Pour qu’un appui exécute votre propre logique : enregistrer, recharger, supprimer…',
    how: [
      'Écrivez le nom de l’action dans « action ».',
      'Ajoutez la carte « À une action de surface » avec la même surface et ce nom.',
      'Cochez « destructive » pour une action qui efface, et mettez une « confirmation » si elle doit être demandée.',
    ],
    pins: {
      params: 'Des valeurs transmises à l’action : 10 au plus, des noms en minuscules, des textes.',
      confirm: 'La question posée avant d’exécuter l’action.',
    },
    example: 'Action « reload » pour un « Bouton » « Recharger ».',
  },
  'ui.action_open_item': {
    what: 'Prépare l’ouverture de la fiche d’une œuvre, à donner à un bouton, une carte ou une ligne.',
    when: 'Pour qu’un appui sur une carte mène à l’œuvre correspondante du catalogue.',
    how: ['Reliez « œuvre » à l’identifiant de l’œuvre.', 'Reliez « action » à l’entrée « action » d’une « Carte », « Ligne » ou « Bouton ».'],
    tip: 'Une œuvre vide est une erreur.',
  },
  'ui.action_open_surface': {
    what: 'Prépare l’ouverture d’une autre page du module, à donner à un bouton, une carte ou une ligne.',
    when: 'Pour naviguer entre les pages du module, par exemple d’une rangée vers une page complète.',
    how: [
      'Choisissez la page dans « surface ».',
      'Passez-lui des « paramètres » si elle en a besoin.',
      'Reliez « action » à l’entrée « action » d’une « Carte », « Ligne » ou « Bouton ».',
    ],
    pins: { params: 'Des valeurs transmises à la page : 10 au plus, des noms en minuscules, des textes.' },
  },
  'ui.action_play': {
    what: 'Prépare la lecture d’une œuvre, à donner à un bouton, une carte ou une ligne.',
    when: 'Pour qu’un appui lance directement la lecture au lieu d’ouvrir la fiche.',
    how: ['Reliez « œuvre » à l’identifiant de l’œuvre.', 'Reliez « action » à une « Carte », « Ligne » ou « Bouton ».'],
    tip: 'Une œuvre vide est une erreur.',
  },

  // Interface : blocs.
  'ui.actions': {
    what: 'Affiche une barre de boutons.',
    when: 'Pour proposer des actions sur une page : recharger, ouvrir, réglages.',
    how: ['Faites chaque bouton avec « Bouton ».', 'Réunissez-les avec « Faire une liste », puis reliez à « boutons ».'],
    tip: '12 boutons au plus : les suivants sont ignorés.',
  },
  'ui.button': {
    what: 'Fabrique un bouton, avec son texte et ce qu’il fait.',
    when: 'Pour chaque bouton d’une barre « Boutons ».',
    how: [
      'Écrivez son « libellé ».',
      'Reliez « action » à une carte d’action : « Action du module », « Ouvrir une page du module »…',
      'Choisissez au besoin une icône (« icon ») et un style (« style ») : primary, secondary ou selected.',
    ],
    tip: 'Le libellé est coupé à 60 caractères.',
  },
  'ui.card': {
    what: 'Fabrique une carte : une vignette avec titre, image et action.',
    when: 'Pour chaque élément d’une « Rangée de cartes », comme une affiche de film ou un article.',
    how: [
      'Écrivez le « titre », seul champ obligatoire.',
      'Ajoutez au besoin « sous-titre », « pastille », « image » et « action ».',
      'Réunissez les cartes en liste, puis « Rangée de cartes ».',
    ],
    pins: {
      badge: 'Un petit texte mis en avant, par exemple « Nouveau » (40 caractères).',
      progress: 'Une barre de progression, de 0 à 1.',
      tone: 'La couleur : neutral, ok, progress, warning ou error.',
      id: 'Un identifiant de la carte ; sans lui, elle est numérotée.',
    },
    tip: 'L’image vient de « Image du module » ou « Image d’une œuvre ». Un ton inconnu est une erreur.',
  },
  'ui.cards': {
    what: 'Affiche une rangée de cartes.',
    when: 'Pour montrer une collection visuelle : des œuvres, des articles, des chaînes.',
    how: [
      'Choisissez la forme dans « shape » : poster (affiche), wide (large) ou square (carré).',
      'Reliez « cartes » à une liste de « Carte ».',
    ],
    tip: '200 cartes au plus : les suivantes sont ignorées.',
  },
  'ui.choice': {
    what: 'Fabrique un choix pour un champ de formulaire à liste.',
    when: 'Pour chaque option d’un « Champ de formulaire » de type choice.',
    how: [
      'Écrivez la « valeur », reçue par l’action, et le « libellé », vu par la personne.',
      'Réunissez les choix en liste, puis reliez-la à « choix » du champ.',
    ],
    example: 'Valeur « fr », libellé « Français ».',
    tip: '50 choix au plus par champ.',
  },
  'ui.empty': {
    what: 'Affiche un état vide : un titre et un texte quand il n’y a rien à montrer.',
    when: 'Quand une liste est vide, pour dire pourquoi plutôt que d’afficher une page blanche.',
    how: ['Écrivez le « titre », et au besoin un « texte » d’explication.'],
    example: '« Aucun article » avec « Le flux ne contient rien pour l’instant. »',
  },
  'ui.field': {
    what: 'Fabrique un champ de formulaire : une case à remplir, à cocher ou à choisir.',
    when: 'Pour chaque information demandée dans un « Formulaire ».',
    how: [
      'Écrivez la clé dans « key » : le nom sous lequel la valeur arrive dans « valeurs ».',
      'Choisissez « type » : bool (case), int (nombre), text (texte) ou choice (liste).',
      'Écrivez le « libellé », et au besoin l’« aide » et la « valeur » de départ.',
      'Réglez « required », « min », « max » ou « max_length » pour encadrer la saisie.',
    ],
    pins: { choices: 'Pour le type choice : la liste des « Choix d’un champ ».' },
    tip: 'La clé est en minuscules, sans espace ni accent.',
  },
  'ui.form': {
    what: 'Affiche un formulaire avec ses champs et son bouton d’envoi.',
    when: 'Pour demander des informations à la personne : un nom, une préférence, une confirmation.',
    how: [
      'Donnez-lui un nom dans « id ».',
      'Reliez « champs » à une liste de « Champ de formulaire » (de 1 à 20).',
      'Écrivez le texte du bouton et reliez son action à une « Action du module ».',
      'L’action reçoit les réponses dans « valeurs » de « À une action de surface ».',
    ],
    tip: 'L’action du bouton doit être « Action du module » : un formulaire ne peut pas ouvrir une page ou une œuvre.',
  },
  'ui.image_asset': {
    what: 'Donne une image fournie avec le module, à placer dans une carte ou une ligne.',
    when: 'Pour un logo, une illustration ou une icône propre au module.',
    how: ['Ajoutez d’abord l’image au module.', 'Choisissez-la dans « name ».', 'Reliez « image » à une « Carte » ou une « Ligne ».'],
  },
  'ui.image_item': {
    what: 'Donne l’image d’une œuvre du catalogue, à placer dans une carte ou une ligne.',
    when: 'Pour montrer l’affiche d’une œuvre dans une carte ou une ligne.',
    how: ['Reliez « œuvre » à l’identifiant de l’œuvre.', 'Reliez « image » à une « Carte » ou une « Ligne ».'],
    tip: 'Une œuvre vide est une erreur.',
  },
  'ui.join': {
    what: 'Réunit plusieurs blocs en un seul ensemble, dans l’ordre.',
    when: 'Quand une page a plusieurs parties : un avertissement, puis une liste, puis des boutons.',
    how: [
      'Réglez « count » : le nombre d’entrées, de 2 à 16.',
      'Reliez chaque entrée numérotée à des blocs ; une entrée vide est sautée.',
      'Reliez la sortie à « Rendre une page » ou à une « Section ».',
    ],
  },
  'ui.list': {
    what: 'Affiche une liste de lignes.',
    when: 'Pour montrer des éléments les uns sous les autres, avec un détail ou une valeur à droite.',
    how: ['Faites chaque ligne avec « Ligne ».', 'Réunissez-les en liste, puis reliez-la à « lignes ».'],
    tip: '200 lignes au plus : les suivantes sont ignorées.',
  },
  'ui.notice': {
    what: 'Affiche un avertissement : un texte mis en évidence.',
    when: 'Pour signaler un problème, un état ou une information importante en haut d’une page.',
    how: ['Écrivez le « texte ».', 'Choisissez au besoin un « ton » : neutral, ok, progress, warning ou error.'],
    example: 'Dans « en cas d’erreur » : « Le flux est injoignable pour l’instant », ton « warning ».',
    tip: 'Le texte est coupé à 600 caractères. Un ton inconnu est une erreur.',
  },
  'ui.row': {
    what: 'Fabrique une ligne de liste : un titre, un détail, une valeur et une action.',
    when: 'Pour chaque élément d’une « Liste ».',
    how: [
      'Écrivez le « titre », seul champ obligatoire.',
      'Ajoutez au besoin « détail », « valeur », « image » et « action ».',
      'Réunissez les lignes en liste, puis « Liste ».',
    ],
    pins: {
      detail: 'Un texte secondaire, sous le titre (200 caractères).',
      value: 'Un court texte à droite, comme une date ou un compte (40 caractères).',
      progress: 'Une barre de progression, de 0 à 1.',
      tone: 'La couleur : neutral, ok, progress, warning ou error.',
    },
  },
  'ui.section': {
    what: 'Regroupe des blocs sous un titre.',
    when: 'Pour découper une page en parties nommées.',
    how: ['Écrivez le « titre » et au besoin un « sous-titre ».', 'Reliez « blocs » au contenu de la section.'],
    tip: 'Le titre est coupé à 120 caractères, le sous-titre à 200.',
  },
  'ui.stat': {
    what: 'Fabrique un chiffre à afficher : un libellé et une valeur.',
    when: 'Pour chaque chiffre d’un bloc « Chiffres ».',
    how: [
      'Écrivez le « libellé » (ce que c’est) et la « valeur » (le chiffre, en texte).',
      'Choisissez au besoin un « ton ».',
    ],
    example: 'Libellé « Articles », valeur « 12 », faite par « Écrire un nombre ».',
    tip: 'La valeur est un texte de 40 caractères au plus : écrivez le nombre avec « Écrire un nombre ».',
  },
  'ui.stats': {
    what: 'Affiche quelques chiffres côte à côte.',
    when: 'Pour un résumé en un coup d’œil : un total, un nombre d’éléments, un état.',
    how: ['Faites chaque chiffre avec « Chiffre ».', 'Réunissez-les en liste, puis reliez-la à « chiffres ».'],
    tip: '12 chiffres au plus : les suivants sont ignorés.',
  },
  'ui.text': {
    what: 'Affiche un paragraphe de texte.',
    when: 'Pour une explication, une description ou tout texte suivi.',
    how: ['Reliez « texte » au contenu.'],
    tip: 'Le texte est coupé à 600 caractères.',
  },

  // Journal.
  'log.write': {
    what: 'Écrit une ligne dans le journal du serveur, lu par l’administrateur.',
    when: 'Pour garder une trace d’un problème, par exemple une requête qui a échoué.',
    how: [
      'Réglez « level » : debug, info, warn ou error.',
      'Reliez « message » au texte à écrire, souvent fait par « Texte à trous ».',
    ],
    example: 'En cas d’erreur : « Flux illisible : {erreur} », niveau warn.',
    tip: '20 lignes par seconde au plus. La personne qui regarde ne voit rien : pour elle, utilisez un message ou un avertissement.',
  },

  // Fonctions.
  'function.call': {
    what: 'Exécute une de vos fonctions, puis continue.',
    when: 'Pour réutiliser une même suite de cartes à plusieurs endroits sans la recopier.',
    how: [
      'Choisissez la fonction dans « function ».',
      'Ses entrées et ses sorties apparaissent comme broches de la carte.',
      'Reliez « ensuite » à la suite, exécutée quand la fonction a fini.',
    ],
    example: 'Une fonction « fetch_feed » qui lit le flux, appelée par l’affichage et par la vérification.',
    tip: 'Une fonction ne peut pas s’appeler elle-même ; 8 niveaux d’appels au plus.',
  },
  'function.entry': {
    what: 'Le début d’une fonction : là où arrivent les valeurs données par l’appel.',
    when: 'Chaque fonction en a exactement une : c’est par elle que la fonction commence.',
    how: [
      'Définissez les entrées de la fonction : elles deviennent les sorties de cette carte.',
      'Reliez « ensuite » aux cartes de la fonction.',
    ],
  },
  'function.return': {
    what: 'Termine une fonction et renvoie ses résultats à la carte qui l’a appelée.',
    when: 'À la fin de chaque chemin d’une fonction qui a des sorties.',
    how: [
      'Définissez les sorties de la fonction : elles deviennent les entrées de cette carte.',
      'Reliez-y les résultats.',
    ],
    tip: 'Une fonction qui a des sorties et finit sans cette carte provoque une erreur.',
  },
}
