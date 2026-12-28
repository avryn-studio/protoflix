# ADR 0073 — Livres : bibliothèque à part et lecteur isolé

- Statut : proposé (2026-12-22). Demande du propriétaire (lire des livres EPUB et PDF, avec bibliothèque à part et lecteur ProtoFlix). Serveur, espace Livres et lecteur EPUB faits ; PDF.js accepté par le propriétaire et lecteur PDF du site écrit le 2026-12-26 (§ 5).
- Complète : ADR 0018 (espace privé), 0019 (SQLite), 0050 (liens entre serveurs).

## Contexte

Un EPUB est une archive ZIP de pages HTML écrites par un inconnu. Un PDF est un format vaste, souvent malformé, qui peut porter du JavaScript. ProtoFlix doit les lire sans leur donner ni la session du compte, ni le réseau, ni la mémoire du serveur.

## Décision

### 1. Un module à part

`internal/books` a ses tables (`books`, `book_authors`, `book_files`, `book_progress`, `book_bookmarks`, `book_covers`), et rien dans `media_items`. L'accueil, la recherche de films, l'analyse vidéo, l'identification et les liens entre serveurs ne voient donc aucun livre, sans une exception à écrire dans chacun. Le scanner reste commun ; après un scan, le module réclame les fichiers `.epub` et `.pdf`, et la tâche `books.index` les lit.

Un livre réunit ses fichiers : même nom dans le même dossier (EPUB et PDF d'une œuvre), sinon même titre, premier auteur et langue. Il survit au déplacement et au remplacement de ses fichiers, avec la place de lecture.

Les fiches viennent du fichier : OPF de l'EPUB, métadonnées du PDF, `metadata.opf` et `cover.jpg` de Calibre s'ils sont à côté. Un champ corrigé à la main ne suit plus le fichier, et le bouton « revenir au fichier » le lui rend.

### 2. Les droits

Les mêmes règles que les autres genres : bibliothèques visibles du compte, puis limite d'âge. **Un âge inconnu est caché à un compte limité.** Un livre d'un espace privé n'apparaît que dans « Ma bibliothèque » de son propriétaire. Un livre invisible répond 404. La place et les marque-pages sont exportés et supprimés avec le compte. Un serveur lié ne reçoit aucun livre.

### 3. Lire un EPUB sans lui faire confiance : trois barrières

1. **Le serveur nettoie.** Il lit l'archive avec des bornes (nombre d'entrées, taille de chacune, taille totale décompressée, chemins sortants refusés, XML sans entité externe), puis réécrit chaque chapitre depuis une liste d'éléments et d'attributs permis. Scripts, cadres, formulaires, gestionnaires et adresses distantes disparaissent. Le CSS est relu jeton par jeton.
2. **Le navigateur isole.** Le chapitre s'affiche dans une page-cadre à origine opaque (`sandbox allow-scripts`, sans `allow-same-origin`). Sa politique est `default-src 'none'` ; un seul script y tourne, le nôtre, reconnu par son empreinte. Les images et les polices n'y entrent qu'en `blob:`.
3. **Rien à voler dans le cadre.** Il n'a ni jeton, ni adresse, ni réseau. L'interface va chercher le chapitre et le lui passe par un `MessagePort`. Les messages du cadre sont des données : nombres vérifiés, liens montrés avant d'être ouverts.

Chaque barrière est faite pour tenir si une autre cède. Les tests partent d'EPUB piégés, avec 4 000 assemblages hostiles rejoués à chaque passage, et le parcours Playwright vérifie dans Chrome que rien ne s'exécute ni ne sort.

Un compte qui peut lire un livre peut aussi en télécharger le fichier : le lecteur de PDF en a besoin, et ce n'est pas une protection contre la copie.

### 4. La place

Elle se compte en caractères dans le chapitre, pas en pages : elle tient quand la taille du texte ou l'écran change. Elle est écrite 1,2 s après la dernière page tournée et au départ de la page. Au retour dans un onglet resté ouvert, une place plus récente venue d'un autre appareil est proposée, jamais imposée. Les réglages d'affichage restent sur l'appareil.

### 5. Dessiner les PDF : PDF.js

| Choix | Pour | Contre |
|---|---|---|
| **PDF.js dans la page-cadre (retenu)** | dessine tout dans le navigateur, texte sélectionnable et lisible par un lecteur d'écran, Apache-2.0, sans dépendance obligatoire, tenu par Mozilla | environ 550 Ko compressés, à la demande ; à garder à jour |
| Lecteur du navigateur | rien à livrer | absent de Chrome sur Android, aucun réglage, aucune place, ne marche pas dans un cadre isolé |
| Rendu sur le serveur (Poppler, MuPDF) | client léger | du C face à un fichier hostile sur le serveur, licences GPL ou AGPL, charge et images lourdes |
| Écrire le nôtre | aucune dépendance | des années de travail |

La bibliothèque s'exécute dans le même genre de cadre fermé que l'EPUB : sans session et sans réseau, elle reçoit le fichier par morceaux dans des messages. Une faille de PDF.js y resterait enfermée. Le JavaScript du PDF n'est jamais activé.

En pratique (`frame/pdf.js`, `web/src/features/books/PdfView.tsx`, `pdfjs-dist` 6.5) :

