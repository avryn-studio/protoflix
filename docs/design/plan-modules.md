# Page Modules : analyse et plan d'amélioration

Analyse du 2026-11-08, sur `main` à `2bcf3ff` (web) et `0fc7b18` (serveur). Page : `/admin/modules`, fichiers `web/src/features/admin/Module*.tsx`, `ModulesPage.*`, `FeaturePanel.*`, `modulesMeta.ts`, `moduleToggle.ts`, `lib/catalog.ts`, `lib/moduleStore.ts`.

**Méthode.** Les captures ont été faites en 1920×1080 (la taille imposée par `DESIGN.md`), en 1280×800 et en 390×844 avec écran tactile. Elles couvrent :
- **le vrai serveur de test** : 3 modules ;
- **un catalogue chargé** : 23 modules, 3 offres et 2 dépôts, dont un en échec ;
- **les états de la page** : chargement lent, erreur 500, recherche sans résultat, catalogue jamais consulté, ajout de dépôt, parcours d'activation.

S'y ajoutent un relevé de l'ordre de tabulation et une lecture du code au regard de `DESIGN.md`, `PRODUCT.md` et `docs/architecture/frontend.md`. Les captures sont dans le dossier de travail de la session ; elles ne sont pas versionnées.

---

## 1. Objectifs et critères de réussite

