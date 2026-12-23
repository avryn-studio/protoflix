# Design

Référence du langage visuel du client web (`web/`). Elle décrit ce qui existe dans le code : les jetons (`web/src/styles/tokens.css`), le mouvement partagé (`web/src/design/motion.module.css`) et les primitives (`web/src/design/primitives/`). Le contexte produit est dans [PRODUCT.md](PRODUCT.md), le plan d'architecture dans [docs/architecture/frontend.md](docs/architecture/frontend.md) (§3.7 pour le système de design).

## Le monde

- **Une salle sombre.** Fond presque noir et neutre (`--bg` #0a0a0b), surfaces grises superposées par élévation (`--surface-1` à `--surface-3`), sans teinte bleue. Le contenu (affiches, images de fond) apporte la couleur ; l'interface reste en retrait.
- **La couleur vient du titre.** Sur l'accueil, `--tone` et `--ambient` prennent la couleur du film mis en avant. Ailleurs, le ton est un gris neutre. Le rouge de la marque (`--accent`) est réservé au logo et aux pastilles d'alerte.
- **Chaque sorte de contenu a sa couleur** (`--hue-movies`, `--hue-series`, `--hue-music`, `--hue-books`, `--hue-personal`, `--hue-private`) et chaque module la sienne (`--hue-downloads`, `--hue-debrid`, `--hue-freebox`, `--hue-iptv`, `--hue-tmdb`, `--hue-musicbrainz`), les fonctions du serveur et les modules de sorte inconnue `--hue-system`. Une page ou une carte la reçoit dans `--hue`, et ses dérivés se font par `color-mix(in oklab, var(--hue) N%, …)`.
- **Des scènes dessinées, jamais des visuels de démonstration.** Quand il n'y a pas d'image, l'interface dessine (dégradés, formes, icônes) plutôt que d'afficher une affiche TMDB d'exemple. Sur un vrai serveur, on n'affiche que ce que le serveur renvoie.
- **La console de gestion est un outil.** Elle vise la lisibilité et la constance : mêmes boutons, mêmes interrupteurs, mêmes panneaux partout. La personnalité tient aux détails (la couleur du module, une entrée en cascade), pas à la mise en page.

## Jetons

Toute valeur visuelle passe par `tokens.css`. `npm run lint:css` compte, feuille par feuille, les valeurs écrites en dur : couleurs hexadécimales, `cubic-bezier`, tailles de police en `px` et `z-index` de 2 ou plus. Le compte peut baisser, jamais monter, et une nouvelle feuille part de zéro. La base est dans `web/scripts/css-debt.json` ; après avoir remboursé de la dette, `npm run lint:css -- --update` l'enregistre. Les dossiers `design/`, `features/admin/` et `features/downloads/` sont à zéro.

| Famille | Jetons | Règle |
| --- | --- | --- |
| Surfaces | `--bg`, `--bg-elevated`, `--surface-1…3`, `--surface-hover`, `--float-bg` | une marche d'élévation par niveau d'empilement |
| Bordures | `--border-subtle`, `--border`, `--border-strong`, `--float-ring` | tracées en `box-shadow: inset 0 0 0 1px`, pas en `border`, pour ne pas décaler la mise en page |
| Texte | `--text`, `--text-secondary`, `--text-muted`, `--text-dim` ; `--on-fill` (sur un aplat coloré), `--on-contrast` (sur l'aplat blanc) | tous au moins 4,5:1 sur chaque surface jusqu'à `--surface-3` ; `--text-dim` est le texte le plus discret, jamais en dessous |
| Ton | `--tone`, `--tone-hover` (aplats sous texte blanc), `--tone-mark` (traits fins : focus, progression, curseur) | `--tone-mark` reste clair |
| Sens | `--success`, `--warning`, `--danger`, `--info`, `--gold`, `--violet`, chacun avec `-soft` ; `--danger-fill` sous un chiffre ou un texte blanc | un état, jamais une décoration |
| Couleurs de contenu | `--hue-*`, `--hue-job-*` (sortes de tâches) | passées à un composant par `--hue` |
| Éditeur de modules | `--hue-card-*` (familles de cartes), `--pin-*` (types des broches) | la famille colore l’en-tête et l’icône d’une carte ; le type colore la broche et les liens qui en partent |
| Typographie | `--font-sans` (Geist), `--font-title` (Big Shoulders Display, en capitales : seulement les titres d’œuvre sans logo, chargée à leur premier affichage), `--font-mono` ; `--fs-3xs` 10 px … `--fs-2xl` 32 px, `--fs-display` | chiffres en colonnes : classe `tabular` |
| Espacement | `--sp-1` 4 px … `--sp-16` 64 px ; `--page-gutter`, `--inset` | base 4 px |
| Rayons | `--r-sm` 6, `--r-md` 10, `--r-lg` 14, `--r-xl` 18, `--r-pill` | |
| Couches | `--z-raised` 2, `--z-sticky` 20, `--z-rail` 30, `--z-overlay` 50, `--z-modal` 60, `--z-toast` 70 | pas de valeur intermédiaire : une nouvelle couche prend un nom ici. Les valeurs -2 à 1 ordonnent l'intérieur d'un composant isolé (`isolation: isolate`) |

## Mouvement

- **Courbes** : `--ease-cine` (départ vif, longue arrivée : cartes, panneaux, cascades) est la courbe de la maison ; `--ease-out` pour les retours d'état courts ; `--ease-in` pour ce qui quitte l'écran.
- **Durées** : `--dur-fast` 140 ms (survol, couleur), `--dur` 240 ms (état), `--dur-enter` 560 ms (entrées), `--dur-slow` 700 ms.
- **Entrées** : `motion.module.css` fournit `.rise`, `.fade`, `.pop`, `.spin`, `.ping`, à composer (`composes: rise from '…/motion.module.css'`), car les `@keyframes` des CSS Modules sont locales. Une cascade se règle par `--i` (50 ms par rang).
- **Mouvement réduit** : avec `prefers-reduced-motion`, les durées des jetons tombent à 0 et chaque animation propre à une feuille a son bloc `@media (prefers-reduced-motion: reduce)`.
- Un mouvement accompagne un changement (apparition, déplacement, état). Pas d'animation en boucle hors des indicateurs « en cours ».

## Primitives

Dans `web/src/design/primitives/`, testées dans `primitives.test.tsx` (focus, clavier, liaisons d'accessibilité). Une page n'en recopie pas le style.

| Primitive | Usage | Ce qu'elle garantit |
| --- | --- | --- |
| `Button` | toute action. Variantes `contrast` (blanc : l'action principale d'un écran de gestion ou d'une modale), `primary` (couleur du ton : l'accueil, le lecteur), `secondary`, `ghost`, `subtle`, `danger` (destructif, toujours confirmé). Tailles `sm` 32, `md` 40, `lg` 52 | `busy` désactive et montre un indicateur ; anneau de focus visible. `buttonClass(variant, size)` donne le même rendu à un `Link` |
| `IconButton` | action représentée par une icône seule | nom accessible obligatoire, info-bulle |
| `Switch` | réglage tout ou rien appliqué tout de suite | `role="switch"`, nom (visible ou `label`), `hue` pour la couleur du module |
| `Segmented` | un choix parmi deux à cinq valeurs visibles | groupe radio : un seul arrêt de tabulation, flèches, Début et Fin |
| `Dialog` | toute surface modale ; `placement="side"` pour un panneau latéral | focus entrant (`data-autofocus`, `autoFocus` respecté, sinon le premier contrôle), Tab piégé, Échap ferme seulement la modale du dessus (même imbriquée), fond `inert` et sans défilement, focus rendu à la fermeture ; `dismissable={false}` pendant une saisie |
| `Field`, `TextInput`, `Select` | champs de formulaire | libellé lié, aide et erreur annoncées (`aria-describedby`), `aria-invalid` ; `inline` pour un contrôle court à côté de son libellé |
| `EmptyState` | rien à montrer | icône, titre, texte, action ; ton `calm` quand le vide est une bonne nouvelle (aucune tâche en échec) |
| `Skeleton` | contenu en chargement | formes `line`, `poster`, `card`, `circle`, à la taille du contenu attendu |
| `toast()` et `<Toaster/>` | confirmation brève, éventuellement annulable | une seule notice à la fois, `role="status"`, 3,2 s ou 6 s avec action. Le Toaster est monté une fois dans `AppShell` |

Le lecteur garde pour l'instant ses propres surimpressions (notices, panneaux) : elles passeront sur ces primitives au lot F4.

### Tuiles de module

Les modules (installés, catalogue) se présentent en **mur de tuiles** rangé par famille (`ModuleTile.tsx` : `Family`, `Tile`, `TileState`), au gabarit des cartes de bibliothèque : bandeau à grand pictogramme incliné, `--surface-1`, `--r-xl`, entrée en cascade. Une tuile reçoit la couleur de son module dans `--hue`.

- **Les lumières.** Un module allumé colore son bandeau et sa marque (`data-lit`) ; éteint, il reste gris. Le passage se fait en `--dur-slow`, `--ease-cine`, sans mouvement quand il est réduit.
- **Une tuile, un clic.** Toute la tuile ouvre la fiche (`button.open` étiré, z 1) ; l’interrupteur, dans le coin bas droit, est au-dessus (`--z-raised`) et ne l’ouvre pas. L’état se lit en toutes lettres au pied (point, avertissement, erreur), jamais par la seule couleur.
- **La fiche** s’ouvre dans un `Dialog placement="side" size="wide"`, l’adresse la garde (`?module=`), le même bandeau en tête, en plus grand. Un parcours d’activation s’empile par-dessus.
- **Clavier.** Les flèches vont de tuile en tuile dans le mur (`moveInWall`, géométrique pour ↑ ↓) sans rien ouvrir ; Entrée ouvre.

## Règles d'écriture

- Pas de valeur visuelle en dur hors de `tokens.css` (voir `lint:css`).
- Un contrôle interactif a un focus visible (`:focus-visible`, contour de 2 px en `--tone-mark` ou dérivé de `--hue`).
- Toute modale passe par `Dialog` : pas de gestion locale d'Échap, de portail ou de blocage du défilement.
- Les textes d'erreur viennent de `api/errors.ts` ; on n'affiche jamais le texte brut du serveur.
- Les textes de l'interface sont en français, sans jargon technique ; les chiffres sont en `tabular`.
- Vérification visuelle en 1920×1080 avant de livrer un écran.

## Application mobile

Le téléphone (`apps/mobile/`, Compose Multiplatform, Android d'abord) reprend le monde du web et l'étend à une main, le soir. Jetons dans `ui/Theme.kt`, scènes dans `ui/Scene.kt`, ton dans `ui/Tone.kt`, primitives dans `ui/Components.kt`. Aucune image n'est livrée : tout est dessiné dans le code, hors la police.

- **La même salle.** `Tok` recopie `tokens.css` un pour un (1 dp vaut 1 px CSS) : `Tok.Bg` #0a0a0b, surfaces, bordures, textes, sens, `HueMovies`, `HueSeries`. Une couleur nouvelle passe d'abord par `tokens.css`.
- **La couleur vient du titre.** `rememberTone` échantillonne l'image du titre en 24×24 sur l'appareil (moyenne des pixels vifs, ramenée à une profondeur où le blanc se lit), sinon prend `sceneTone` de sa scène ; le ton change en 700 ms sur `Motion.Cine`. Il inonde le haut de l'accueil, de la page d'un titre, de la musique et de l'album, puis tombe sur `Tok.Bg`. Films et Séries reçoivent leur `--hue` en voile (26 %) sur 320 dp.
- **Des scènes dessinées.** `Scene(key)` porte `site/src/art/Scene.tsx` : six paysages (`Peaks`, `Sea`, `City`, `Dunes`, `Forest`, `Aurora`), une teinte de salle obscure (ambre, braise, sarcelle, bleu d'encre, violet, rose ; jamais de vert plat) et une heure, tirées d'une graine du titre : le même titre dessine toujours la même scène. `Art` pose la scène sous l'image ; sans image, il n'y a jamais de trou. Une petite case (< 220 dp) allège ses aurores.
- **Le rouge seulement dans la marque.** `Tok.Accent` dessine le triangle et « Flix » de `Brand`, et la pastille de mise à jour. Les couleurs de compte sont celles que l'utilisateur choisit (`accountColor`) ; à défaut, l'avatar tire sa couleur de l'id du compte (`sceneTone`).
- **Geist partout.** Tout texte passe par `T`, qui impose Geist (400 à 700, ressources de l'app). Pas de police d'affichage système.

| Famille | Jetons | Règle |
| --- | --- | --- |
| Échelle | `Type.Hero` 40/42 Bold −1,4, `Display` 32 Bold −0,9, `Title` 24 SemiBold, `Heading` 20 SemiBold, `Section` 19 Bold −0,4, `Large` 17, `Body` 15, `Label` 14 Medium, `Small` 13, `Caption` 12, `Tiny` 10 SemiBold +0,6 | `Hero` : un par écran, le nom de l'œuvre ou de la page ; `Section` : le nom d'une rangée ; `Tiny` : badges et puces seulement |
| Espacement | `Sp1` 4 … `Sp10` 40 ; `Gutter` 16 (titres à `Gutter` + 2) | base 4 dp |
| Rayons | `RSm` 6, `RMd` 10, `RLg` 14, `RXl` 18 (dialogues), `RCard` 16 (affiches, vignettes, pochettes), `RHero` 22 (cartes de reprise), `RPill` ; feuille du bas 28 en haut | |
| Profondeur | ombre d'élévation noire et floue : 10 dp sous une affiche, 24 dp sous la carte de tête, 28 à 32 dp sous une pochette en grand | décalée vers le bas, jamais un halo coloré |
| Mouvement | `Motion.Cine` (0,16, 1, 0,3, 1), `Out`, `In` ; `Fast` 140, `Normal` 240, `Enter` 560, `Slow` 700, `Step` 50 | les valeurs du web |

**Primitives.** `Button` en pilule de 50 dp : `Contrast` (blanc, l'action principale), `Secondary` (voile blanc 11 % qui se lit sur toute salle), `Ghost` ; il cède à 0,97 sous le doigt (ressort). `IconButton` rond de 48 dp, nom accessible obligatoire. `Field` : 54 dp, `Surface2`, rayon `RLg`, icône en tête, effacement en fin ; son bord s'allume au focus (blanc 55 %) ou passe en `Danger`. `Modifier.press` : cartes et tuiles cèdent à 0,96. `Modifier.rise(i)` : entrée en cascade, 18 dp et fondu, 50 ms par rang (huit au plus), une fois par élément. `Avatar` : l'initiale en blanc sur la couleur du compte. `ProgressLine` : 3 dp en `ToneMark`. Une page n'en recopie pas le style.

**La salle colorée (accueil).** Le ton occupe le haut et s'éteint vers `Tok.Bg` ; le nom du titre en `Type.Hero`, sa ligne sous lui, sans surtitre. La reprise est une pile de cartes 16:10 (`RHero`, trois au plus, celles de derrière montent de 22 dp et rétrécissent de 7 % par rang) : le doigt jette la carte de tête d'un côté ou de l'autre, la suivante avance et la salle se recolore ; des points sous la pile. Un seul rond blanc de 56 dp par carte pour lire. Au défilement, un voile `Bg` à 94 % glisse sous la marque et l'avatar.

**Navigation.** Barre d'onglets en bas, 68 dp sur `Bg` à 97 % et un filet `BorderSubtle` ; l'onglet choisi fait pousser derrière son icône une pilule blanche à 14 % (52 × 32, ressort). Elle défile quand les onglets dépassent 64 dp chacun. Le compte s'ouvre en feuille du bas (`FloatBg`, poignée, page assombrie à 62 %), montée sur `Motion.Cine`.

- **Mouvement réduit quand Android le demande.** Les animations passent par Compose, qui suit l'échelle d'animation du système : à zéro, elles arrivent sans transition. Aucune animation ne s'y soustrait ; pas de boucle hors des indicateurs « en cours ».
- **L'onglet Serveur est un outil.** Il garde la salle et l'échelle, mais pas de ton ni de scène : des listes, des puces de mode (`Tiny`, contour à la couleur de sens) et les états en couleurs de sens. La précision passe avant le spectacle.
- **Le lecteur vidéo n'est pas encore dans cette langue.** `Player.kt` et `KeptPlayer.kt` gardent leurs voiles noirs ; il est repris à part.
