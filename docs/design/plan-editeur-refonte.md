# Éditeur de modules : revue complète et plan d'amélioration

Revue du 2026-11-08, sur la branche `claude/createur-de-modules-a9af2d` (7c10931). L'éditeur a été parcouru dans le navigateur à 1440 × 900 avec les deux exemples (« Flux RSS à l'accueil », 62 cartes ; « Tour des écrans », 169 cartes), et son code relu (`web/src/features/admin/studio/`, environ 12 000 lignes). Le détecteur de design ne relève rien : les jetons sont respectés partout. Les problèmes sont de structure et d'usage, pas de style.

Mode de la surface : **Operate**. L'administrateur fabrique un module ; la réussite, c'est un module qui marche, compris par quelqu'un qui n'a jamais programmé (PRODUCT.md : « partir du principe que l'utilisateur est bête »).

## Le constat

### Note (heuristiques de Nielsen)

| # | Heuristique | Note | Le point principal |
|---|---|---|---|
| 1 | État du système visible | 3 | La pastille « Vérifié · 169 cartes » et l'enregistrement sont clairs ; l'essai ne montre pas ce qu'il produit à l'écran |
| 2 | Langage de l'utilisateur | 2 | `ev_row · row`, `itm_…`, « Paramètres (JSON) », `list<record>`, `.pfmod`, « écran * : row » en texte libre |
| 3 | Contrôle et liberté | 3 | Annuler, rétablir, Échap partout ; « Dessiner cet écran » repart de zéro sans prévenir |
| 4 | Cohérence | 2 | Quatre façons d'essayer ; « Écrans » désigne deux choses ; 169 cartes en haut, 150 à droite |
| 5 | Prévention des erreurs | 3 | Vérification continue, suppression demandée deux fois ; des identifiants tapés à la main |
| 6 | Reconnaître plutôt que se souvenir | 2 | La hiérarchie des blocs est sous la palette ; les références (écran, œuvre) se tapent de mémoire |
| 7 | Souplesse et rapidité | 3 | Raccourcis, lasso, recherche rapide, menus contextuels ; rien pour réduire un grand graphe |
| 8 | Esthétique et sobriété | 2 | En-tête à 4 boutons et 5 icônes ; graphe de 150 cartes illisible ; consignes permanentes sur le canevas |
| 9 | Récupérer d'une erreur | 3 | Les problèmes disent quoi faire et mènent à la carte ; l'aperçu dit « Le flux ne répond pas » sans dire où le régler |
| 10 | Aide | 3 | Fiche détaillée par carte au survol et dans la recherche ; rien pour les blocs d'écran ni pour les types |
| | **Total** | **26/40** | **Acceptable** : une bonne base, des problèmes sérieux avant que ce soit agréable |

### Ce qui marche

- **La fiche de carte.** Au survol ou dans la recherche rapide, chaque carte dit à quoi elle sert, quand l'utiliser et comment, avec ce qu'elle donne. C'est mieux que l'aide d'Unreal et c'est la force de l'outil.
- **La sélection qui éclaire.** Choisir une carte assombrit le reste et garde ses fils : on voit d'un coup ce qui est relié.
- **La vérification continue.** La pastille d'état mène à la carte fautive, en français, avec ce qu'il faut faire.

### Les problèmes, par gravité

**[P0] L'onglet Écrans est vide pour tous les exemples.** Il s'ouvre en premier, mais les deux exemples font leurs écrans dans la logique : chaque écran affiche « Cet écran est construit dans la logique » et un bouton. « Dessiner cet écran » repart d'une section vide : le travail existant n'est ni montré ni repris. Le premier contact avec le concepteur est donc un écran noir.

**[P1] Un grand graphe ne se lit pas.** « Tour des écrans » met 150 cartes dans le graphe principal : les fils traversent tout, « Tout voir » bute sur le zoom minimum (25 %) sans tout montrer, et à ce zoom plus rien ne se lit. Le plan en bas à gauche n'est qu'une bande de rectangles. Et au zoom par défaut (70 %), les noms des broches font environ 8 pixels.

**[P1] Quatre façons d'essayer, et un en-tête trop chargé.** « Aperçu » (une fenêtre), « Essayer » (un bouton), l'onglet « Essai » (un formulaire), la case « Avec des exemples » (dans le concepteur) : quatre chemins pour une seule question, « qu'est-ce que ça donne ? ». L'en-tête porte en plus « Publier », qui ne publie rien (il vérifie et exporte), « Installer sur ce serveur », et cinq icônes sans texte. Le titre du module y est tronqué (« Tour des écr… »).

**[P1] Des identifiants à la place des choses.** L'essai demande « Œuvre (identifiant) `itm_…` » et des « Paramètres (JSON) ». L'événement s'affiche `ev_row · row`. La carte « À l'affichage d'une surface » demande « écran * » dans un champ texte, où il faut taper `row`. Les variables ont pour types `list<record>` et `json`. Une personne qui ne programme pas ne peut pas répondre à ces questions.

**[P1] Ouvrir un brouillon prend plusieurs secondes.** Chaque carte entre avec 25 ms de décalage : 150 cartes font presque 4 secondes d'animation à chaque ouverture, pendant lesquelles le canevas paraît vide.

**[P2] Des panneaux empilés.** En Logique, le panneau gauche enchaîne graphes, variables, recherche et les 99 cartes dans un seul défilement. Dans le concepteur, la hiérarchie des blocs est sous la palette : on ne la trouve qu'en descendant. L'onglet Module entasse six sections (identité, réglages, images, écrans, demandes, ce que verra l'administrateur) dans 300 pixels de large, et ses « Écrans » (les emplacements déclarés) ne sont pas ceux de l'onglet Écrans.

**[P2] La page des brouillons ne dit pas où en est chaque module.** Un brouillon montre le dessin de son graphe, pas son apparence ni son état (vérifié, problèmes, installé, version). Pour un grand graphe, ce dessin est une diagonale de traits. Les exemples n'ont pas d'image du tout, et « 169 cartes » intimide plus qu'il n'informe.

**[P2] Le panneau de droite répète au lieu de résumer.** Sans carte choisie, il liste six fois « À l'affichage d'une surface » ; il faudrait « Écran *Notes* : 3 cartes ».

**[P3] Des détails.**
- Les consignes « Clic droit ou double-clic… » restent en permanence en haut du canevas.
- Le cadre du concepteur ne ressemble pas à l'endroit où l'écran s'affichera (rangée de l'accueil, page, TV).
- Choisir « Chiffres » laisse le panneau de droite vide.
- On ne voit pas l'historique des modifications d'un brouillon.

### Deux personnes qui essaient

**Jordan, qui n'a jamais programmé**, part de l'exemple RSS. L'onglet Écrans lui dit que tout est « dans la logique ». En Logique, il voit 62 cartes reliées. Il clique « Aperçu » : « Le flux ne répond pas », sans savoir que l'adresse du flux se règle dans l'onglet Essai. Il abandonne avant d'avoir changé quoi que ce soit.

**Alex, qui connaît les blueprints**, ouvre « Tour des écrans » et attend 4 secondes. « Tout voir » ne montre pas tout. Il cherche à replier une partie du graphe en fonction : rien. Il cherche des points de renvoi pour ranger les fils : rien. Il veut choisir l'écran d'une carte dans une liste : il faut le taper.

## Le plan

**Avancement (2026-11-08).** Lots A à F faits. Les deux exemples ont leurs écrans dessinés : 62 → 50 cartes pour le flux RSS, 169 → 112 pour la « Tour des écrans ». En chemin, le format 2 a gagné « montrer sous condition » et le ton lié (ADR 0037). Les questions ouvertes ont été tranchées ainsi :
- l'essai refait les vraies requêtes, 600 ms après la dernière modification, la précédente annulée ;
- un écran repris n'est jamais mixte : tout ce que la logique calculait devient une valeur de l'écran, et ses autres fins (avertissement, état vide) restent des « Rendre une page ».
- lot C : un point de renvoi est une donnée du format 2 (`via` sur un lien), que le moteur ignore ; le moteur du format 1 l'aurait refusée. Le zoom descend à 10 % ; sous 55 %, les cartes ne montrent que leur titre, et sous 30 %, seuls les titres des cadres restent. Le rangement par événement place ses bandes en colonnes, au plus près des proportions de l'écran.
- lot D : les paramètres d'un essai restent du JSON sous « Avancé ». Seule l'œuvre a son sélecteur : c'est la seule entrée qu'un auteur ne peut pas deviner.

Sept lots, chacun livrable et vérifiable seul. L'ordre suit la gravité, sauf le lot A, petit, qui prépare la place des autres.

### Lot A — Un seul chemin pour essayer, un en-tête calme

- L'en-tête garde : retour, nom du module en entier, les modes (Écrans, Logique, Module), la pastille d'état, l'enregistrement, et deux boutons : **Essayer** (principal) et **Installer**. « Vérifier pour soumettre » et « Exporter » vont dans un menu « ⋯ ». Les cinq icônes sont regroupées dans une barre d'outils du canevas, avec leur nom au survol et leur raccourci.
- **Essayer** ouvre un tiroir en bas de l'éditeur, comme le « Play » d'Unreal : à gauche, l'écran rendu (site ou TV) ; à droite, le déroulé pas à pas et les requêtes. Le tiroir remplace la fenêtre Aperçu et l'onglet Essai. Il reste ouvert pendant qu'on modifie, et se relance à chaque changement.
- Les réglages de l'essai (adresse du flux, langue, public) sont dans le tiroir, au-dessus du rendu. Quand un réglage manque, le message le dit et place le curseur dans le champ.

*Fini quand* on peut changer une carte et voir l'écran changer sans ouvrir de fenêtre.

### Lot B — Les écrans d'abord (le P0)

- Le concepteur montre **tous** les écrans. Un écran fait dans la logique s'affiche rendu, en lecture seule, avec un bandeau « Fait dans la logique : modifiez-le dans ses cartes », un bouton qui y mène, et un autre qui le dessine.
- « Dessiner cet écran » **reprend** les blocs que la logique produit (le rendu d'un essai donne leur arbre) au lieu de repartir de zéro, et prévient avant de remplacer.
- Les deux exemples sont redessinés : leurs écrans dans le concepteur, leur logique réduite à ce qui calcule. Le graphe du « Tour des écrans » passe de 150 cartes à un graphe principal court et des fonctions.
- Le cadre du concepteur montre le contexte réel : une rangée de l'accueil entre deux rangées grisées, une page avec l'en-tête du site, l'écran de la TV à 1920 × 1080 réduit.

*Fini quand* les deux exemples s'ouvrent sur des écrans dessinés et remplis.

### Lot C — Lire et ranger un grand graphe

- **Zoom par niveaux.** Sous 55 %, une carte devient un bloc de sa couleur avec son titre en grand ; les cadres de commentaire affichent leur titre en très grand. Le zoom descend jusqu'à 10 %, et « Tout voir » montre vraiment tout.
- **Les fils qui comptent.** Au survol d'une carte, ses fils s'éclairent et les autres pâlissent. Un **point de renvoi** se pose par double-clic sur un fil, pour le faire passer où l'on veut.
- **Replier en fonction.** Sur une sélection : « Faire une fonction de ces cartes ». Les entrées et sorties sont déduites des fils coupés.
- **Ranger par événement.** « Ranger » place chaque point de départ et sa suite dans une bande, avec un cadre à son nom (« Écran Notes, à l'affichage »).
- **Le plan.** Il montre les cadres et les points de départ par leur nom, et se replie.
- **L'ouverture.** L'entrée des cartes dure 300 ms au total, quel que soit leur nombre, et seulement à la première ouverture. Le zoom de départ est celui où le texte se lit (au moins 85 %), centré sur le premier point de départ.

*Fini quand* le « Tour des écrans » se parcourt sans se perdre, et s'ouvre en moins d'une seconde.

### Lot D — Dire les choses avec des mots

- Chaque référence se choisit dans une liste, jamais en tapant un identifiant : l'écran d'une carte (avec le nom de l'écran), l'œuvre d'un essai (recherche dans la bibliothèque, avec l'affiche), le réglage lu, la variable.
- Les paramètres d'un essai sont un formulaire déduit de l'événement, pas du JSON. Le JSON reste derrière « Avancé ».
- Les types reçoivent des noms : « Texte », « Nombre », « Oui ou non », « Date », « Fiche », « Liste de fiches », « Œuvre ». Chacun a une petite fiche au survol, comme les cartes.
- Les identifiants (`ev_row`, `feed_url`, `x.…`) passent en petit, à côté du nom, ou dans « Avancé ».
- Le vocabulaire s'unifie : « écran » pour ce qui s'affiche, « emplacement » pour l'endroit où il s'affiche (rangée de l'accueil, page, fiche d'une œuvre). Les 169 et 150 cartes se réconcilient : un seul compte, celui du module entier.

*Fini quand* on peut faire un module et l'essayer sans lire un seul identifiant.

### Lot E — Des panneaux à leur place

- **Panneau gauche en deux parties, séparées par une poignée.** En haut, « Mon module » : écrans, graphes, variables. En bas, la bibliothèque (blocs dans le concepteur, cartes dans la logique), avec sa recherche. Dans le concepteur, la hiérarchie remplace « Mon module » quand un écran est ouvert. Elle est toujours visible, comme dans l'éditeur de widgets d'Unreal.
- **Module devient un mode**, à côté d'Écrans et de Logique, en pleine largeur : une colonne de sections (Identité, Réglages, Images, Ce qu'il demande, Ce que verra l'administrateur) et le formulaire à côté. Les emplacements se déclarent dans Écrans, plus dans Module.
- **Panneau droit sans sélection :** le module résumé par écran (« Notes : affichage, 2 actions »), chaque ligne menant au point de départ.
- Les consignes du canevas n'apparaissent que tant qu'il est vide, puis en ligne d'aide discrète dans la barre du bas.

*Fini quand* chaque panneau tient sans défilement inutile à 1440 × 900, et reste utilisable à 1280 × 720.

### Lot F — La page des brouillons

- **Chaque brouillon** montre la vignette de son premier écran, rendue avec les exemples, à la place du dessin du graphe. Il porte aussi son état (vérifié, *n* problèmes, installé en version *x*, modifié depuis l'installation) et sa date.
- **Les exemples** ont la même vignette, ce qu'on y apprend (« un flux dans une rangée », « tous les blocs d'un écran ») et une durée de prise en main à la place du nombre de cartes.
- **Une première visite** (aucun brouillon) met les exemples en avant, avec une phrase : « Partez d'un exemple, changez-le, essayez-le. »
- **« Nouveau module »** devient un bouton qui ouvre un court dialogue (nom, point de départ : vide ou exemple). Les brouillons prennent toute la largeur.

*Fini quand* on sait, sans ouvrir un brouillon, à quoi il ressemble et s'il marche.

### Lot G — Finitions et accessibilité

- Panneau droit utile pour chaque bloc : « Chiffres » montre ses chiffres et permet d'en ajouter.
- Historique d'un brouillon : la liste des enregistrements, avec retour à l'un d'eux.
- Contraste des cartes assombries et des broches vérifié à 4,5:1. Parcours complet au clavier dans le concepteur (choisir un bloc, le déplacer, le régler). Annonces pour les lecteurs d'écran à chaque ajout, suppression et liaison.
- Une nouvelle revue de l'éditeur, avec la même grille, pour mesurer l'écart à ces 26/40.

## Ce qui ne change pas

Les jetons et le monde visuel de `DESIGN.md`, le format des modules (ADR 0037, format 2), les fiches de cartes, les raccourcis existants, et le principe : aucun code tiers dans le navigateur, tout passe par le moteur officiel confiné.

## Questions ouvertes

- **Le tiroir d'essai (lot A) rend l'écran avec le moteur, côté serveur, à chaque modification.** Il faut un délai (environ 400 ms après la dernière frappe) et un plafond, pour qu'un flux lent ne bloque pas l'édition. Une requête réseau réelle à chaque frappe, ou des réponses gardées tant que les réglages de l'essai ne changent pas ?
- **Reprendre un écran fait dans la logique (lot B)** suppose que ses blocs se traduisent en widgets. Les blocs qui dépendent de valeurs calculées deviennent des liaisons. Ceux qui n'ont pas d'équivalent dans le concepteur restent dans la logique, et l'écran devient mixte. Mixte acceptable, ou tout ou rien ?
