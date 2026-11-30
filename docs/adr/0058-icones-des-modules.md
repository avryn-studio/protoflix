# ADR 0058 — Les modules dessinent leurs propres icônes

- Statut : accepté (2026-11-29). Demandé par le propriétaire, après la relecture V1 (7.1) : « Musique » et « YouTube Music » avaient la même icône dans le rail, et la barre du téléphone n'a pas de mots.
- Complète : ADR 0030 (surfaces des modules)

## Contexte

Une surface de module nomme une icône de la liste `x-icons` du schéma des blocs (une trentaine, tirées de Lucide). Deux modules d'un même domaine finissent avec la même ; ajouter une icône demande un serveur et des clients nouveaux, et un module qui l'utilise est refusé par les serveurs qui ne la connaissent pas encore.

Un module ne fournit jamais de code ni de HTML aux clients. Un fichier SVG peut porter un script ; une image (PNG) ne prend pas la couleur du thème et se voit floue à 16 px.

## Décision

**Un module peut dessiner ses icônes : le tracé seul, en données de chemin SVG dans une boîte de 24 × 24, comme les icônes intégrées.**

- **Le manifeste** les déclare par nom, au premier niveau : `"icons": { "ytmusic": ["M9 18V5l12-2v13", "M…"] }`. Une surface y renvoie par `"custom_icon": "ytmusic"` et garde son `"icon"` de la liste, que montrent les clients qui ne dessinent pas encore.
- **Le serveur vérifie** à l'installation, ou refuse le module : 8 icônes au plus, de 1 à 8 tracés chacune, 1 Kio par tracé et 4 Kio par icône ; un nom `^[a-z][a-z0-9-]{0,31}$` ; un tracé ne contient que des commandes de chemin (`MLHVCSQTAZ`, majuscules ou minuscules), des nombres, des virgules et des espaces, et commence par un déplacement. Une surface ne nomme qu'une icône déclarée.
- **Les clients** reçoivent, dans la liste des surfaces (`GET /surfaces`) et dans l'administration, `icon_paths` à côté de `icon`. Ils dessinent chaque tracé en trait, sans remplissage, de la couleur du texte, avec l'épaisseur et les bouts arrondis de leurs icônes intégrées : une icône de module ressemble aux autres. Un client qui ne connaît pas `icon_paths` montre `icon`.
- **Un serveur plus ancien** refuse un manifeste qui a `icons` (les champs inconnus sont refusés). Dans un dépôt, il écarte alors cette version seule et garde la précédente : rien ne casse, il la prendra une fois à jour.

## Conséquences

- Un module a l'icône qui lui convient, sans attendre une version du serveur ni des clients.
- Rien d'exécutable ne passe : du texte de chemin, borné, que chaque client trace lui-même.
- Le web dessine `icon_paths` (`surfaceIcon` dans `web/src/features/surfaces/icons.ts`). La TV et le téléphone les tracent avec le parseur de chemins de Compose (`PathParser`), dans un `ImageVector` de 24 × 24 ; d'ici là, ils montrent `icon`.
- Un module publié avec une icône à lui ne s'installe que sur un serveur qui connaît ce champ.
