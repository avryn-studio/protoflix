# ProtoFlix pour Android TV : plan de design

Le client TV reprend le monde du web (`DESIGN.md`) et l'adapte au salon. Rien de nouveau dans l'identité : la composition change, pas le langage. Le contexte produit est dans [produit.md](produit.md).

## Ce qui vient du web, tel quel

| Élément | Web | TV |
| --- | --- | --- |
| Salle sombre | `--bg` #0a0a0b, surfaces grises neutres | `Tok.Bg`, `Tok.Surface1…3`, mêmes valeurs |
| La couleur vient du titre | `--tone`, `--tone-mark`, `--page-tint` en `oklch` | `Tone.of()`, mêmes formules en Kotlin, avec deux écarts. Si la couleur moyenne donnée par le serveur est grise, le ton vient des pixels les plus colorés de l'image, mesurés sur la TV. Si l'image reste presque sans couleur (`c` < 0,035), le ton reste neutre |
| Rouge de marque | logo et alertes seulement | pareil : triangle et « Flix » |
| Typographie | Geist | Geist, 4 graisses statiques générées depuis le paquet du web |
| Icônes | Lucide | Lucide, générées depuis `lucide-react` par `tools/gen_assets.py` |
| Badges | `TechBadge`, or pour la 4K | `TechBadge`, mêmes règles |
| Scènes dessinées | `Artwork` quand il n'y a pas d'image | `drawTitleScene`, jamais d'image inventée |
| Courbes | `--ease-cine`, `--ease-out`, `--ease-in` | `Tok.EaseCine`, `EaseOut`, `EaseIn` |
| Honnêteté | on n'affiche que ce que le serveur renvoie | pareil, y compris le plan de lecture |

## Ce qui change pour la TV

**Une unité : le pixel à 1080p.** Toute l'app est dessinée en unités de 1920×1080, quelle que soit la densité déclarée par le fabricant. Une valeur du code se lit comme la même valeur dans le CSS du web, vérifié en 1920×1080.

**La lecture à trois mètres.**

| Rôle | Taille | Usage |
| --- | --- | --- |
| `Display` | 68 | titre sans logo, capitales larges du web |
| `H1` | 48 | titre de page |
| `H2` | 30 | titre de section, étage courant |
| `Title` | 26 | titre de carte, ligne de réglage |
| `Body`, `Meta` | 25 | synopsis, méta |
| `Label` | 23 | bouton, index |
| `Small` | 21 | détail, piste |
| `Badge` | 18 | badge technique, le seul texte sous 20 |

Marges sûres : 64 à gauche et à droite, 40 en haut et en bas. Contenu des pages à 128, à droite du rail.

**Le focus est le seul curseur.** Il est toujours visible : un anneau blanc de 4 séparé par un espace sombre de 4, lisible sur toute image. Jamais la couleur seule. La carte grandit de 4 à 8 %, uniquement dans un calque. En revenant sur une page, le focus retrouve sa place (`FocusMemory`). Un panneau retient le focus jusqu'à sa fermeture et le rend au bouton qui l'a ouvert.

**Pas de souris, donc pas de survol.** Ce que le web révèle au survol est soit toujours visible, soit porté par le titre sous le focus.

## Écrans

### Accueil : Les étages

Composition choisie par le propriétaire parmi trois. Chaque rangée possède tout l'écran.

- **Image** : le titre sous la télécommande, plein cadre.
- **Bas gauche** : logo-titre ou titre, méta, badges, synopsis sur deux lignes, action.
- **Droite** : l'index des étages, comme un ascenseur. L'étage courant reste centré, en grand.
- **Bas** : les titres de l'étage, 300×169. Le sélectionné porte le seul anneau de focus de la page, les autres sont atténués à 70 %.

| Touche | Effet |
| --- | --- |
| Haut, bas | change d'étage d'un coup, sans défilement |
| Gauche, droite | change de titre ; gauche au premier titre ouvre le rail |
| OK | « Reprendre » lance ; ailleurs, ouvre la fiche, où Lecture a le focus |
| Lecture | lance directement un film ou une reprise |

**Le moment de cette page** : le changement d'étage. Copie et bande arrivent du sens du déplacement, l'index glisse, l'image se fond. Si les fondus sont coupés, c'est un changement net, et la page reste complète.

La pastille de l'accueil n'est pas un contrôle à part : elle dit ce que fera OK. C'est ce qui permet de garder gauche et droite pour les titres, avec une seule pression par action. Quand le rail s'ouvre, le texte et la bande s'effacent : le rail se pose sur l'image seule, et rien ne transparaît sous lui.

### Autres écrans

