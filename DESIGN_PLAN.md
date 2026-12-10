# Plan design : passer de « bien » à « au-dessus de tout ce qui existe »

État au 7 novembre 2026, après les lots F7 à F8, les trois critiques (25 → 28 → 26 sur 40) et le lot téléphone/tablette. Ce plan a été établi en parcourant le serveur réel du Pixel en 1920×1080, sans rien y modifier, ainsi que la démo, et en vérifiant dans `api/openapi.yaml` ce que le serveur fournit vraiment.

## 1. Où on en est

### Ce qui est déjà au-dessus du lot

- **La salle sombre et la couleur du titre.** Le fond neutre, le ton tiré de l'affiche, l'ambiance qui suit le film : c'est sobre et cohérent.
- **La fiche technique et la prévision de lecture.** « Établie par l'analyse du fichier », la prévision « Transcodage » sur ce navigateur, avec les raisons écrites en français. À ma connaissance, aucun des services comparables ne montre ça au spectateur *avant* la lecture : chez Plex ou Jellyfin, l'information existe, mais côté administrateur ou enfouie dans un menu du lecteur. C'est notre signature, mais elle est rangée en bas de page comme une annexe.
- **L'honnêteté de la gestion.** La page Serveur (« Rien n'est affiché qui n'a été vérifié »), les états des sources et le plan de lecture expliqué. Le ton est juste.
- **La grammaire de mouvement.** Les fondus de scène, le logo qui fait sa mise au point, les cascades : retenu, jamais gratuit.

### Ce qui retient encore l'ensemble

Ce sont les constats faits sur le Pixel, par ordre d'impact.

1. **La mise en page est encore celle d'un service de streaming générique.** Un bandeau, des rangées et une grille d'affiches : c'est la grammaire de Netflix. Elle est bien exécutée, mais elle ne dit pas encore « c'est *ta* collection, servie au mieux de ce qu'elle est ».
2. **Les petites bibliothèques laissent des écrans vides.** C'est le cas réel : 7 films, 2 séries.
   - Séries : 2 cartes, et 80 % de l'écran est vide.
   - Vue d'ensemble de la gestion au repos : 60 % est vide.
   - Bibliothèques : 2 cartes en haut à gauche.
   - Fiche film : toute la colonne de droite est vide sous « À propos ».
   - L'interface ne s'adapte pas à la taille de la collection.
3. **Les pages s'arrêtent sans finir.** L'accueil et les fiches se terminent sur une dernière rangée, puis du noir. Aucune page n'a de fin composée.
4. **Les images sont prises telles quelles.**
   - Les fonds sont cadrés au centre, alors que le serveur envoie un point focal (`focus_x`) et une couleur dominante (`dominant_color`) que le client n'exploite presque pas.
   - La fiche de Forrest Gump montre un bord d'image dur en haut à gauche.
   - Les images arrivent sur du gris, puis apparaissent d'un coup.
5. **Deux styles pour les visages manquants.** Dans la distribution, certains sont des dégradés dessinés, d'autres des initiales (« RW », « HG »). Ailleurs, des montagnes dessinées remplacent les vraies affiches des bibliothèques.
6. **La typographie n'a qu'une voix.** Geist partout, du titre de page à la légende. La hiérarchie tient, mais rien ne donne le registre « cinéma » quand un titre n'a pas de logo (« The Dog Stars » en capitales génériques).
7. **Il reste des incohérences de détail** (les P2 des critiques) :
   - cinq formats de durée (« 116 min » et « 2 h 25 min » sur la même carte) ;
   - Lecture ou Reprendre selon la rangée pour le même titre ;
   - genres TMDB en anglais (« Action & Adventure ») ;
   - une carte « 0 épisode vu sur 13 » avec un anneau à 0 % mis en avant ;
   - des boutons d'icône sans libellé visible sur la fiche (modifier, image) ;
   - la même ligne « Matérielle · V4L2 M2M » affichée deux fois sur la page Serveur.
8. **Le budget de taille est à 174,7 kB sur 175.** Aucun chantier ambitieux n'y entre sans d'abord libérer de la place.

## 2. L'étoile du nord

> **La salle de projection du collectionneur.** ProtoFlix montre ta collection comme une cinémathèque la présenterait, et la sert avec une fidélité qu'il rend visible. Le reste se tait.

Trois principes en découlent. Chaque chantier ci-dessous s'y rattache.