- L'interface va chercher PDF.js puis le fichier, et les passe au cadre par le `MessagePort`. Le cadre les lance depuis des adresses `blob:`. Au-delà de 1 Mo, le fichier est demandé par morceaux de 256 Ko, au fil des pages.
- Les polices de base, les tables de caractères d'Asie et les décodeurs JPEG 2000 et JBIG2 (4 Mo en tout) restent sur le serveur ; le cadre en demande un par son nom, et l'interface ne donne que ceux de sa liste. Le moteur JavaScript de PDF.js n'est pas livré.
- C'est la version « legacy » de PDF.js : un dixième plus lourde, mais elle s'ouvre sur des téléphones de quelques années.
- La place est la page, comme dans les applications. La première page devient la couverture d'un livre qui n'en a pas, si le lecteur a le droit de modifier le livre.
- Les licences de PDF.js et de ses fichiers sont livrées dans `licences/pdfjs.txt`.
- **Un gros scan** (400 pages A4 à 300 points par pouce, 685 Mo, 27 décembre, Acer i5-12450H, serveur sur la même machine, deux essais à la fois). Le fichier est demandé par morceaux ; les fiches de ses 400 pages sont dispersées, et chacune en coûtait un de 256 Ko. À 64 Ko, la première page demande 33 Mo au lieu de 111 dans Chrome et vient en 2,9 s au lieu de 4,0 ; à 32 Ko, 20 Mo et 4,3 s. Gardé : 64 Ko. Une feuille se tourne en 0,2 s (médiane de 30), la fin du livre vient en 0,4 s. Avec le moteur de Safari (WebKit, morceaux de 256 Ko) : 5,1 s, puis 1,3 s par feuille. Firefox n'a pas pu être essayé sur cette machine.
- Pas encore : surligner dans un PDF, et l'écouter.

### 6. Les livres protégés

Adobe, Apple et Readium LCP sont reconnus (`encryption.xml`, `rights.xml`, dictionnaire `/Encrypt`). Le livre est affiché, sa protection nommée, et il ne s'ouvre pas. ProtoFlix ne retire aucune protection. Une simple police brouillée selon la norme EPUB n'est pas un DRM.

### 7. Les autres formats

| Format | Coût | Décision |
|---|---|---|
| CBZ | faible : une archive ZIP d'images, le lecteur à pages fixes existe déjà | à faire ensuite |
| MOBI, AZW3 | fort : trois formats binaires sans norme publique, décompression à écrire (plus de 800 lignes), souvent verrouillés | non ; Calibre les convertit en EPUB |
| CBR | RAR : aucun décodeur dans la bibliothèque standard, licence du décodeur officiel gênante, long passé de failles | non ; à refaire en CBZ |

### 8. Open Library

L'API est gratuite et sans clé : couverture, date et sujets par ISBN. Mais elle verrait passer les ISBN de la bibliothèque, son apport en français est inégal, et le fichier dit déjà l'essentiel. **Pas de source en ligne dans ce lot : rien ne sort.** Si elle vient, elle sera éteinte d'office, allumée par l'administrateur, et cherchera par ISBN seulement.

### 9. Le confort de lecture (2026-12-23)

La liseuse a été comparée à Kindle, Apple Books, Kobo, Moon+ Reader et ReadEra. Ce qui a été repris, et comment :

- **Surlignages et notes** (`book_notes`) : une place, une longueur, les mots cités, une couleur, une note. Ils sont propres au compte et au fichier. Le texte n'est jamais modifié : ils sont peints par l'API CSS Highlight, sinon les places ne correspondraient plus à celles du serveur. Pour la même raison, seules des substitutions de même longueur sont permises (espaces insécables du français).
- **Lecture à voix haute** : seulement les voix installées sur l'appareil (`localService`). Les autres enverraient le texte du livre à un service, ce que ProtoFlix ne fait pas sans accord explicite. Sans voix locale, le bouton n'apparaît pas.
- **Temps restant** : la vitesse s'apprend des pages tournées et reste sur l'appareil.
- **Temps de lecture** (`book_time`, `book_goals`) : des secondes par jour, par livre et par compte, au jour de l'horloge du lecteur. Une page ouverte ne compte pas plus de cinq minutes sans signe, et rien ne compte quand l'écran montre autre chose. Il est envoyé à part de la place : l'envoyer avec elle aurait pu ramener en arrière un livre avancé sur un autre appareil. Aucun autre compte ne le voit, administrateur compris (l'administrateur du système peut toujours lire la base).
- **Règle, défilement automatique, luminosité au doigt, lecture à une main** : de simples réglages d'affichage, gardés sur l'appareil. La règle se pose sur les lignes réellement affichées.
- **Aperçu au curseur** : le chapitre survolé est lu sans ses images, et le livre ne bouge qu'au lâcher.

### 10. Lire partout (2026-12-25)

Le téléphone et la TV lisent aussi les livres, à la même place que le site. Détails : [livres-partout](../design/livres-partout.md).

- **La place ne recule jamais sans accord.** Un appareil envoie avec sa place la dernière qu'il connaît (`known`). Si un autre est allé plus loin entre-temps, le serveur ne change rien, répond 409 `book_further` avec cette place, et le lecteur choisit : y aller, ou rester. Écarté : retenir toujours la plus avancée, qui empêcherait de revenir en arrière exprès ; comparer les heures des appareils, qui ne sont pas sûres.
- **EPUB dans les applications** : la même page-cadre, livrée dans l'application, dans une `WebView` sans réseau, sans fichiers et sans pont JavaScript. Un seul code de lecture pour les trois écrans.
- **PDF dans les applications** : `PdfRenderer`, fourni par Android, dans un processus isolé. Aucune dépendance. Il ne donne ni sommaire, ni recherche.
- **Livres gardés sur le téléphone** : les chapitres nettoyés par le serveur, jamais l'archive brute.

Écarté : les résumés et les questions posées à une IA sur le livre, qui en enverraient le texte à l'extérieur.

## Conséquences

- Une nouvelle version du nettoyeur (`SanitizerVersion`) fait relire les livres au scan suivant.
