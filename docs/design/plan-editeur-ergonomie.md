# Plan : l'éditeur de modules, ergonomie et esthétique

> Écrit le 2026-11-08, après examen de l'éditeur (`web/src/features/admin/studio/`) à 1440 × 900 sur le brouillon « Flux RSS ». Demande de l'utilisateur : « travailler encore plus l'ergonomie de l'éditeur, là c'est basique. Et pas très design non plus. »
>
> **Cadre fixé** :
> - pas de bibliothèque, tout est fait par nous (décision n°5, ADR 0038) ;
> - les jetons et les primitives de `DESIGN.md` ;
> - la console de gestion est un outil : précision et constance avant l'effet ;
> - aucune valeur en dur (`npm run lint:css`, le dossier `features/admin/` est à zéro) ;
> - le premier chargement du site ne grossit pas.

## Ce qui ne va pas

Les points relevés sur l'écran, classés par gravité.

| # | Gravité | Constat | Effet pour l'auteur |
|---|---|---|---|
| 1 | Majeur | **Le canevas est un fond gris uni.** Pas de grille, pas de repère de position. Les cartes sont coupées au bord droit sans indice (« Lire… », « Cha… »). Des liens sortent du cadre à gauche. Le zoom tient en trois petits boutons dans un coin. | On perd le graphe dès qu'il dépasse l'écran. On ne sait pas où l'on est. |
| 2 | Majeur | **Les cartes se ressemblent toutes.** Une boîte sombre, un filet de couleur de 3 px, un titre tronqué (« À l'affichage d'une… »), l'identifiant technique en mono à droite (`surface_r…`). Les événements, les calculs, les appels réseau et les blocs d'écran ont le même poids. | Impossible de lire la logique d'un coup d'œil : où ça commence, ce qui touche le réseau, ce qui dessine. |
| 3 | Majeur | **Les broches ne disent pas leur type.** Rond blanc pour toute donnée, losange pour l'exécution. Les noms sont les clés internes en anglais (`params`, `position_ms`, `headers`). | On relie à l'aveugle et on découvre l'erreur après coup. Les libellés anglais tranchent avec le reste de l'interface. |
| 4 | Majeur | **Les liens sont des courbes blanches qui se croisent et traversent les cartes.** Une boucle revient sur la carte « Carte » (de `tone` vers `image`). Le chemin d'exécution et les données ont le même trait. « Ranger les cartes » laisse ces croisements. | Le graphe a l'air emmêlé, même quand il est simple. |
| 5 | Majeur | **La palette est une liste de 99 libellés en texte nu**, sur une colonne qui défile. Rien ne distingue les familles, sauf un intertitre gris. Au-dessus, la ligne des variables est écrasée : les listes déroulantes sont tronquées (« list<reco », « Une exé ») et « Retirer » est collé. | Chercher une carte demande de lire la liste. L'auteur débutant ne voit pas ce qu'une carte fait avant de l'ajouter. |
| 6 | Moyen | **L'en-tête aligne sept commandes de même poids** : Annuler, Rétablir, Ranger, Aperçu, Vérifier pour soumettre, Exporter, Installer. Plus « Enregistré » en petit gris. | Aucune action principale ne ressort. Annuler et Rétablir prennent la place de boutons, alors que ce sont des raccourcis. |
| 7 | Moyen | **Le bandeau vert « Le module passe la vérification · 12 cartes » occupe toute la largeur**, en permanence. Une erreur prend la même place, sans lien vers la carte fautive sur le canevas. | Un bon état crie. Un mauvais état ne guide pas. |
| 8 | Moyen | **Le panneau de droite déborde à l'horizontale** : « Position (ms) » et le choix du type de réglage sont coupés. Le formulaire du module est une longue colonne sans repère. Dans l'onglet « Carte », un panneau vide dit seulement « Choisissez une carte ». | Des champs à moitié visibles. Une colonne de formulaires qui fatigue. |
| 9 | Mineur | **Il n'y a pas de clavier sur le canevas** : rien pour supprimer, dupliquer, chercher une carte avec `/`, ni pour se déplacer entre les cartes avec les flèches. Pas d'aide visible sur les gestes (glisser d'une broche, Maj+clic). | L'utilisateur expérimenté perd du temps. Le débutant ne découvre pas les gestes. |
| 10 | Mineur | **La page d'accueil des brouillons est austère** : une ligne de texte par brouillon, un formulaire « Nouveau module ». Pas d'exemple pour démarrer, pas d'état du brouillon (vérifié, installé, soumis). | Le premier pas est le plus froid de l'éditeur. |

Ce qui marche, et qu'on garde :
- **la vérification en direct** ;
- **l'essai pas à pas** dans le même écran ;
- **« Ce que verra l'administrateur »** ;
- **l'aperçu des écrans** ;
- **le langage visuel de la console**, que l'éditeur partage déjà : surfaces, typographie, boutons.

Le problème n'est pas l'identité : c'est que le canevas, cœur de l'éditeur, n'a pas encore de dessin à lui.

## La direction

**Un établi éclairé dans la salle sombre.** La console reste sobre. Le canevas devient l'endroit où la couleur et la forme portent du sens :
- **la forme dit le rôle de la carte** ;
- **la couleur dit sa famille et le type des données** ;
- **le trait dit le chemin**.

Rien de décoratif : chaque marque se lit. On s'inspire de la lisibilité des éditeurs à nœuds connus, dont les blueprints que l'utilisateur cite, sans en copier l'apparence. On reste dans les jetons de ProtoFlix : surfaces grises, `--hue-*`, `--ease-cine`.

## Le plan, par étapes

Chaque étape se livre seule, avec ses tests. On vérifie à l'écran à 1440 × 900 et à 1280 × 720.

### Étape 1 — Le canevas lisible (points 1, 2, 3, 4)

C'est le plus visible et le plus utile.

1. **Un fond qui situe.**
   - Une grille de points discrète, en `--border-subtle`, qui suit le zoom et le déplacement.
   - Un cadre qui n'avale plus les cartes : on peut défiler au-delà du graphe.
   - Une **mini-carte** dans un coin : le graphe entier en silhouettes, le cadre visible, un clic pour y aller.
   - Une barre de zoom regroupée : moins, pourcentage, plus, « tout voir », dans une pastille flottante (`--float-bg`, `--float-ring`).
2. **Quatre silhouettes de cartes, une par rôle.**
   - **Événement** : un en-tête plein, teinté de la couleur de famille, avec une encoche à gauche (rien n'entre), sur la gauche du graphe.
   - **Action** : avec une entrée et une sortie d'exécution, le corps standard.
   - **Calcul pur** : sans exécution, plus compacte, aux coins plus ronds, sans en-tête coloré, seulement une pastille de famille.
   - **Bloc d'écran** : une vignette du bloc dessinée en petit dans la carte (titre, image, ligne).
   - Le titre ne se tronque plus : la carte prend la largeur de son titre, avec un plafond, puis un retour à la ligne.
   - L'identifiant technique passe dans l'inspecteur.
3. **Une couleur par famille de cartes**, prise dans de nouveaux jetons `--hue-card-*` (événements, déroulement, texte, listes, réseau, écrans, stockage, réglages). Mêmes règles de contraste que les `--hue-*` existants, et les dérivés par `color-mix`. Les cartes réseau portent une petite icône de globe : l'auteur voit d'un coup d'œil ce qui sort.
4. **Des broches typées.**
   - Une couleur et une forme par type :
     - rond plein pour une valeur ;
     - rond creux pour une valeur facultative ;
     - carré pour une liste ;
     - losange pour l'exécution ;
     - cadenas pour un secret.
   - La légende tient dans un panneau repliable du canevas.
   - Les libellés viennent du catalogue des cartes, en français (`cards.json` gagne `label.fr` et `label.en` par broche), avec la clé technique en info-bulle.
   - Pendant qu'on tire un lien, **les broches compatibles s'allument et les autres s'éteignent**.
5. **Des liens qui se lisent.**
   - L'exécution est un trait épais, clair, qui va de gauche à droite.
   - Les données sont un trait fin, de la couleur du type.
   - Un lien qui reviendrait sur sa propre carte est tracé en contournant la carte, avec une marge, au lieu de faire une boucle dessus.
   - Au survol d'une carte, ses liens ressortent et les autres pâlissent.
   - Pendant l'essai, le chemin parcouru s'allume étape par étape (`--ease-cine`), avec les valeurs sur les liens, comme aujourd'hui.
6. **Un rangement meilleur** (`layout.ts`) :
   - les couches se placent par le chemin d'exécution, les calculs purs au plus près de la carte qui les lit ;
   - l'ordre dans chaque couche réduit les croisements, par la méthode du barycentre ;
   - « Ranger » s'anime de l'ancienne position à la nouvelle.

### Étape 2 — Trouver et ajouter une carte (point 5, une partie du point 9)

1. **Une palette par familles repliables**, chacune avec sa couleur et son icône. Chaque entrée montre en une ligne ce que fait la carte (le résumé existe déjà pour la fiche du relecteur).
2. **Un aperçu au survol et au focus** : la silhouette de la carte avec ses broches, avant de la poser.
3. **Un ajout rapide sur le canevas.**
   - `/` ou un double-clic dans le vide ouvre une recherche à l'endroit du pointeur.
   - Lâcher un lien dans le vide ouvre la même recherche, **filtrée sur les cartes dont une broche accepte ce type**, et relie la carte choisie.
   - C'est le geste qui fait gagner le plus de temps.
4. **Les variables et les fonctions passent dans un onglet « Structure »** de la colonne de gauche, avec une ligne par variable : nom, type en pastille, menu « ⋯ ». Plus de listes déroulantes écrasées.

### Étape 3 — L'en-tête et l'état (points 6, 7)

1. **Une seule action principale** : « Essayer », qui ouvre l'onglet Essai et lance l'essai.
   - « Installer sur ce serveur » devient l'action principale une fois l'essai réussi.
   - « Vérifier pour soumettre » et « Exporter » vont dans un menu « Publier ».
   - « Aperçu » devient un onglet du panneau de droite, à côté d'« Essai ».
   - Annuler et Rétablir deviennent deux icônes avec info-bulle et `Ctrl+Z` / `Ctrl+Maj+Z`.
2. **Un état compact à côté du nom du module** : une pastille « ✓ vérifié · 12 cartes » ou « 2 problèmes ».
   - Un clic sur la pastille liste les problèmes ; un clic sur un problème centre le canevas sur la carte fautive et la sélectionne.
   - La carte fautive porte un liseré `--danger` et un point d'alerte.
   - Le bandeau pleine largeur disparaît.
3. **« Enregistré »** devient un petit indicateur avec l'heure, qui passe par « Enregistrement… ».

### Étape 4 — Le panneau de droite (point 8)

1. **Une largeur réglable** : on glisse le bord, avec un minimum et un maximum, et la largeur choisie est retenue. Plus rien ne déborde à l'horizontale : les champs passent en une colonne sous un seuil (requête de conteneur).
2. **L'onglet « Module » en sections repliables**, avec un sommaire en tête :
   - Identité ;
   - Réglages ;
   - Images ;
   - Ce que verra l'administrateur.
3. **L'onglet « Carte », quand rien n'est choisi**, montre le résumé du module : ses événements, ce qu'il contacte, ce qu'il garde. Ce sont les données de la fiche du relecteur, avec des liens qui sélectionnent les cartes. Fini le panneau vide.
4. **L'inspecteur d'une carte** :
   - l'en-tête de la carte en couleur de famille ;
   - sa phrase en clair (« Requête HTTP : GET l'adresse du réglage feed_url ») ;
   - ses réglages ;
   - un commentaire ;
   - « Arrêt pendant l'essai » en interrupteur (primitive `Switch`) ;
   - « Retirer la carte » en action discrète en bas, avec `Suppr`. Le gros bouton rouge plein disparaît.

### Étape 5 — Le clavier et les gestes (point 9)

- `Suppr` retire la sélection.
- `Ctrl+D` duplique la sélection.
- `Ctrl+C` et `Ctrl+V` copient et collent, entre brouillons aussi.
- `F` cadre la sélection, `Maj+F` cadre tout.
- Les flèches passent d'une carte à sa voisine par les liens ; `Entrée` ouvre l'inspecteur.
- Sélection au lasso, et déplacement de plusieurs cartes à la fois.
- Une aide `?` liste les raccourcis. Une ligne d'astuce discrète en bas du canevas change selon ce que l'on fait (« Glissez depuis une broche pour relier »).
- Le focus clavier reste visible sur les cartes et les broches (`--tone-mark`), comme le veut `PRODUCT.md`.

### Étape 6 — Le premier pas (point 10)

1. **Les brouillons en cartes** :
   - le nom ;
   - l'identifiant ;
   - une miniature du graphe, en silhouettes ;
   - l'état (brouillon, vérifié, installé, soumis) ;
   - la date de dernière modification.
2. **« Partir d'un exemple »**, avec les exemples livrés (`api/blueprints/examples/`) : « Flux RSS sur l'accueil », « Un écran avec un formulaire ». Chaque exemple montre ce qu'il fait, en une phrase et une image dessinée.
3. **Un brouillon vide n'est plus vide** : il contient l'événement le plus courant, posé et sélectionné, et la ligne d'astuce dit quoi faire ensuite.

### Étape 7 — Finition

- Les entrées des cartes et des liens en cascade à l'ouverture (`--i`).
- Une transition au rangement.
- Le chemin de l'essai qui s'allume.
- Tout cela tombe à zéro avec `prefers-reduced-motion`.
- Une passe de contraste sur les nouvelles couleurs de famille et de type, au moins 3:1 pour les traits et les formes, et 4,5:1 pour les textes.
- `DESIGN.md` reçoit une section « Éditeur de modules » : silhouettes, broches, liens, jetons `--hue-card-*`.

## Ordre conseillé et poids

| Étape | Ce qu'elle change pour l'auteur | Taille |
|---|---|---|
| 1. Canevas lisible | La logique se lit d'un coup d'œil | La plus grosse (`Canvas.tsx`, `layout.ts`, jetons, catalogue) |
| 3. En-tête et état | On sait quoi faire ensuite, et où est l'erreur | Petite |
| 2. Trouver une carte | On construit deux fois plus vite | Moyenne |
| 4. Panneau de droite | Plus de champs coupés ni de colonne sans fin | Moyenne |
| 5. Clavier | L'utilisateur expérimenté va vite ; l'accessibilité au clavier est tenue | Moyenne |
| 6. Premier pas | Un début accueillant | Petite |
| 7. Finition | La sensation de qualité | Petite |

Pour aller plus vite, on peut faire **3 avant 1** : c'est un gain rapide et visible. **1** reste le cœur.

## Ce qu'on ne fait pas

- **Pas de bibliothèque de graphe ni d'animation** (décision n°5).
- **Pas de mode clair propre à l'éditeur** : il suit le thème de la console.
- **Pas d'édition sur téléphone** : l'éditeur reste présentable sur une petite largeur, en lecture seule, comme le dit `PRODUCT.md` pour les tâches lourdes.

## Comment on saura que c'est mieux

- **Un essai avec une personne qui n'a jamais vu l'éditeur** : refaire le module RSS à partir d'un brouillon vide, chronométré, avant et après. C'est l'essai d'utilisabilité encore dû au lot 5. Fait le 2026-12-12, voir ci-dessous.
- **Une critique notée avant et après**, avec les mêmes heuristiques. Aujourd'hui : 21/40.

## Essai d'utilisabilité du 2026-12-12

**Conditions** : serveur 1.3.0 jetable sur Zetta, fenêtre de 1440 × 900, en français. La personne est un agent neuf, sans aucune connaissance de l'éditeur ni du code : c'est un substitut, pas un vrai débutant. Consigne : une rangée d'accueil avec les titres du flux RSS du journal, en partant d'un module vide. La vue TV et l'anglais n'ont pas été essayés.

**Résultat** : réussi sans aide, en environ 50 actions.

| Étape | Temps |
|---|---|
| Éditeur ouvert | 0 min 57 |
| Premier résultat dans l'essai | 4 min 43 |
| Module installé | 5 min 05 |
| Rangée vue sur l'accueil | 5 min 46 |
| Seconde version, limitée à 8 titres | 8 min 45 |

**Corrigé le jour même**, et revu dans le navigateur sur le même serveur :

- la pastille « 1 problème » ouvrait une liste que l'en-tête rognait ;
- le champ « Pourquoi contacter … ? » n'était pas marqué obligatoire ;
- « Essayer » et « Installer » étaient éteints sans raison dite ;
- « limiter » et « premiers » ne trouvaient pas « Prendre une partie » ;
- un lien refusé ne disait rien ;
- « Activez-le » s'affichait même pour un module déjà actif, et l'accueil gardait l'ancienne version ;
- « Rangée de cartes » s'étalait en grille sur l'accueil, avec son titre deux fois ;
- le moteur paraissait éteint ; deux textes renvoyaient l'un à l'autre pour ajouter un écran.

**Reste** :

- proposer les champs connus d'une valeur (titre, date, image d'un flux) au lieu de les faire taper de mémoire, et guider le choix du type d'une valeur ;
- un maximum réglable sur « Rangée de cartes » elle-même ;
- « Surface » dans les noms de cartes, quand l'éditeur dit « écran » partout ailleurs ;
- les points de lien trop petits sous 50 % de zoom ;
- un essai avec une vraie personne, la vue TV et l'anglais.