1. **Le film d'abord.** Les images sont cadrées sur leur sujet, avec un registre typographique de cinéma, et l'interface disparaît pendant la lecture. Le contenu apporte la couleur, l'interface n'en ajoute pas.
2. **La fidélité rendue visible.** C'est ce que personne d'autre ne fait pour le spectateur. Comment ce titre va être lu ici (original, copié, converti, et pourquoi) devient un élément de design de premier plan, cohérent de la carte au lecteur. Ce n'est plus une annexe technique.
3. **Le calme à toutes les échelles.** L'écran est juste à 9 titres comme à 9 000. Il n'y a pas d'écran vide, pas de fin abrupte, pas de bruit, pas d'incitation.

Référence de niveau : **Kaleidescape** (le soin de la présentation et de la fidélité), **Apple TV** (la retenue, les transitions), **Mubi** et **Criterion** (le registre éditorial), **Infuse** (le respect de la collection personnelle). Aucune ne réunit les trois principes. C'est là qu'on se place.

## 3. Les chantiers

Chaque lot se livre comme jusqu'ici : un commit, contrôlé en 1920, 1440, 768 et 375 px, avec les tests e2e verts, déployé sur le Pixel et vérifié en lecture seule. Une critique avant et après mesure le progrès. Objectif : **34/40 ou plus** à la fin du plan, contre 26 aujourd'hui.

### Lot 0 : libérer de la place (préalable, petit)

- Charger à la demande les dictionnaires de la gestion (`manage`, `server`). Ils servent aux administrateurs seulement et pèsent dans le premier chargement de tous. Gain attendu : plusieurs kB.
- Vérifier ce que le premier chargement embarque encore sans en avoir besoin (`npm run size`, détail par module).
- **Fini quand :** il reste au moins 8 kB de marge sous le budget.

### Lot 1 : fondations visuelles (images, typographie, absences)

C'est le lot qui élève tout le reste d'un coup.