| Écran | Composition |
| --- | --- |
| Rail | icônes à gauche, s'ouvre avec les libellés quand le focus y entre, au-dessus de la page qui ne bouge pas. Droite ou Retour rendent le focus à la page |
| Fiche | image pleine, logo, méta, badges, synopsis, pistes. Lecture a le focus d'emblée. Pour une série : saisons, puis épisodes en cartes 16:9 ; l'épisode sous la télécommande prend la place du texte de la série (saison, numéro, durée, titre, résumé) et son image passe derrière, une fois la télécommande au repos. Ce bloc garde sa hauteur : rien ne bouge en dessous. Plus bas : la distribution en photos (OK ouvre ce que la personne a fait), la saga, le même genre. La page ne défile que du nécessaire, et une étagère entre entière, son titre et ses noms compris |
| Films, Séries, Ma liste | bandeau du titre sous le focus (hauteur fixe : la grille ne bouge jamais), genres et tri, 6 colonnes d'affiches |
| Ma bibliothèque | titre et « Visible de vous seul », vidéos en cartes 16:9, puis photos en carrés de six par ligne sous le nom de leur mois. La photo ouverte occupe tout l'écran, entière ; sa date, son appareil et sa place dans l'album en bas, à masquer d'un OK |
| Musique | ce qui joue en haut, puis une ligne de rubriques (pour vous, albums, artistes, listes), la recherche et YouTube Music. Retour, loin dans la page, remonte d'abord aux rubriques. OK ouvre un album, OK maintenu propose le reste, la touche lecture le lance |
| Lecteur de musique | de haut en bas : pochette et titre (ou paroles), la ligne du titre, les touches, les titres à venir en images. Lecture a le focus d'emblée ; ce que fait la touche sous le doigt est écrit dessous. Sans appui pendant 12 s, il ne reste que la pochette, le titre et sa ligne ; une flèche ramène les touches sans rien déclencher |
| Recherche | clavier toujours visible à gauche, résultats à droite à mesure des lettres ; avant la première lettre, les ajouts récents |
| TV en direct | même grammaire que l'accueil : le programme de la chaîne sous la télécommande remplit l'écran (une image trop petite devient un lavis de ses couleurs), bande « en ce moment » dessous. Gauche et droite changent de chaîne pour un seul état, haut mène aux thèmes, OK ouvre, taper un numéro va à la chaîne. Le Guide reste un onglet |
| Réglages | la console du web : sections à gauche, mêmes lignes partout, chaque effet nommé par ce qu'on voit |
| Connexion | en haut de l'écran, car le clavier du système prend la moitié basse |

### Lecteur

**L'ouverture** reprend celle du site, pour les films comme pour les chaînes : un rideau noir, le logo qui fait sa mise au point, la couleur du titre qui respire derrière, une fine ligne qui avance, puis le rideau se lève sur une image déjà à sa forme. Pour un épisode : le logo de la série, le nom de l'épisode, puis « Saison 2 · Épisode 3 ». La surface vidéo prend le format annoncé par la piste avant la première image, et le rideau attend cette première image : aucun recadrage n'est visible. En Léger, il reste le noir, le logo et la ligne, sans animation. Plus tard, une lecture qui rattrape son retard montre un arc tournant et « Chargement… », après une demi-seconde de grâce.

**La fin** : au générique d'un épisode qui a une suite, une carte propose l'épisode suivant (image, saison, numéro, durée) avec un anneau qui se remplit en dix secondes si l'enchaînement est réglé, « Lancer maintenant » et « Regarder le générique ». Gauche et droite passent alors d'un bouton à l'autre au lieu de déplacer le film. À la toute fin d'un film ou d'une dernière saison, l'écran dit « C'est fini » et propose « Revoir » ou « Retour à la fiche » : rien ne part tout seul.

**La pause** : les commandes se retirent après 7 s et le film dit ce qu'il est, son résumé, le temps restant et l'heure de fin. Toute touche ramène les commandes.

Le film d'abord : en lecture, rien à l'écran. OK met en pause et montre les commandes. Gauche et droite sautent de 10 et 30 s. Haut ou bas ouvre les commandes, qui se retirent après 5 s.

- **Ligne du film** : maintenir une direction accélère (10 s, 60 s, 2 min) ; un aperçu suit, et le film ne saute qu'au repos. Sans vignettes du serveur, seuls le temps et le chapitre s'affichent, jamais une image de remplacement.
- **Pistes** : langues nommées, jamais de codes ; forcés, malentendants, image et externe sont dits.
- **À propos de cette lecture** : lecture directe, remux ou transcodage, et chaque raison en clair. C'est la promesse « une lecture expliquée » de `PRODUCT.md`.
- **Passer le générique** et **Épisode suivant** prennent le focus quand ils apparaissent.
- **Sous-titres** : dessinés par l'app en 42, ombrés, remontés quand les commandes sont visibles.

## Effets et légèreté

Le détail des préréglages est dans [produit.md](produit.md). Une règle les relie : **couper un effet ne casse jamais une page**, et chaque état final est complet par lui-même.

La beauté ne doit pas coûter au GPU. Sur le Mali-G31 de la TV de référence, trois dégradés transparents plein écran coûtaient 117 ms par image. D'où ces règles :

1. **Une scène est composée une seule fois.** L'image et ses voiles sont réunis hors du fil principal en une image opaque en mémoire graphique. Le dessin d'une image n'est plus qu'un seul aplat opaque, pour le même rendu.
2. **Le mouvement reste dans un calque.** Échelle, translation et opacité ne recomposent rien.
3. **Pas de calque hors écran pour un fondu** (`CompositingStrategy.ModulateAlpha`, ou dessin direct).
4. **Pas de scène dessinée sous une image.**
5. **Pas de flou, pas d'ombre** : ni l'un ni l'autre n'apporte assez ici pour leur coût. Une seule exception, sur la petite surface du logo, le temps de sa mise au point à l'ouverture : c'est un effet de « Mise en scène », à partir d'Android 12.

## Écarts assumés avec le web

| Web | TV | Pourquoi |
| --- | --- | --- |
| Héros en carrousel automatique, rangées qui défilent | Étages, sans rotation automatique | l'image ne change jamais sans qu'on l'ait demandé |
| Actions dans la carte au survol | action unique portée par OK | pas de survol |
| Tuiles Films, Séries, TV, Musique | rail seul | les tuiles doubleraient le rail à la télécommande |
| Gestion, téléchargements | absents | outils de bureau (voir [produit.md](produit.md)) |
| Taille `--fs-*` en rem | échelle propre | distance de lecture |