| # | Objectif | Mesure de réussite |
|---|---|---|
| O1 | Ne jamais montrer autre chose que ce que le serveur renvoie | Chargement lent et erreur 500 : aucun module de démonstration à l'écran. Un test de bout en bout le vérifie |
| O2 | Chaque module réglable entièrement depuis sa fiche | IPTV : ajouter, modifier et retirer une liste depuis la fiche. Test de bout en bout |
| O3 | Une fiche lisible d'un coup d'œil en 1920 | Libellé et champ distants de 320 px au plus (1 173 px aujourd'hui). Texte courant à 75 caractères par ligne au plus |
| O4 | L'état d'un module lisible sans couleur et sur téléphone | « À configurer » et « En erreur » écrits en toutes lettres sur 390 px (absents aujourd'hui) |
| O5 | Clavier : un groupe de contrôles = un arrêt de tabulation | Filtres : 1 arrêt au lieu de 3 à 4. Premier module atteint en 5 Tab depuis la recherche, contre 20 depuis le haut de page aujourd'hui (dont 14 dans la navigation) |
| O6 | Chaque action a un retour | Activer, désactiver, installer, désinstaller, revenir en arrière, retirer un dépôt : une notice, avec « Annuler » quand c'est réversible |
| O7 | Le langage de `DESIGN.md` respecté | Action principale en `contrast`, couleurs des modules en jetons `--hue-*`, `Skeleton` au chargement, `EmptyState` pour le vide, aucune étiquette en capitales au-dessus d'un titre |

---

## 2. Constats

Gravité :
- **P0** : faux, bloquant ou contraire aux principes du produit ;
- **P1** : gêne réelle à l'usage ;
- **P2** : défaut de clarté ou de cohérence visuelle ;
- **P3** : finition.

### 2.1 P0 : à corriger d'abord

| Réf. | Constat | Preuve | Correction |
|---|---|---|---|
| A1 | **Le catalogue de démonstration s'affiche sur un vrai serveur** pendant le chargement et en cas d'erreur. On voit alors « 3 actifs sur 3 · Démonstration » avec Téléchargements, Mega-Debrid et TV Freebox activés. L'erreur du serveur n'est jamais dite | `lib/catalog.ts:220` : `server = snap.data ?? null`, puis `if (server) … else demoCatalog(…)`. Captures `*-loading.png` et `*-error.png` | Choisir la source selon le **mode** (session serveur ou démo, comme `useOnServer`), jamais selon la présence de données. Sur un serveur : `Skeleton` pendant le chargement, `EmptyState` avec « Réessayer » en cas d'erreur, et le texte de `api/errors.ts` |
| A2 | **Les listes IPTV ne se gèrent plus nulle part.** `Playlists` n'est rendu que par `TvSources` (retiré de la page Serveur au commit `2e5241c`) et par `ModuleSetup` (jamais appelé pour `livetv.iptv`) | `modulesMeta.ts:61` : `setupKeys` ne contient que `debrid.megadebrid` et `livetv.freebox`. Capture `1920-detail-livetv.iptv.png` : aucune liste | Ajouter `'livetv.iptv': []` à `setupKeys`. La fiche montre alors « Listes » avec `Playlists`, et l'activation propose « Ajouter une liste ». Test de bout en bout : ajouter une liste M3U locale |
| A3 | **Des identifiants de champs se répètent.** `Field` prend l'identifiant `set-<clé>` sans le module. La fiche et l'assistant d'activation sont montés en même temps, et deux sources de métadonnées peuvent avoir la même clé : le `<label for>` vise alors le premier champ | `ModuleParts.tsx:60` | Identifiant tiré de `useId()`, ou `set-<module>-<clé>` |
| A4 | **Sur téléphone, l'état d'un module disparaît** : le point et le texte sont masqués sous 640 px. Un module en erreur ressemble à un module actif | `ModulesPage.module.css` (`@media (max-width: 640px) .rowMain .state { display: none }`). Capture `390-crowd-full.png` | Sous 640 px, mettre l'état sous le nom, avec une icône et du texte, seulement pour À configurer, En erreur et Indisponible |
| A5 | **Filtres : un groupe radio sans arrêt unique.** Chaque filtre est un arrêt de tabulation et les flèches ne font rien, contrairement à la primitive `Segmented` | Relevé de tabulation, arrêts 17 à 19 | Tabulation mobile (`tabIndex` 0 sur la valeur choisie, -1 ailleurs), flèches, Début et Fin. Ou bien la primitive `Segmented`, si sa forme convient aux compteurs |
| A6 | **TV Freebox affiche « Le module TV Freebox est désactivé. Ouvrir les modules »** dans sa propre fiche alors qu'il est actif, avec un lien vers la page où l'on se trouve déjà. Vu en démonstration, à vérifier sur un serveur | `TvSources.tsx:37` (lit `module_disabled` d'une autre ressource). Captures `*-loading.png` | Dans la fiche, `TvSources` reçoit l'état du module (prop `moduleOn`) au lieu de le redéduire, et ne propose jamais « Ouvrir les modules » |

### 2.2 P1 : ergonomie

| Réf. | Constat | Preuve | Correction |
|---|---|---|---|
| B1 | **La fiche est trop large en 1920** : 1 327 px. Le libellé d'un réglage est à 1 173 px de son champ, et la description occupe toute la largeur | `1920-installed.png` | Fiche en deux zones à partir de 1 600 px. **Principale** (720 px au plus) : description, À faire, Réglages, Ce qu'il fait. **Latérale** (280 px) : origine, version, dépôt, état, Données du module. Réglages en deux colonnes (libellé, puis champ de 320 px au plus) à l'intérieur des 720 px |
| B2 | **Deux zones qui défilent l'une dans l'autre.** La fiche, collante, a sa propre barre de défilement : sur Téléchargements, « Effacer les données… » tombe sous le bas de l'écran, et la molette agit tantôt sur la page, tantôt sur la fiche | `1920-installed.png` | Une seule zone de défilement : la page. La liste devient collante à gauche si elle est plus courte que la fiche ; sinon elle défile avec la page. La fiche n'a plus de hauteur maximale |
| B3 | **« À configurer » dit deux fois la même chose** : un encadré « Il manque la clé » suivi d'un bouton « Terminer la configuration · Il manque la clé » | `1920-crowd.png` | Fusionner en un seul bloc « À faire » : le texte du serveur et le bouton d'action. L'encadré séparé ne reste que pour une erreur sans action possible |
| B4 | **Aucun retour après une action** : une désactivation depuis la liste est immédiate et muette, et rien ne confirme une installation, une désinstallation, un retour à une version ou le retrait d'un dépôt | Code (`moduleToggle.ts`, `ModuleCatalog.tsx`) | `toast()` après chaque action : « TV Freebox désactivé · Annuler », « Fanart.tv installé · Ouvrir », « Dépôt de Léa retiré · Annuler » (si le serveur garde la clé, sinon sans Annuler) |
| B5 | **Le focus est perdu après une action destructrice.** Après une désinstallation, le module disparaît et le focus retombe sur `body` | Code (`ModuleDetail.tsx`, purge) | Après une purge ou une désinstallation : choisir le module suivant de la liste et y placer le focus. Annoncer « Radios web désinstallé » |
| B6 | **Liste : trois signaux pour un état** (point, texte, interrupteur), avec un interrupteur coloré à la teinte de chaque module. Sur 23 modules, cela donne cinq couleurs d'interrupteur | `1920-crowd.png` | L'interrupteur dit marche ou arrêt, en couleur neutre (`--tone-mark`). Le texte, avec une icône, ne paraît que pour ce qui demande une action : À configurer, En erreur, Indisponible. La teinte du module reste dans son icône. Le point disparaît |
| B7 | **Nom accessible des lignes trop long** : « TéléchargementsAjoutez un lien et ProtoFlix récupère… ». Le lecteur d'écran lit le nom collé à la description, sans l'état | Relevé de tabulation, arrêt 20 | `aria-label` = nom et état (« Téléchargements, désactivé »), description en `aria-describedby` |
| B8 | **Recherche et filtres sans annonce** : le nombre de résultats change en silence | Code | Région `aria-live="polite"` : « 3 modules », « Aucun module ne correspond à … » |
| B9 | **Catalogue : l'action principale n'est pas en `contrast`.** « Mettre à jour », « Installer » et « Consulter les dépôts » sont en `secondary` ou `primary`, donc gris sur la console, alors que `DESIGN.md` réserve `contrast` à l'action principale d'un écran de gestion | `1920-catalog.png`, `1920-catalog-unchecked.png` | `variant="contrast"` pour Installer, Mettre à jour, Consulter les dépôts et Tout mettre à jour ; `secondary` pour Depuis un fichier et Vérifier à nouveau |
| B10 | **Catalogue jamais consulté : les deux entrées sont éloignées.** « Depuis un fichier » est seul en haut à droite, à 900 px de l'invite « Consulter les dépôts » | `1920-catalog-unchecked.png` | Les deux actions dans l'invite, côte à côte (Consulter en `contrast`, Depuis un fichier en `secondary`). La barre d'outils n'apparaît qu'une fois le catalogue lu |
| B11 | **L'avertissement de confinement occupe la tête du catalogue à chaque visite**, sur toute la largeur et en orange, avant même la moindre offre | `1920-catalog*.png` | Une ligne sobre en tête, avec « Pourquoi » qui se déplie. L'avertissement complet est rappelé dans la fiche d'une offre, juste au-dessus du bouton Installer, là où la décision se prend |
| B12 | **Dépôts : aucune action sur un dépôt.** On ne peut ni copier sa clé ni vérifier ce seul dépôt. Une consultation en échec ne propose pas de réessayer | `1920-sources.png` | Bouton « Copier » sur la clé (comme le `CopyButton` des bibliothèques) et « Réessayer » sur un dépôt en échec, qui relance la consultation de tous les dépôts (l'API n'a pas de consultation par dépôt) |

### 2.3 P2 : clarté et cohérence

| Réf. | Constat | Correction |
|---|---|---|
| C1 | **L'en-tête disperse l'essentiel** : le résumé « 0 actif sur 3 » est seul à droite, à 1 600 px du titre, et les onglets n'en disent pas plus | Le résumé passe sous la description, cliquable : « 3 installés · 1 actif · 1 à régler », chaque partie appliquant son filtre. L'élément de droite disparaît |
| C2 | **« Expérimental » est sur presque tous les modules intégrés**, en orange (couleur d'avertissement) dans la fiche et absent de la liste. C'est incohérent, et l'orange dilue les vrais avertissements | Badge neutre en contour (`--text-secondary` sur `--surface-3`), présent dans la liste aussi (statut visible, principe 1 de `PRODUCT.md`). L'orange reste réservé à « À configurer » |
| C3 | **Le bouton « Associer la Freebox » est rouge**, couleur du module (`#e52421`), si bien qu'une invitation ressemble à une erreur | La teinte du module ne colore que son icône et un liseré discret. Le bouton d'action est neutre, en `contrast` |
| C4 | **Deux langages pour la même information** : l'assistant d'activation écrit « UNE FOIS ACTIF, PROTOFLIX VA » en capitales (proscrit par `DESIGN.md`), la fiche écrit « Ce qu'il fait quand il est actif » | Même titre de section et même composant `Capabilities` partout (assistant, fiche, offre, `FeaturePanel`) |
| C5 | **Les accès sont écrits pour un développeur** : « Écrit : DATA_DIR/downloads », « Lance ffmpeg » | Côté serveur (voir §5) : un libellé humain et le chemin réel dans un détail. En attendant, côté web : remplacer `DATA_DIR` et `CACHE_DIR` par « le dossier des données du serveur » et « le cache du serveur » |
| C6 | **Les teintes des modules sont en hexadécimal dans `modulesMeta.ts`** alors que les jetons `--hue-downloads`, `--hue-debrid`, `--hue-freebox`, `--hue-iptv` et `--hue-tmdb` existent | `var(--hue-…)` partout. Ajouter dans `tokens.css` les teintes de catégorie qui manquent (système, inconnu) |
| C7 | **Vides et erreurs en texte nu** : « Aucun module dans ce filtre. », « Aucun dépôt. » | `EmptyState`, avec une action (« Effacer la recherche », « Afficher tous les modules », « Ajouter un dépôt ») |
| C8 | **Groupes de la liste sans repère quand on fait défiler** 23 modules : le titre de catégorie sort de l'écran | Titres de groupe collants (`position: sticky`) dans la colonne de liste |
| C9 | **L'onglet Catalogue n'a pas de compteur quand rien n'est à jour, celui de Dépôts en a toujours un** | Compteurs uniformes : nombre de modules installés, nombre de mises à jour (seulement s'il y en a), nombre de dépôts. Le compteur de mises à jour reste le seul coloré |

### 2.4 P3 : finition

| Réf. | Constat | Correction |
|---|---|---|
| D1 | Chevron de ligne et point d'état côte à côte, avant l'interrupteur | Retirer le point (B6). Le chevron ne paraît qu'au survol et sur la ligne choisie |
| D2 | `ModulesPage.module.css` fait 1 070 lignes et mêle liste, fiche, catalogue, dépôts et dialogues | Le découper : `ModuleList`, `ModuleDetail`, `Catalog`, `Sources`, avec une coque de fiche partagée par `ModuleDetail`, `OfferDetail` et `FeaturePanel` |
| D3 | Les « Effacer les données… » désactivés sont gris clair, sans dire pourquoi au survol | Raison sous le bouton (c'est déjà le texte de gauche) et `aria-describedby` vers ce texte |
| D4 | `Tous 3 / Actifs 0 / Désactivés 3` : « Actifs 0 » reste proposé | Garder les filtres, mais griser un filtre à 0 (`aria-disabled`), sans le retirer, pour que la mise en page ne saute pas |
| D5 | Barre de défilement par défaut du navigateur dans la liste | `scrollbar-color` et `scrollbar-width` thémés, comme sur le reste de la console |

---

## 3. Cible

### 3.1 Mise en page par largeur

| Largeur | Disposition |
|---|---|
| ≥ 1 600 px | Liste de 380 px · fiche principale de 720 px au plus · colonne latérale de 280 px (origine, version, état, données). Une seule zone de défilement (la page) ; liste et colonne latérale collantes |
| 1 080 à 1 599 px | Liste de 360 px · fiche (la colonne latérale passe sous la fiche principale, en une rangée de faits) |
| < 1 080 px | Un seul volet : la liste, puis la fiche plein écran avec « ← Tous les modules ». Les onglets et la recherche restent en haut |
| < 640 px | Lignes sur deux niveaux (nom puis état écrit), interrupteur à droite, cibles tactiles de 44 px |

### 3.2 La ligne d'un module

```
[icône teinte]  Nom du module   [Tiers] [Expérimental]            (interrupteur)
                Description sur une ligne…
                ⚠ À configurer · Il manque la clé        ← seulement si une action est attendue
```

- Le nom accessible est « Nom, état » ; la description est son `aria-describedby`.
- L'interrupteur est neutre ; la teinte du module ne colore que l'icône.

### 3.3 La fiche

1. **En-tête** : icône, nom, badges, origine (« Intégré à ProtoFlix » ou « Version 1.2 · Dépôt de Léa ») et interrupteur avec son état écrit.
2. **À faire** (s'il y a lieu) : un bloc unique, avec le texte du serveur et l'action (`contrast`).
3. **Description** (75 caractères par ligne au plus).
4. **Configuration propre** : Mega-Debrid, Freebox, **listes IPTV** (A2).
5. **Réglages** : libellé à gauche, champ de 320 px au plus à droite, « Enregistré » sous le champ.
6. **Ce qu'il fait quand il est actif** : `Capabilities`, avec les mêmes mots partout.
7. **Colonne latérale**, ou rangée de faits sous 1 600 px : origine, version, retour à la version précédente, puis Données du module (effacer, ou désinstaller pour un module installé).

### 3.4 Matrice des états à couvrir

| État | Installés | Catalogue | Dépôts |
|---|---|---|---|
| Chargement | `Skeleton` : 6 lignes et une fiche | `Skeleton` : 3 lignes | `Skeleton` : 2 lignes |
| Erreur du serveur | `EmptyState` avec Réessayer (jamais de démonstration) | idem | idem |
| Vide | (impossible : il y a toujours des modules intégrés) | invite « Trouvez de nouveaux modules » avec deux actions | `EmptyState` avec Ajouter un dépôt |
| Recherche sans résultat | `EmptyState` avec Effacer la recherche | idem | — |
| Filtre vide | `EmptyState` avec Afficher tous les modules | — | — |
| Action en cours | interrupteur `busy`, ligne figée | bouton `busy` | bouton `busy` |
| Action refusée | message de `api/errors.ts` sous l'action, et notice | idem | idem |
| Serveur sans magasin | onglets Catalogue et Dépôts absents (actuel, correct) | — | — |

---

## 4. Lots de travail

Chaque lot se termine par la vérification de types, les lints (`lint`, `lint:css`, `lint:i18n`), les tests unitaires, les tests de bout en bout et une vérification visuelle en 1920×1080, 1280×800 et 390×844.

| Lot | Contenu | Fichiers | Tests ajoutés |
|---|---|---|---|
| **1. Défauts P0** | A1 (source selon le mode, `Skeleton`, `EmptyState`), A2 (listes IPTV dans la fiche et l'activation), A3 (identifiants uniques), A4 (état visible sur téléphone), A5 (filtres : un seul arrêt de tabulation), A6 (texte de Freebox) | `lib/catalog.ts`, `modulesMeta.ts`, `ModuleParts.tsx`, `ModulesPage.*`, `TvSources.tsx` | Chargement lent puis erreur 500 : aucun « Démonstration » ; IPTV : ajouter et retirer une liste ; filtres : Tab puis flèches ; 390 px : « En erreur » visible |
| **2. Fiche et mise en page** | B1, B2, B3, C1, C3, C4 ; coque de fiche partagée (D2) | `ModuleDetail.tsx`, `ModuleCatalog.tsx` (`OfferDetail`), `FeaturePanel.tsx`, `ModuleFlow.tsx`, nouvelles feuilles `ModuleDetail.module.css` et `ModuleList.module.css` | 1920 : distance libellé-champ ≤ 320 px (mesurée dans le test) ; une seule zone de défilement (`scrollHeight` de la fiche égal à sa hauteur) |
| **3. Liste et accessibilité** | B6, B7, B8, C2, C6, C8, D1, D4, D5 | `ModulesPage.tsx`, `modulesMeta.ts`, `tokens.css` | Nom accessible « Nom, état » ; annonce du nombre de résultats ; badge Expérimental présent dans la liste |
| **4. Retours et focus** | B4, B5, C7 | `moduleToggle.ts`, `ModuleDetail.tsx`, `ModuleCatalog.tsx` | Désactiver depuis la liste, puis « Annuler » dans la notice : le module est réactivé ; désinstaller : focus sur le module suivant |
| **5. Catalogue et dépôts** | B9, B10, B11, B12, C9 | `ModuleCatalog.tsx`, `ModulesPage.tsx` | Invite avec ses deux actions ; copie de la clé ; avertissement de confinement au-dessus d'Installer dans la fiche d'une offre |

Ordre conseillé : 1, puis 3 (petit, et il fixe les signaux d'état sur lesquels repose la suite), puis 2, 4 et 5. Le lot 1 se livre seul : il corrige deux régressions (A1, A2) visibles sur le Pixel.

---

## 5. Ce qui dépend du serveur

À demander à la session Architecture. Rien ici ne bloque les lots 1 à 5.

| Besoin | Pourquoi | Forme suggérée |
|---|---|---|
| Libellé humain des accès (`storage`, `processes`) | C5 : « DATA_DIR/downloads » et « Lance ffmpeg » ne parlent pas à un administrateur | `capabilities.storage[]: {label, path}` : le libellé dans la langue du compte, le chemin réel en détail |
| Icône et couleur d'un module tiers | Aujourd'hui, la teinte de sa catégorie sert de repli | `icon` (nom d'une icône de la bibliothèque, liste fermée) et `hue` dans le manifeste, sur une palette fermée côté web |
| Notes de version d'une offre | La fiche d'une offre ne peut pas dire ce qui change | `ModuleOffer.notes` (texte brut, comme `UpdateStatus.latest.notes`) |
| Consulter un seul dépôt | B12 : réessayer un dépôt en échec sans relancer les autres | `POST /admin/module-store/sources/{id}/check` |

## 6. Hors du périmètre

- Installer automatiquement les mises à jour des modules : c'est une politique, à décider à part, comme pour le serveur (ADR 0027).
- Une page publique de modules (magasin en ligne) : le catalogue reste lu dans les dépôts, à la demande.
- Le glisser-déposer d'un fichier de module sur la page : possible ensuite, sans changer le parcours.