- **Cadrage par point focal.** Partout où un fond est recadré (bandeau d'accueil, fiche, cartes de série, lecteur en pause), `object-position` suit le `focus_x` du serveur. Les visages ne sont plus coupés, quel que soit le format d'écran.
- **Couleur avant l'image.** Chaque image s'affiche d'abord sur sa `dominant_color` en léger dégradé, puis l'image arrive par un fondu court. L'écran gris disparaît.
- **Bords d'image.** On corrige le bord dur du fond de fiche, avec un fondu maîtrisé sur les quatre côtés selon le cadrage.
- **Une seule façon de dessiner une absence.**
  - Personne sans photo : initiales sur la couleur de la personne (dérivée du nom), le même dessin partout.
  - Titre sans logo : son nom composé dans le registre « titre » (voir ci-dessous), jamais en capitales génériques.
  - Bibliothèque : une mosaïque de ses vraies affiches, plus les montagnes dessinées (qui restent pour une bibliothèque encore vide).
- **Un registre typographique « titre ».** Une seconde voix, réservée aux titres de films sans logo et aux moments éditoriaux (fiche, bandeau, pause), hébergée chez nous et chargée à part pour ne rien coûter au premier affichage. Geist reste la voix de l'interface. **Décidé le 2026-11-07 : Big Shoulders Display**, en capitales, après comparaison avec Bodoni Moda, Archivo élargie et Geist sur les vrais titres du Pixel (`docs/design/police-titres/`).
- **Échelle typographique fluide.** Des jetons `clamp()` pour les titres de page et les titres d'œuvre, pour que 1440 et 2560 px aient chacun la bonne taille.

### Lot 2 : la fiche titre devient la vitrine

La fiche est l'écran où ProtoFlix peut le plus clairement dépasser tout le monde.

- **La fidélité remonte en haut.** Sous les boutons, une ligne « Comment ce titre sera lu ici » :
  - en vert discret pour « Original · 4K HDR10 · 7.1 » ;
  - en ambre pour « Converti en 1080p SDR », avec la raison au survol ou au focus.
  - La fiche technique complète reste plus bas, mais l'essentiel est vu avant de lancer la lecture.
- **La fiche technique en diagrammes.**
  - La disposition des enceintes dessinée pour le son (2.0, 5.1, 7.1, Atmos en hauteur).
  - Les proportions de l'image (3832×1600, soit 2,39:1, montré comme un cadre).
  - La plage dynamique en bande SDR/HDR.
  - Tout est dessiné à partir des pistes analysées, rien n'est inventé.
- **Les versions.** Quand un titre a plusieurs éditions (`editions`), un sélecteur clair : « 4K HDR · 63 Go » ou « 1080p · 12 Go », avec la prévision propre à chacune.
- **Les bandes-annonces** (`trailers`, déjà fournies) : une vignette sobre, lue seulement à la demande. YouTube passe par le lecteur officiel, avec un consentement préalable comme le contrat le prévoit.
- **La colonne vide se remplit avec ce qui existe :**
  - classification d'âge (`age_rating`, aujourd'hui seulement dans l'édition) ;
  - titre original ;
  - saga (`collection`) avec ses autres titres ;
  - lien vers les personnes.
- **La progression ne s'affiche que s'il y en a.** Pas d'anneau à 0 %. Une série jamais commencée montre « 13 épisodes · 2 saisons » et le premier épisode.
- **Épisodes.** Une vue liste avec image, synopsis et durée, en plus de la grille, et la saison en cours ouverte par défaut.
- **Les boutons d'icône** (modifier, image) ont un libellé visible au survol et au focus, et sont regroupés dans un menu « Plus ».
- **La fin de page** est composée : une dernière ligne qui referme la fiche (saga, ou « Dans la même bibliothèque ») au lieu du noir.

### Lot 3 : l'accueil et le catalogue à toutes les échelles

- **L'accueil s'adapte à la taille de la collection.**
  - Petite collection (moins d'une vingtaine de titres) : un « mur » composé, où chaque titre a une vraie place, au lieu de rangées à moitié vides.
  - Grande collection : les rangées actuelles.
  - Le seuil se calcule sur ce que le serveur renvoie.
  - **Fait le 2026-12-10** (`features/home/Collection.tsx`) : jusqu'à 16 films et séries, « Votre collection » remplace « Ajoutés récemment » et la sélection 4K. Le plus récent mène sur deux colonnes et deux rangées, les derniers s'élargissent pour finir sur une rangée pleine. Chaque image est cadrée par `focus_x` et arrive sur sa `dominant_color`, qui teinte aussi le bas de la tuile ; chaque film dit comment il sera lu sur ce navigateur (plan-preview, demandé à l'approche de l'écran), en vert s'il garde l'image d'origine, en ambre s'il est converti. Les séries n'ont pas encore de prévision (elle dépend de l'épisode).
- **Reprendre la lecture** : une seule information de temps par carte (« 1 h 34 restantes »), le même verbe partout (« Reprendre »), et l'image de l'épisode quand c'en est un.
- **Tuiles de catégorie** : la tuile TV montre les logos des chaînes du moment au lieu d'un fond vide.
- **Une fin d'accueil composée.** Une ligne calme qui dit la collection (« 9 titres · 86 Go sur ce serveur ») à partir des chiffres du serveur.
- **Catalogue.**
  - Peu de titres : des cartes plus grandes, centrées dans la largeur.
  - Beaucoup de titres : un index alphabétique sur le côté et un compteur qui suit le défilement.
  - Le choix de densité (affiches ou liste) est mémorisé.
- **Genres et rôles en français.** Côté client, une table de traduction des genres TMDB connus. Pour les rôles (« (voice) »), il faut une demande à la session Architecture : des métadonnées localisées à la source.

### Lot 4 : le lecteur

- **Le sceau de fidélité dans le lecteur.** C'est le même élément que sur la fiche, réduit à une pastille en haut : « Original », ou « Converti » avec sa raison. Il apparaît avec les commandes, jamais seul.
- **Chapitres** : une liste des chapitres dans le panneau, avec les images de prévisualisation déjà produites par le serveur.
- **Fin d'épisode** : la carte « Épisode suivant » avec l'image de l'épisode, son titre, un compte à rebours discret, et l'annulation au clavier.
- **Pause** : le registre « titre » du lot 1, et le synopsis de l'épisode plutôt que celui de la série.
- **Sous-titres** : un aperçu en direct du style choisi dans le panneau, sur l'image en cours.

### Lot 5 : la gestion, un tableau de bord qui vit même au repos

- **Vue d'ensemble au repos** : au lieu du vide, ce qui existe déjà :
  - les dernières lectures (historique), avec leur mode (direct, copie, conversion) ;
  - l'occupation des disques en barres ;
  - les dernières tâches, regroupées ;
  - les ajouts récents à la bibliothèque.
- **Bibliothèques** : une mosaïque des vraies affiches, et la répartition par qualité (combien de titres en 4K, en HDR, en 1080p) calculée à partir des badges renvoyés par le serveur.
- **Serveur** : la ligne en double est fusionnée.
- **Sessions** : une frise par lecture (démarrage, changements de qualité, mises en mémoire tampon) quand le serveur l'expose. C'est une dépendance à demander.
- **La même rigueur partout** : mêmes en-têtes de page, mêmes largeurs de colonne, mêmes états vides.

### Lot 6 : la TV

- **Le bandeau** utilise l'image du programme (`icon` du guide) au lieu du seul logo de chaîne flottant.
- **Un vrai guide en grille horaire**, défilant dans le temps, avec la ligne de l'heure actuelle.
- **Les mentions sur les chaînes non relayées** (TF1, M6) restent, mais en note discrète sous le titre plutôt qu'en paragraphe.

### Lot 7 : finitions de surface

- **Surfaces du navigateur** : couleur de sélection du texte, curseur de saisie, barres de défilement au ton de la page, soulignement des liens, focus partout identique.
- **Transitions entre pages** : la carte cliquée devient le bandeau de la fiche (transition de vue partagée, déjà amorcée), et le retour la remet à sa place.
- **Une durée, un format.** Une fonction unique pour les durées, appliquée partout. Même chose pour les dates relatives.
- **Contraste** : un balayage automatique de chaque page à chaque lot. Plus aucun texte sous 4,5:1.
- **Mouvement réduit** : chaque nouvel effet a sa variante.

### Lot 8 : la comparaison mesurée

Pour pouvoir dire « mieux que tout ce qui existe » sans l'inventer, PRODUCT.md l'exige.

- Les mêmes écrans (accueil, fiche, lecteur en pause, gestion) capturés côte à côte, **ProtoFlix et ton Jellyfin modifié sur le Pixel**, avec les mêmes titres et la même taille d'écran.
- Une grille de critères publiée avec les captures :
  - cadrage des images ;
  - lisibilité ;
  - nombre d'actions pour reprendre une lecture ;
  - information sur la qualité de lecture ;
  - comportement en petite et grande collection ;
  - clavier ;
  - contraste.
- Elle sert à orienter les lots suivants, pas à faire de la publicité.

## 4. Ordre proposé

| Ordre | Lot | Pourquoi à ce rang |
| --- | --- | --- |
| 1 | Lot 0, place | sans lui, rien d'ambitieux n'entre dans le budget |
| 2 | Lot 1, fondations | élève tous les écrans d'un coup ; décide la seconde voix typographique |
| 3 | Lot 2, fiche | l'écran où la différence se voit le plus |
| 4 | Lot 3, accueil et catalogue | règle les écrans vides de ta vraie collection |
| 5 | Lot 4, lecteur | le sceau de fidélité, les chapitres |
| 6 | Lot 5, gestion | l'outil de l'administrateur au niveau du reste |
| 7 | Lot 6, TV | |
| 8 | Lot 7, finitions | en continu, puis une passe finale |
| 9 | Lot 8, comparaison | une fois les lots 1 à 4 livrés, puis à refaire à la fin |

## 5. Ce qui dépend du serveur (à transmettre à la session Architecture)

- Des métadonnées localisées : genres et rôles en français à la source.
- Pour la frise de session : les événements d'une lecture (démarrage, changements de qualité, mises en mémoire tampon).
- Pour la vue d'ensemble : un historique des lectures côté administrateur, avec leur mode.
- Les clés de tâche `media.markers` (texte encore absent du dictionnaire) et la double raison HDR, déjà signalées.

Tout le reste du plan s'appuie sur ce que le contrat fournit déjà : `focus_x`, `dominant_color`, `editions`, `trailers`, `age_rating`, `collection`, l'historique, les prévisualisations, les marqueurs et le guide TV avec ses images.

## 6. Ce que le plan ne fera pas

- Aucun chiffre, aucune statistique ni aucune capacité qui ne vienne pas du serveur.
- Aucun visuel de démonstration livré.
- Pas de lecture automatique avec le son, pas d'incitation, pas de compteur pour faire revenir.
- Rien de propre au tactile ou à la télécommande : les applications natives s'en chargeront.
